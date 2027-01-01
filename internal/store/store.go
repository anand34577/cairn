// Package store is the only part of Cairn that uses SQL.
package store

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"
)

//go:embed upgrades/*.sql
var upgradeFiles embed.FS

// ErrNotFound means the record does not exist, or belongs to someone else.
var ErrNotFound = errors.New("not found")

// Store holds one writer and several readers of the same SQLite file.
type Store struct {
	w, r *sql.DB
	pg   bool
	path string // the file, or the address of a PostgreSQL server
}

// NewID returns a time-ordered id.
func NewID() string { return uuid.Must(uuid.NewV7()).String() }

func now() int64 { return time.Now().UnixMilli() }

func dsn(path string, readOnly bool) string {
	q := url.Values{}
	for _, p := range []string{"busy_timeout(5000)", "foreign_keys(1)", "secure_delete(1)", "synchronous(FULL)"} {
		q.Add("_pragma", p)
	}
	if readOnly {
		q.Add("_pragma", "query_only(1)")
	} else {
		q.Add("_pragma", "journal_mode(WAL)")
		q.Set("_txlock", "immediate") // take the write lock first, so two programs cannot interleave
	}
	return "file:" + (&url.URL{Path: filepath.ToSlash(path)}).EscapedPath() + "?" + q.Encode()
}

