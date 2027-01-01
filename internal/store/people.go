package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"time"
)

// Person is someone who uses Cairn.
type Person struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Role       string `json:"role"` // owner, admin, member, viewer
	Language   string `json:"language"`
	TimeZone   string `json:"time_zone"`
	MonthLimit *int64 `json:"month_limit"`
	CreatedAt  int64  `json:"created_at"`
}

const personColumns = "id, name, role, language, time_zone, month_limit, created_at"

func (p *Person) fields() []any {
	return []any{&p.ID, &p.Name, &p.Role, &p.Language, &p.TimeZone, &p.MonthLimit, &p.CreatedAt}
}

func missing(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// Owner returns the owner, creating the record and the first agent on first use.
func (s *Store) Owner(ctx context.Context) (Person, error) {
	var p Person
	err := s.write(ctx, func(t *tx) error {
		err := t.QueryRow("SELECT " + personColumns + " FROM people WHERE role='owner' LIMIT 1").Scan(p.fields()...)
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		p = Person{ID: NewID(), Name: "Owner", Role: "owner", CreatedAt: now()}
		if _, err := t.Exec("INSERT INTO people (id, name, role, created_at) VALUES (?,?,?,?)", p.ID, p.Name, p.Role, p.CreatedAt); err != nil {
			return err
		}
		return addAgent(t, &Agent{Person: p.ID, Name: "Cairn", Main: true, Shared: true, Soul: FirstSoul, Abilities: []string{"*"}})
	})
	return p, err
}

// Person returns one person who still has access.
func (s *Store) Person(ctx context.Context, id string) (Person, error) {
	var p Person
	return p, missing(s.read(ctx).QueryRow("SELECT "+personColumns+" FROM people WHERE id=? AND removed_at IS NULL", id).Scan(p.fields()...))
}

// People lists everyone with access.
func (s *Store) People(ctx context.Context) ([]Person, error) {
	rows, err := s.read(ctx).Query("SELECT " + personColumns + " FROM people WHERE removed_at IS NULL ORDER BY id")
	return collect(rows, err, (*Person).fields)
}

// SavePerson adds a person when ID is empty, and changes one otherwise.
func (s *Store) SavePerson(ctx context.Context, by string, p *Person) error {
	return s.write(ctx, func(t *tx) error {
		event := "person.changed"
		if p.ID == "" {
			event = "person.added"
			p.ID, p.CreatedAt = NewID(), now()
			if _, err := t.Exec("INSERT INTO people (id, name, role, language, time_zone, month_limit, created_at) VALUES (?,?,?,?,?,?,?)",
				p.ID, p.Name, p.Role, p.Language, p.TimeZone, p.MonthLimit, p.CreatedAt); err != nil {
				return err
			}
		} else if _, err := t.Exec("UPDATE people SET name=?, role=?, language=?, time_zone=?, month_limit=? WHERE id=? AND removed_at IS NULL",
			p.Name, p.Role, p.Language, p.TimeZone, p.MonthLimit, p.ID); err != nil {
			return err
		}
		return record(t, Event{Person: by, Name: event, Facts: map[string]any{"person": p.ID, "role": p.Role}})
	})
}

// RemovePerson ends one person's access at once: sessions, chat links, jobs,
// tasks and connections. Nobody else is affected.
func (s *Store) RemovePerson(ctx context.Context, by, id string) error {
	return s.write(ctx, func(t *tx) error {
		at := now()
		r, err := t.Exec("UPDATE people SET removed_at=? WHERE id=? AND role<>'owner' AND removed_at IS NULL", at, id)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		for _, q := range []string{"UPDATE identities SET revoked_at=? WHERE person_id=? AND revoked_at IS NULL", "UPDATE jobs SET removed_at=? WHERE person_id=? AND removed_at IS NULL",
			"UPDATE permissions SET revoked_at=? WHERE person_id=? AND revoked_at IS NULL", "UPDATE agents SET archived_at=? WHERE person_id=? AND archived_at IS NULL"} {
			if _, err := t.Exec(q, at, id); err != nil {
				return err
			}
		}
		if _, err := t.Exec("UPDATE skills SET state='off' WHERE person_id=?", id); err != nil {
			return err
		}
		if _, err := t.Exec("UPDATE connections SET enabled=0 WHERE person_id=?", id); err != nil {
			return err
		}
		if _, err := t.Exec("DELETE FROM outbox WHERE person_id=? AND sent_at IS NULL", id); err != nil {
			return err
		}
		return record(t, Event{Person: by, Name: "person.removed", Facts: map[string]any{"person": id}})
	})
}

const (
	linkLife    = 5 * time.Minute
	inviteLife  = 24 * time.Hour
	codeLife    = 10 * time.Minute
	sessionLife = 30 * 24 * time.Hour
)

func randomSecret() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // never fails on supported systems
	return base64.RawURLEncoding.EncodeToString(b)
}

