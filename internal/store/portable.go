package store

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// The portable form is one JSON value on each line. It is the same for SQLite
// and PostgreSQL, so it serves backups, moving to another computer, and moving
// between the two databases.

// tables in an order in which every reference already exists.
var tables = []string{"people", "identities", "agents", "agent_versions", "profiles", "chats", "content", "messages", "jobs", "tasks", "skills", "skill_versions", "skill_choices", "steps", "approvals", "permissions", "folders",
	"spending", "memories", "connections", "abilities", "plugins", "recipes", "outbox", "model_tests", "marks", "history"}

type head struct {
	Table   string   `json:"table"`
	Columns []string `json:"columns"`
}

// Dump writes everything except keys, which are not in the database.
func (s *Store) Dump(ctx context.Context, w io.Writer) error {
	x, err := s.r.BeginTx(ctx, nil) // one moment in time
	if err != nil {
		return err
	}
	defer x.Rollback()
	t := &tx{x, ctx, s.pg}
	if s.pg {
		if _, err := t.Exec("SET TRANSACTION ISOLATION LEVEL REPEATABLE READ READ ONLY"); err != nil {
			return err
		}
	}
	out := json.NewEncoder(w)
	out.SetEscapeHTML(false)
	all, err := scripts()
	if err != nil {
		return err
	}
	if err := out.Encode(map[string]any{"cairn": "data", "format": len(all)}); err != nil {
		return err
	}
	for _, name := range tables {
		rows, err := t.Query("SELECT * FROM " + name + " ORDER BY 1, 2")
		if err != nil {
			return err
		}
		columns, err := rows.Columns()
		if err == nil {
			err = out.Encode(head{name, columns})
		}
		for err == nil && rows.Next() {
			values := make([]any, len(columns))
			into := make([]any, len(columns))
			for i := range values {
				into[i] = &values[i]
			}
			if err = rows.Scan(into...); err != nil {
				break
			}
			for i, v := range values {
				if b, ok := v.([]byte); ok {
					values[i] = map[string]string{"b": base64.StdEncoding.EncodeToString(b)}
				}
			}
			err = out.Encode(values)
		}
		if err == nil {
			err = rows.Err()
		}
		rows.Close()
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return out.Encode(map[string]bool{"end": true})
}

// Load replaces everything with a dump. It happens completely or not at all.
func (s *Store) Load(ctx context.Context, r io.Reader) error {
	all, err := scripts()
	if err != nil {
		return err
	}
	return s.erase(ctx, func(t *tx) error {
		off, on := []string{"DROP TRIGGER history_no_update", "DROP TRIGGER history_no_delete"}, []string{}
		if s.pg {
			off, on = []string{"ALTER TABLE history DISABLE TRIGGER USER"}, []string{"ALTER TABLE history ENABLE TRIGGER USER"}
		} else {
			on = []string{"CREATE TRIGGER history_no_update BEFORE UPDATE ON history BEGIN SELECT RAISE(ABORT, 'history is append-only'); END",
				"CREATE TRIGGER history_no_delete BEFORE DELETE ON history BEGIN SELECT RAISE(ABORT, 'history is append-only'); END"}
		}
		for _, q := range off {
			if _, err := t.Exec(q); err != nil {
				return err
			}
		}
		if _, err := t.Exec("DELETE FROM search"); err != nil {
			return err
		}
		for _, q := range []string{"UPDATE tasks SET parent_id=NULL, replay_of=NULL", "UPDATE memories SET conflicts_with=NULL"} {
			if _, err := t.Exec(q); err != nil {
				return err
			}
		}
		for i := len(tables) - 1; i >= 0; i-- {
			if _, err := t.Exec("DELETE FROM " + tables[i]); err != nil {
				return err
			}
		}
		known := map[string]bool{}
		for _, n := range tables {
			known[n] = true
		}
		in := bufio.NewReaderSize(r, 1<<20)
		first, ended, insert, width := true, false, "", 0
		for {
			line, err := in.ReadBytes('\n')
			if len(line) > 1 {
				switch {
				case first:
					var h struct {
						Cairn  string
						Format int
					}
					if json.Unmarshal(line, &h) != nil || h.Cairn != "data" {
						return fmt.Errorf("this is not a Cairn file")
					}
					if h.Format < 1 || h.Format > len(all) {
						return fmt.Errorf("this file has format %d, and this program knows formats up to %d", h.Format, len(all))
					}
					first = false
				case line[0] == '{':
					var h struct {
						head
						End bool
					}
					if err := json.Unmarshal(line, &h); err != nil {
						return err
					}
					if h.End {
						ended = true
						break
					}
					if !known[h.Table] {
						return fmt.Errorf("unknown table %q", h.Table)
					}
					for _, c := range h.Columns {
						if strings.Trim(c, "abcdefghijklmnopqrstuvwxyz_") != "" {
							return fmt.Errorf("unknown column %q", c)
						}
					}
					width = len(h.Columns)
					insert = "INSERT INTO " + h.Table + " (" + strings.Join(h.Columns, ",") + ") VALUES (" + strings.TrimSuffix(strings.Repeat("?,", width), ",") + ")"
				default:
					d := json.NewDecoder(strings.NewReader(string(line)))
					d.UseNumber()
					var values []any
					if err := d.Decode(&values); err != nil {
						return err
					}
					if len(values) != width || insert == "" {
						return fmt.Errorf("a line has the wrong number of values")
					}
					for i, v := range values {
						switch x := v.(type) {
						case json.Number:
							if values[i], err = x.Int64(); err != nil {
								return err
							}
							err = nil
						case map[string]any:
							s, _ := x["b"].(string)
							b, bad := base64.StdEncoding.DecodeString(s)
							if bad != nil {
								return bad
							}
							values[i] = b
						}
					}
					if _, err := t.Exec(insert, values...); err != nil {
						return fmt.Errorf("%s: %w", strings.Fields(insert)[2], err)
					}
				}
			}
			if err == io.EOF {
				break
			}
			if err != nil {
				return err
			}
		}
		if !ended {
			return fmt.Errorf("the file is incomplete")
		}
		if err := t.reindex(); err != nil {
			return err
		}
		for _, q := range on {
			if _, err := t.Exec(q); err != nil {
				return err
			}
		}
		return nil
	})
}

func (t *tx) reindex() error {
	type item struct {
		id, person string
		body       []byte
	}
	for kind, q := range map[string]string{
		"message": "SELECT m.id, m.person_id, c.body FROM messages m JOIN content c ON c.id=m.content_id WHERE m.id>? ORDER BY m.id LIMIT 500",
		"memory":  "SELECT id, person_id, fact FROM memories WHERE state='accepted' AND id>? ORDER BY id LIMIT 500"} {
		for after := ""; ; {
			rows, err := t.Query(q, after)
			list, err := collect(rows, err, func(i *item) []any { return []any{&i.id, &i.person, &i.body} })
			if err != nil {
				return err
			}
			for _, i := range list {
				if err := addSearch(t, i.person, kind, i.id, string(i.body)); err != nil {
					return err
				}
				after = i.id
			}
			if len(list) < 500 {
				break
			}
		}
	}
	return nil
}
