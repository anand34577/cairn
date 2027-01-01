package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

// FirstSoul is the character of the first agent. People change it as they like.
const FirstSoul = `Calm, warm and direct. You care about getting it right more than sounding clever.
You answer first and explain after. You say when you are not sure.
You are light company: friendly, never flattering, and you never pretend to be a person.`

// Agent is a helper with its own character, way of working and abilities.
type Agent struct {
	ID        string   `json:"id"`
	Person    string   `json:"person_id"`
	Name      string   `json:"name"`
	About     string   `json:"about"`
	Soul      string   `json:"soul"`
	Work      string   `json:"work"`
	Model     string   `json:"model"`
	Thinking  string   `json:"thinking"`
	Abilities []string `json:"abilities"`
	Team      []string `json:"team"`
	Shared    bool     `json:"shared"`
	Main      bool     `json:"main"`
	Source    string   `json:"source,omitempty"`
	CreatedAt int64    `json:"created_at"`
	UpdatedAt int64    `json:"updated_at"`
}

// list is a JSON list in a text column.
type list struct{ to *[]string }

func (l list) Scan(v any) error {
	var b []byte
	switch x := v.(type) {
	case string:
		b = []byte(x)
	case []byte:
		b = x
	}
	if err := json.Unmarshal(b, l.to); err != nil {
		return err
	}
	if *l.to == nil {
		*l.to = []string{}
	}
	return nil
}

func jsonText(v any) string {
	b, _ := json.Marshal(v)
	if string(b) == "null" {
		return "[]"
	}
	return string(b)
}

const agentColumns = "id, person_id, name, about, soul, work, model, thinking, abilities, team, shared, main, source, created_at, updated_at"

func (a *Agent) fields() []any {
	return []any{&a.ID, &a.Person, &a.Name, &a.About, &a.Soul, &a.Work, &a.Model, &a.Thinking, list{&a.Abilities}, list{&a.Team}, &a.Shared, &a.Main, &a.Source, &a.CreatedAt, &a.UpdatedAt}
}

func addAgent(t *tx, a *Agent) error {
	a.ID, a.CreatedAt, a.UpdatedAt = NewID(), now(), now()
	if _, err := t.Exec("INSERT INTO agents ("+agentColumns+") VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)", a.ID, a.Person, a.Name, a.About, a.Soul, a.Work, a.Model, a.Thinking,
		jsonText(a.Abilities), jsonText(a.Team), a.Shared, a.Main, a.Source, a.CreatedAt, a.UpdatedAt); err != nil {
		return err
	}
	return agentVersion(t, a, a.Person)
}

func agentVersion(t *tx, a *Agent, by string) error {
	var n int64
	if err := t.QueryRow("SELECT COALESCE(MAX(number),0)+1 FROM agent_versions WHERE agent_id=?", a.ID).Scan(&n); err != nil {
		return err
	}
	b, err := json.Marshal(a)
	if err != nil {
		return err
	}
	if _, err := t.Exec("INSERT INTO agent_versions (agent_id, number, body, saved_by, saved_at) VALUES (?,?,?,?,?)", a.ID, n, string(b), by, now()); err != nil {
		return err
	}
	if _, err := t.Exec("DELETE FROM agent_versions WHERE agent_id=? AND number<=?", a.ID, n-50); err != nil {
		return err
	}
	return record(t, Event{Person: by, Name: "agent.saved", Facts: map[string]any{"agent": a.ID, "version": n}})
}

// Agents lists the agents a person may use: their own and shared ones.
func (s *Store) Agents(ctx context.Context, person string) ([]Agent, error) {
	rows, err := s.read(ctx).Query("SELECT "+agentColumns+" FROM agents WHERE archived_at IS NULL AND (person_id=? OR shared=1) ORDER BY main DESC, id", person)
	return collect(rows, err, (*Agent).fields)
}

// Agent returns one agent a person may use. An empty id means the main one.
func (s *Store) Agent(ctx context.Context, person, id string) (Agent, error) {
	var a Agent
	t := s.read(ctx)
	if id == "" {
		return a, missing(t.QueryRow("SELECT " + agentColumns + " FROM agents WHERE main=1 AND archived_at IS NULL LIMIT 1").Scan(a.fields()...))
	}
	return a, missing(t.QueryRow("SELECT "+agentColumns+" FROM agents WHERE id=? AND archived_at IS NULL AND (person_id=? OR shared=1)", id, person).Scan(a.fields()...))
}

// AnyAgent returns an agent even when it was removed, so old tasks can be read.
func (s *Store) AnyAgent(ctx context.Context, id string) (Agent, error) {
	var a Agent
	return a, missing(s.read(ctx).QueryRow("SELECT "+agentColumns+" FROM agents WHERE id=?", id).Scan(a.fields()...))
}