func hashSecret(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func (s *Store) oneTime(ctx context.Context, person, channel, secret string) error {
	return s.write(ctx, func(t *tx) error {
		_, err := t.Exec("INSERT INTO identities (id, person_id, channel, external_id, linked_at) VALUES (?,?,?,?,?)", NewID(), person, channel, hashSecret(secret), now())
		return err
	})
}

// NewSignInLink returns the secret of a link that works once, within 5 minutes.
func (s *Store) NewSignInLink(ctx context.Context, person string) (string, error) {
	secret := randomSecret()
	return secret, s.oneTime(ctx, person, "link", secret)
}

// NewInvitation is a sign-in link for another person. It works once, within a day.
func (s *Store) NewInvitation(ctx context.Context, person string) (string, error) {
	secret := randomSecret()
	return secret, s.oneTime(ctx, person, "invitation", secret)
}

// NewLinkCode returns a short code that links a phone within 10 minutes.
func (s *Store) NewLinkCode(ctx context.Context, person string) (string, error) {
	const letters = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // no look-alikes
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = letters[int(b[i])%len(letters)]
	}
	code := string(b)
	return code, s.oneTime(ctx, person, "code", code)
}

// use spends a one-time secret and returns whose it was.
func use(t *tx, secret string, lives map[string]time.Duration) (person string, err error) {
	for channel, life := range lives {
		var id string
		err := t.QueryRow(`SELECT i.id, i.person_id FROM identities i JOIN people p ON p.id=i.person_id
			WHERE i.channel=? AND i.external_id=? AND i.revoked_at IS NULL AND i.linked_at>? AND p.removed_at IS NULL`,
			channel, hashSecret(secret), now()-life.Milliseconds()).Scan(&id, &person)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = t.Exec("UPDATE identities SET revoked_at=? WHERE id=?", now(), id)
		return person, err
	}
	return "", ErrNotFound
}

// Session is a signed-in browser.
type Session struct {
	ID     string
	Person Person
}

// SignIn exchanges a link secret for a session secret.
func (s *Store) SignIn(ctx context.Context, link, label string) (string, error) {
	secret := randomSecret()
	err := s.write(ctx, func(t *tx) error {
		person, err := use(t, link, map[string]time.Duration{"link": linkLife, "invitation": inviteLife})
		if err != nil {
			return err
		}
		id := NewID()
		if _, err := t.Exec("INSERT INTO identities (id, person_id, channel, external_id, secret_hash, label, linked_at) VALUES (?,?,'web',?,?,?,?)",
			id, person, id, hashSecret(secret), label, now()); err != nil {
			return err
		}
		return record(t, Event{Person: person, Name: "identity.linked", Facts: map[string]any{"channel": "web", "identity": id}})
	})
	return secret, err
}

// FindSession returns the session a secret belongs to, if it is still valid.
func (s *Store) FindSession(ctx context.Context, secret string) (Session, error) {
	var out Session
	err := s.read(ctx).QueryRow(`SELECT i.id, p.id, p.name, p.role, p.language, p.time_zone, p.month_limit, p.created_at FROM identities i JOIN people p ON p.id=i.person_id
		WHERE i.channel='web' AND i.secret_hash=? AND i.revoked_at IS NULL AND i.linked_at>? AND p.removed_at IS NULL`,
		hashSecret(secret), now()-sessionLife.Milliseconds()).Scan(append([]any{&out.ID}, out.Person.fields()...)...)
	return out, missing(err)
}

// Identity is a place a person is signed in or linked.
type Identity struct {
	ID       string `json:"id"`
	Channel  string `json:"channel"`
	External string `json:"-"`
	Label    string `json:"label"`
	LinkedAt int64  `json:"linked_at"`
}

// Identities lists where a person is signed in.
func (s *Store) Identities(ctx context.Context, person string) ([]Identity, error) {
	rows, err := s.read(ctx).Query(`SELECT id, channel, external_id, label, linked_at FROM identities
		WHERE person_id=? AND revoked_at IS NULL AND (channel NOT IN ('web','link','code','invitation') OR (channel='web' AND linked_at>?)) ORDER BY id`, person, now()-sessionLife.Milliseconds())
	return collect(rows, err, func(i *Identity) []any { return []any{&i.ID, &i.Channel, &i.External, &i.Label, &i.LinkedAt} })
}

// EndIdentity signs a browser out or disconnects a phone.
func (s *Store) EndIdentity(ctx context.Context, person, id string) error {
	return s.write(ctx, func(t *tx) error {
		var channel string
		if err := t.QueryRow("UPDATE identities SET revoked_at=? WHERE id=? AND person_id=? AND revoked_at IS NULL RETURNING channel", now(), id, person).Scan(&channel); err != nil {
			return missing(err)
		}
		return record(t, Event{Person: person, Name: "identity.revoked", Facts: map[string]any{"channel": channel, "identity": id}})
	})
}