// Open opens the database, creating or upgrading it when needed. A path that
// starts with postgres:// uses that PostgreSQL server instead of a file.
func Open(path string) (*Store, error) {
	if strings.HasPrefix(path, "postgres://") || strings.HasPrefix(path, "postgresql://") {
		return openPostgres(path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if err := upgrade(path); err != nil {
		return nil, err
	}
	w, err := sql.Open("sqlite", dsn(path, false))
	if err != nil {
		return nil, err
	}
	w.SetMaxOpenConns(1)
	r, err := sql.Open("sqlite", dsn(path, true))
	if err != nil {
		w.Close()
		return nil, err
	}
	r.SetMaxOpenConns(4)
	s := &Store{w: w, r: r, path: path}
	if err := w.Ping(); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error {
	if s.pg {
		return s.w.Close()
	}
	return errors.Join(s.r.Close(), s.w.Close())
}

// Path returns where the database is.
func (s *Store) Path() string { return s.path }

// OnServer reports whether the data is on a PostgreSQL server.
func (s *Store) OnServer() bool { return s.pg }

const pgLock = 7_265_737_201 // any fixed number: only one program writes at a time

func openPostgres(address string) (*Store, error) {
	db, err := sql.Open("pgx", address)
	if err != nil {
		return nil, errors.New("the PostgreSQL address could not be read") // the real error can hold the password
	}
	db.SetMaxOpenConns(8)
	db.SetConnMaxIdleTime(5 * time.Minute)
	s := &Store{w: db, r: db, pg: true, path: address}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	all, err := scripts()
	if err != nil {
		return nil, err
	}
	// PostgreSQL can undo a whole failed upgrade, so no copy is needed.
	err = s.write(ctx, func(t *tx) error {
		if _, err := t.Exec("CREATE TABLE IF NOT EXISTS cairn_version (version BIGINT NOT NULL)"); err != nil {
			return err
		}
		version := 0
		if err := t.QueryRow("SELECT COALESCE(MAX(version),0) FROM cairn_version").Scan(&version); err != nil {
			return err
		}
		if version > len(all) {
			return fmt.Errorf("the data was written by a newer Cairn (format %d, this program knows %d)", version, len(all))
		}
		for ; version < len(all); version++ {
			if _, err := t.c.ExecContext(ctx, translate(all[version].sql, true)); err != nil {
				return fmt.Errorf("%s: %w", all[version].name, err)
			}
			if _, err := t.Exec("INSERT INTO cairn_version (version) VALUES (?)", version+1); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("PostgreSQL: %w", err)
	}
	return s, nil
}

type script struct{ name, sql string }

func scripts() ([]script, error) {
	entries, err := upgradeFiles.ReadDir("upgrades")
	if err != nil {
		return nil, err
	}
	var out []script
	for _, e := range entries {
		b, err := upgradeFiles.ReadFile("upgrades/" + e.Name())
		if err != nil {
			return nil, err
		}
		out = append(out, script{e.Name(), string(b)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out, nil
}

// upgrade runs missing upgrade scripts. An existing database is upgraded as a
// copy, which replaces the original only after it has passed its checks.
func upgrade(path string) error {
	all, err := scripts()
	if err != nil {
		return err
	}
	return upgradeWith(path, all)
}

func upgradeWith(path string, all []script) error {
	db, err := sql.Open("sqlite", dsn(path, false))
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(1)
	var version int
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		db.Close()
		return err
	}
	if version > len(all) {
		db.Close()
		return fmt.Errorf("the data was written by a newer Cairn (format %d, this program knows %d)", version, len(all))
	}
	if version == len(all) {
		return db.Close()
	}
	if version == 0 {
		return errors.Join(runScripts(db, all, 0), db.Close())
	}

	work := path + ".upgrade"
	for _, f := range []string{work, work + "-wal", work + "-shm"} {
		_ = os.Remove(f)
	}
	if _, err := db.Exec("VACUUM INTO ?", work); err != nil {
		db.Close()
		return err
	}
	if _, err := db.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		db.Close()
		return err
	}
	if err := db.Close(); err != nil {
		return err
	}
	cp, err := sql.Open("sqlite", dsn(work, false))
	if err != nil {
		return err
	}
	cp.SetMaxOpenConns(1)
	if err := runScripts(cp, all, version); err != nil {
		cp.Close()
		_ = os.Remove(work)
		return fmt.Errorf("data upgrade failed, nothing was changed: %w", err)
	}
	var check string
	if err := cp.QueryRow("PRAGMA integrity_check").Scan(&check); err != nil || check != "ok" {
		cp.Close()
		_ = os.Remove(work)
		return fmt.Errorf("the upgraded copy did not pass its check, nothing was changed: %s %w", check, err)
	}
	if _, err := cp.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		cp.Close()
		return err
	}
	if err := cp.Close(); err != nil {
		return err
	}
	old := fmt.Sprintf("%s.before-%d", path, len(all))
	if err := os.Rename(path, old); err != nil {
		return err
	}
	if err := os.Rename(work, path); err != nil {
		return errors.Join(err, os.Rename(old, path))
	}
	return nil
}

func runScripts(db *sql.DB, all []script, from int) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i := from; i < len(all); i++ {
		if _, err := tx.Exec(translate(all[i].sql, false)); err != nil {
			return fmt.Errorf("%s: %w", all[i].name, err)
		}
	}
	if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", len(all))); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) write(ctx context.Context, fn func(*tx) error) error {
	x, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer x.Rollback()
	t := &tx{x, ctx, s.pg}
	if s.pg {
		// The same promise SQLite gives: one writer at a time.
		if _, err := t.Exec("SELECT pg_advisory_xact_lock(?)", int64(pgLock)); err != nil {
			return err
		}
	}
	if err := fn(t); err != nil {
		return err
	}
	return x.Commit()
}

func (s *Store) read(ctx context.Context) *tx { return &tx{s.r, ctx, s.pg} }

func null(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// ---- History ----

// Event is one line of the append-only history. Facts hold only codes, ids
// and numbers, never a person's words.
type Event struct {
	Person, Task, Step, Name string
	Facts                    map[string]any
	Fingerprint              string
}

const firstHash = "0000000000000000000000000000000000000000000000000000000000000000"

func lineHash(previous string, number, at int64, person, task, step, event, facts, fingerprint string) string {
	line, _ := json.Marshal([]any{number, at, person, task, step, event, facts, fingerprint})
	h := sha256.New()
	h.Write([]byte(previous + "\n"))
	h.Write(line)
	return hex.EncodeToString(h.Sum(nil))
}

func record(t *tx, e Event) error {
	facts := "{}"
	if len(e.Facts) > 0 {
		b, err := json.Marshal(e.Facts)
		if err != nil {
			return err
		}
		facts = string(b)
	}
	var number int64
	previous := firstHash
	err := t.QueryRow("SELECT number, hash FROM history ORDER BY number DESC LIMIT 1").Scan(&number, &previous)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	number++
	at := now()
	_, err = t.Exec(`INSERT INTO history (number, at, person_id, task_id, step_id, event, facts, content_fingerprint, previous_hash, hash)
		VALUES (?,?,?,?,?,?,?,?,?,?)`, number, at, e.Person, null(e.Task), null(e.Step), e.Name, facts, null(e.Fingerprint), previous,
		lineHash(previous, number, at, e.Person, e.Task, e.Step, e.Name, facts, e.Fingerprint))
	return err
}

// Record writes one history line on its own.
func (s *Store) Record(ctx context.Context, e Event) error {
	return s.write(ctx, func(t *tx) error { return record(t, e) })
}

// VerifyHistory recalculates every hash. It returns the number of the first
// line that does not match, or 0 when all are intact.
func (s *Store) VerifyHistory(ctx context.Context) (int64, error) {
	rows, err := s.read(ctx).Query(`SELECT number, at, person_id, COALESCE(task_id,''), COALESCE(step_id,''), event, facts,
		COALESCE(content_fingerprint,''), previous_hash, hash FROM history ORDER BY number`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	want := firstHash
	var expect int64 = 1
	for rows.Next() {
		var n, at int64
		var person, task, step, event, facts, fp, prev, hash string
		if err := rows.Scan(&n, &at, &person, &task, &step, &event, &facts, &fp, &prev, &hash); err != nil {
			return 0, err
		}
		if n != expect || prev != want || hash != lineHash(prev, n, at, person, task, step, event, facts, fp) {
			return n, nil
		}
		want = hash
		expect++
	}
	return 0, rows.Err()
}

// putContent stores erasable text and returns its id and fingerprint.
func putContent(t *tx, person, mediaType, origin string, body []byte, keepDays int) (id, fingerprint string, err error) {
	key := make([]byte, 32)
	if _, err = rand.Read(key); err != nil {
		return
	}
	var expires any
	if keepDays > 0 {
		expires = now() + int64(keepDays)*24*3600*1000
	}
	if body == nil {
		body = []byte{}
	}
	id = NewID()
	_, err = t.Exec(`INSERT INTO content (id, person_id, media_type, origin, body, fingerprint_key, created_at, expires_at) VALUES (?,?,?,?,?,?,?,?)`,
		id, person, mediaType, origin, body, key, now(), expires)
	mac := hmac.New(sha256.New, key)
	mac.Write(body)
	return id, hex.EncodeToString(mac.Sum(nil)), err
}

// EraseExpired deletes text that is past its keeping time, with its search
// entries, and empties the write-ahead log so that no copy stays in it.
func (s *Store) EraseExpired(ctx context.Context) (int64, error) {
	return s.eraseText(ctx, "expires_at", now(), "expired")
}

// EraseOlder deletes texts from before a time, even when they would be kept
// longer. It is used when the disk limit is reached.
func (s *Store) EraseOlder(ctx context.Context, before int64) (int64, error) {
	return s.eraseText(ctx, "created_at", before, "disk_limit")
}

func (s *Store) eraseText(ctx context.Context, column string, before int64, reason string) (int64, error) {
	var n int64
	where := " WHERE expires_at IS NOT NULL AND " + column + " < ?"
	err := s.write(ctx, func(t *tx) error {
		if err := t.QueryRow("SELECT COUNT(*) FROM content"+where, before).Scan(&n); err != nil || n == 0 {
			return err
		}
		if _, err := t.Exec("DELETE FROM search WHERE ref_id IN (SELECT m.id FROM messages m WHERE m.content_id IN (SELECT id FROM content"+where+"))", before); err != nil {
			return err
		}
		if _, err := t.Exec("DELETE FROM content"+where, before); err != nil {
			return err
		}
		var owner string
		if err := t.QueryRow("SELECT id FROM people WHERE role='owner' LIMIT 1").Scan(&owner); err != nil {
			return err
		}
		return record(t, Event{Person: owner, Name: "content.erased", Facts: map[string]any{"count": n, "reason": reason}})
	})
	if err == nil && n > 0 && !s.pg {
		_, err = s.w.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)")
	}
	return n, err
}
