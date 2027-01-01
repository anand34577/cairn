package store

import (
	"context"
	"database/sql"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// SQL is written once, for SQLite. This file is all that differs for PostgreSQL.

type conn interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// tx runs statements in the right dialect.
type tx struct {
	c   conn
	ctx context.Context
	pg  bool
}

func (t *tx) Exec(q string, args ...any) (sql.Result, error) {
	return t.c.ExecContext(t.ctx, t.sql(q), t.args(args)...)
}
func (t *tx) Query(q string, args ...any) (*sql.Rows, error) {
	return t.c.QueryContext(t.ctx, t.sql(q), t.args(args)...)
}
func (t *tx) QueryRow(q string, args ...any) *sql.Row {
	return t.c.QueryRowContext(t.ctx, t.sql(q), t.args(args)...)
}

func (t *tx) sql(q string) string {
	if !t.pg {
		return q
	}
	var b strings.Builder
	n, quoted := 0, false
	for _, r := range q {
		if r == '\'' {
			quoted = !quoted
		}
		if r == '?' && !quoted {
			n++
			b.WriteString("$" + strconv.Itoa(n))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func (t *tx) args(in []any) []any {
	for i, a := range in {
		if v, ok := a.(bool); ok { // flags are whole numbers in both
			in[i] = 0
			if v {
				in[i] = 1
			}
		}
		if s, ok := a.(string); ok && t.pg && strings.ContainsRune(s, 0) {
			in[i] = strings.ReplaceAll(s, "\x00", "") // PostgreSQL text cannot hold it
		}
	}
	return in
}

var (
	pgTypes = regexp.MustCompile(`\b(TEXT|INTEGER|BLOB)\b(\[\])?`)
	comment = regexp.MustCompile(`(?m)--.*$`)
)

// translate picks the parts of an upgrade script meant for this database.
func translate(script string, pg bool) string {
	var out strings.Builder
	keep := true
	for line := range strings.Lines(script) {
		switch strings.TrimSpace(line) {
		case "-- sqlite only":
			keep = !pg
			continue
		case "-- postgres only":
			keep = pg
			continue
		case "-- both":
			keep = true
			continue
		}
		if keep {
			out.WriteString(line)
		}
	}
	if !pg {
		return out.String()
	}
	return pgTypes.ReplaceAllStringFunc(comment.ReplaceAllString(out.String(), ""), func(t string) string {
		switch t {
		case "INTEGER":
			return "BIGINT"
		case "BLOB":
			return "BYTEA"
		case "TEXT":
			return `TEXT COLLATE "C"` // ids must sort the same everywhere
		}
		return t
	})
}

// words splits text for searching. Hindi vowel signs stay inside their word.
func words(s string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.Is(unicode.Mn, r) && !unicode.Is(unicode.Mc, r)
	}) {
		if !seen[w] && len(w) < 200 {
			seen[w] = true
			out = append(out, w)
		}
	}
	return out
}

func addSearch(t *tx, person, kind, ref, body string) error {
	if t.pg {
		_, err := t.Exec("INSERT INTO search (words, body, kind, ref_id, person_id) VALUES (?,?,?,?,?)", words(body), strings.ReplaceAll(body, "\x00", ""), kind, ref, person)
		return err
	}
	_, err := t.Exec("INSERT INTO search (body, kind, ref_id, person_id) VALUES (?,?,?,?)", body, kind, ref, person)
	return err
}

// Hit is one search result.
type Hit struct {
	Kind string `json:"kind"`
	Ref  string `json:"ref"`
	Text string `json:"text"`
}

// Search finds whole words, best matches first. With all, every word must be there.
func (s *Store) Search(ctx context.Context, person, kind, query string, all bool, limit int) ([]Hit, error) {
	w := words(query)
	if len(w) == 0 {
		return []Hit{}, nil
	}
	if len(w) > 40 {
		w = w[:40]
	}
	t := s.read(ctx)
	filter, args := "", []any{}
	if kind != "" {
		filter, args = " AND kind=?", []any{kind}
	}
	var rows *sql.Rows
	var err error
	if s.pg {
		op := "&&"
		if all {
			op = "@>"
		}
		rows, err = t.Query("SELECT kind, ref_id, body FROM search WHERE words "+op+" ? AND person_id=?"+filter+
			" ORDER BY cardinality(ARRAY(SELECT unnest(words) INTERSECT SELECT unnest(?::text[]))) DESC, ref_id DESC LIMIT ?", append(append([]any{w, person}, args...), w, limit)...)
	} else {
		quoted := make([]string, len(w))
		for i, x := range w {
			quoted[i] = `"` + strings.ReplaceAll(x, `"`, "") + `"`
		}
		sep := " OR "
		if all {
			sep = " "
		}
		rows, err = t.Query("SELECT kind, ref_id, body FROM search WHERE search MATCH ? AND person_id=?"+filter+" ORDER BY rank LIMIT ?",
			append(append([]any{strings.Join(quoted, sep), person}, args...), limit)...)
	}
	return collect(rows, err, func(h *Hit) []any { return []any{&h.Kind, &h.Ref, &h.Text} })
}

// collect reads every row into a list.
func collect[T any](rows *sql.Rows, err error, fields func(*T) []any) ([]T, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		var v T
		if err := rows.Scan(fields(&v)...); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