// LinkChat links a chat account to whoever made the code.
func (s *Store) LinkChat(ctx context.Context, channel, external, label, code string) (Person, error) {
	var p Person
	err := s.write(ctx, func(t *tx) error {
		person, err := use(t, code, map[string]time.Duration{"code": codeLife})
		if err != nil {
			return err
		}
		if err := t.QueryRow("SELECT "+personColumns+" FROM people WHERE id=?", person).Scan(p.fields()...); err != nil {
			return err
		}
		id := NewID()
		if _, err := t.Exec(`INSERT INTO identities (id, person_id, channel, external_id, label, linked_at) VALUES (?,?,?,?,?,?)
			ON CONFLICT (channel, external_id) DO UPDATE SET person_id=excluded.person_id, label=excluded.label, linked_at=excluded.linked_at, revoked_at=NULL`,
			id, person, channel, external, label, now()); err != nil {
			return err
		}
		return record(t, Event{Person: person, Name: "identity.linked", Facts: map[string]any{"channel": channel}})
	})
	return p, err
}

// WhoIs returns the person behind a linked chat account.
func (s *Store) WhoIs(ctx context.Context, channel, external string) (Person, error) {
	var p Person
	return p, missing(s.read(ctx).QueryRow(`SELECT p.id, p.name, p.role, p.language, p.time_zone, p.month_limit, p.created_at FROM identities i JOIN people p ON p.id=i.person_id
		WHERE i.channel=? AND i.external_id=? AND i.revoked_at IS NULL AND p.removed_at IS NULL`, channel, external).Scan(p.fields()...))
}

// ModelTest is the saved result of testing one AI model.
type ModelTest struct {
	Model, Result string
	TestedAt      int64
}

// SaveModelTest keeps the latest test of a model.
func (s *Store) SaveModelTest(ctx context.Context, m ModelTest) error {
	return s.write(ctx, func(t *tx) error {
		_, err := t.Exec("INSERT INTO model_tests (model, result, tested_at) VALUES (?,?,?) ON CONFLICT (model) DO UPDATE SET result=excluded.result, tested_at=excluded.tested_at",
			m.Model, m.Result, now())
		return err
	})
}

// ModelTests returns the latest test of every model.
func (s *Store) ModelTests(ctx context.Context) (map[string]ModelTest, error) {
	rows, err := s.read(ctx).Query("SELECT model, result, tested_at FROM model_tests")
	list, err := collect(rows, err, func(m *ModelTest) []any { return []any{&m.Model, &m.Result, &m.TestedAt} })
	out := map[string]ModelTest{}
	for _, m := range list {
		out[m.Model] = m
	}
	return out, err
}

// Mark remembers a small value. Read it with Marked.
func (s *Store) Mark(ctx context.Context, name, value string) error {
	return s.write(ctx, func(t *tx) error {
		_, err := t.Exec("INSERT INTO marks (name, value) VALUES (?,?) ON CONFLICT (name) DO UPDATE SET value=excluded.value", name, value)
		return err
	})
}

// Marked returns a remembered value, or an empty text.
func (s *Store) Marked(ctx context.Context, name string) (string, error) {
	var v string
	err := s.read(ctx).QueryRow("SELECT value FROM marks WHERE name=?", name).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return v, err
}

// LinkEmail lets a person send requests from an address. Every letter must hold
// the secret word, because a sender's address is easy to fake.
func (s *Store) LinkEmail(ctx context.Context, person, address, word string) error {
	return s.write(ctx, func(t *tx) error {
		if _, err := t.Exec(`INSERT INTO identities (id, person_id, channel, external_id, secret_hash, label, linked_at) VALUES (?,?,'email',?,?,?,?)
			ON CONFLICT (channel, external_id) DO UPDATE SET person_id=excluded.person_id, secret_hash=excluded.secret_hash, linked_at=excluded.linked_at, revoked_at=NULL`,
			NewID(), person, address, hashSecret(word), address, now()); err != nil {
			return err
		}
		return record(t, Event{Person: person, Name: "identity.linked", Facts: map[string]any{"channel": "email"}})
	})
}

// WhoWrites returns the person whose address and secret word these are.
func (s *Store) WhoWrites(ctx context.Context, address, word string) (Person, error) {
	var hash string
	err := s.read(ctx).QueryRow("SELECT COALESCE(secret_hash,'') FROM identities WHERE channel='email' AND external_id=? AND revoked_at IS NULL", address).Scan(&hash)
	if err != nil || hash == "" || hash != hashSecret(word) {
		return Person{}, ErrNotFound
	}
	return s.WhoIs(ctx, "email", address)
}

// MailLinked reports whether anyone may send requests by email.
func (s *Store) MailLinked(ctx context.Context) (bool, error) {
	var n int
	err := s.read(ctx).QueryRow("SELECT COUNT(*) FROM identities WHERE channel='email' AND revoked_at IS NULL").Scan(&n)
	return n > 0, err
}

// SentToday counts messages of a channel that Cairn started by itself.
func (s *Store) SentToday(ctx context.Context, person, channel string, since int64) (int, error) {
	var n int
	return n, s.read(ctx).QueryRow("SELECT COUNT(*) FROM outbox WHERE person_id=? AND channel=? AND urgent=0 AND sent_at>=?", person, channel, since).Scan(&n)
}