// SaveAgent adds an agent when ID is empty, and changes one of the person's own otherwise.
func (s *Store) SaveAgent(ctx context.Context, by string, a *Agent) error {
	return s.write(ctx, func(t *tx) error {
		if a.ID == "" {
			return addAgent(t, a)
		}
		a.UpdatedAt = now()
		r, err := t.Exec("UPDATE agents SET name=?, about=?, soul=?, work=?, model=?, thinking=?, abilities=?, team=?, shared=?, updated_at=? WHERE id=? AND archived_at IS NULL",
			a.Name, a.About, a.Soul, a.Work, a.Model, a.Thinking, jsonText(a.Abilities), jsonText(a.Team), a.Shared, a.UpdatedAt, a.ID)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return agentVersion(t, a, by)
	})
}

// UndoAgent returns an agent to its earlier version.
func (s *Store) UndoAgent(ctx context.Context, id, by string) error {
	return s.write(ctx, func(t *tx) error {
		var n int64
		var body string
		if err := t.QueryRow("SELECT COALESCE(MAX(number),0) FROM agent_versions WHERE agent_id=?", id).Scan(&n); err != nil {
			return err
		}
		if err := t.QueryRow("SELECT body FROM agent_versions WHERE agent_id=? AND number=?", id, n-1).Scan(&body); err != nil {
			return missing(err)
		}
		var a Agent
		if err := json.Unmarshal([]byte(body), &a); err != nil {
			return err
		}
		if _, err := t.Exec("UPDATE agents SET name=?, about=?, soul=?, work=?, model=?, thinking=?, abilities=?, team=?, shared=?, updated_at=? WHERE id=?",
			a.Name, a.About, a.Soul, a.Work, a.Model, a.Thinking, jsonText(a.Abilities), jsonText(a.Team), a.Shared, now(), id); err != nil {
			return err
		}
		if _, err := t.Exec("DELETE FROM agent_versions WHERE agent_id=? AND number=?", id, n); err != nil {
			return err
		}
		return record(t, Event{Person: by, Name: "agent.restored", Facts: map[string]any{"agent": id, "version": n - 1}})
	})
}

// RemoveAgent puts an agent away. Its old tasks can still be read.
func (s *Store) RemoveAgent(ctx context.Context, id, by string) error {
	return s.write(ctx, func(t *tx) error {
		r, err := t.Exec("UPDATE agents SET archived_at=? WHERE id=? AND main=0 AND archived_at IS NULL", now(), id)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		if _, err := t.Exec("UPDATE jobs SET paused=1 WHERE agent_id=?", id); err != nil {
			return err
		}
		return record(t, Event{Person: by, Name: "agent.removed", Facts: map[string]any{"agent": id}})
	})
}

// Profile is how one person wants to be treated.
type Profile struct {
	Agent    string `json:"agent_id"` // empty means every agent
	CallMe   string `json:"call_me"`
	AboutMe  string `json:"about_me"`
	Tone     string `json:"tone"`
	Length   string `json:"length"`
	Language string `json:"language"`
	Wishes   string `json:"wishes"`
}

// Over fills the gaps of a personal profile for one agent from the general one.
func (p Profile) Over(general Profile) Profile {
	pick := func(a, b string) string {
		if a != "" {
			return a
		}
		return b
	}
	out := Profile{Agent: p.Agent, CallMe: pick(p.CallMe, general.CallMe), AboutMe: general.AboutMe, Tone: pick(p.Tone, general.Tone),
		Length: pick(p.Length, general.Length), Language: pick(p.Language, general.Language), Wishes: general.Wishes}
	out.AboutMe = strings.TrimSpace(general.AboutMe + "\n" + p.AboutMe)
	out.Wishes = strings.TrimSpace(general.Wishes + "\n" + p.Wishes)
	return out
}

// Profile returns what a person saved for one agent, or for all when agent is empty.
func (s *Store) Profile(ctx context.Context, person, agent string) (Profile, error) {
	p := Profile{Agent: agent}
	err := missing(s.read(ctx).QueryRow("SELECT call_me, about_me, tone, length, language, wishes FROM profiles WHERE person_id=? AND agent_id=?", person, agent).
		Scan(&p.CallMe, &p.AboutMe, &p.Tone, &p.Length, &p.Language, &p.Wishes))
	if errors.Is(err, ErrNotFound) {
		err = nil
	}
	return p, err
}

// SaveProfile keeps a person's wishes.
func (s *Store) SaveProfile(ctx context.Context, person string, p Profile) error {
	return s.write(ctx, func(t *tx) error {
		if _, err := t.Exec(`INSERT INTO profiles (person_id, agent_id, call_me, about_me, tone, length, language, wishes, updated_at) VALUES (?,?,?,?,?,?,?,?,?)
			ON CONFLICT (person_id, agent_id) DO UPDATE SET call_me=excluded.call_me, about_me=excluded.about_me, tone=excluded.tone, length=excluded.length,
			language=excluded.language, wishes=excluded.wishes, updated_at=excluded.updated_at`, person, p.Agent, p.CallMe, p.AboutMe, p.Tone, p.Length, p.Language, p.Wishes, now()); err != nil {
			return err
		}
		return record(t, Event{Person: person, Name: "profile.saved", Facts: map[string]any{"agent": p.Agent}})
	})
}
