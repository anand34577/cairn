package store

import (
	"context"
	"encoding/json"
	"errors"
)

// ---- Folders and standing permissions ----

// Folder is a place agents may use for one person.
type Folder struct {
	ID        string `json:"id"`
	Path      string `json:"path"`
	CanChange bool   `json:"can_change"`
}

func (s *Store) Folders(ctx context.Context, person string) ([]Folder, error) {
	rows, err := s.read(ctx).Query("SELECT id, path, can_change FROM folders WHERE person_id=? ORDER BY path", person)
	return collect(rows, err, func(f *Folder) []any { return []any{&f.ID, &f.Path, &f.CanChange} })
}

func (s *Store) AddFolder(ctx context.Context, person, path string, canChange bool) error {
	return s.write(ctx, func(t *tx) error {
		id := NewID()
		if _, err := t.Exec("INSERT INTO folders (id, person_id, path, can_change, created_at) VALUES (?,?,?,?,?) ON CONFLICT (person_id, path) DO UPDATE SET can_change=excluded.can_change", id, person, path, canChange, now()); err != nil {
			return err
		}
		return record(t, Event{Person: person, Name: "folder.allowed", Facts: map[string]any{"folder": id}})
	})
}

func (s *Store) RemoveFolder(ctx context.Context, person, id string) error {
	return s.remove(ctx, person, id, "DELETE FROM folders WHERE id=? AND person_id=?", "folder.removed")
}

func (s *Store) remove(ctx context.Context, person, id, q, event string) error {
	return s.write(ctx, func(t *tx) error {
		r, err := t.Exec(q, id, person)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return record(t, Event{Person: person, Name: event, Facts: map[string]any{"id": id}})
	})
}

// Permission is a standing yes.
type Permission struct {
	ID          string `json:"id"`
	Ability     string `json:"ability"`
	Destination string `json:"destination"`
	JobID       string `json:"job_id,omitempty"`
	PerDay      int    `json:"per_day"`
	Until       int64  `json:"until"`
	CreatedAt   int64  `json:"created_at"`
}

func (s *Store) Permissions(ctx context.Context, person string) ([]Permission, error) {
	rows, err := s.read(ctx).Query("SELECT id, ability, destination, COALESCE(job_id,''), per_day, until, created_at FROM permissions WHERE person_id=? AND revoked_at IS NULL AND until>? ORDER BY id", person, now())
	return collect(rows, err, func(p *Permission) []any {
		return []any{&p.ID, &p.Ability, &p.Destination, &p.JobID, &p.PerDay, &p.Until, &p.CreatedAt}
	})
}

func (s *Store) AddPermission(ctx context.Context, person string, p *Permission) error {
	p.ID, p.CreatedAt = NewID(), now()
	return s.write(ctx, func(t *tx) error {
		if _, err := t.Exec("INSERT INTO permissions (id, person_id, ability, destination, job_id, per_day, until, created_at) VALUES (?,?,?,?,?,?,?,?)", p.ID, person, p.Ability, p.Destination, null(p.JobID), p.PerDay, p.Until, p.CreatedAt); err != nil {
			return err
		}
		return record(t, Event{Person: person, Name: "permission.given", Facts: map[string]any{"permission": p.ID, "ability": p.Ability, "per_day": p.PerDay, "until": p.Until}})
	})
}

func (s *Store) RemovePermission(ctx context.Context, person, id string) error {
	return s.remove(ctx, person, id, "UPDATE permissions SET revoked_at=1 WHERE id=? AND person_id=? AND revoked_at IS NULL", "permission.removed")
}

// UsedToday counts how often a standing permission was used since a time.
func (s *Store) UsedToday(ctx context.Context, permission string, since int64) (int, error) {
	var n int
	return n, s.read(ctx).QueryRow("SELECT COUNT(*) FROM steps WHERE rule=? AND started_at>=?", "standing:"+permission, since).Scan(&n)
}

// ---- Memory ----

// Memory is one fact about a person.
type Memory struct {
	ID         string `json:"id"`
	Agent      string `json:"agent_id,omitempty"`
	Fact       string `json:"fact"`
	State      string `json:"state"`
	Origin     string `json:"origin"`
	SourceTask string `json:"source_task_id,omitempty"`
	Conflicts  string `json:"conflicts_with,omitempty"`
	CreatedAt  int64  `json:"created_at"`
	AcceptedAt int64  `json:"accepted_at,omitempty"`
}

const memoryColumns = "id, agent_id, fact, state, origin, COALESCE(source_task_id,''), COALESCE(conflicts_with,''), created_at, COALESCE(accepted_at,0)"

func (m *Memory) fields() []any {
	return []any{&m.ID, &m.Agent, &m.Fact, &m.State, &m.Origin, &m.SourceTask, &m.Conflicts, &m.CreatedAt, &m.AcceptedAt}
}

// Memories lists a person's facts, suggestions first.
func (s *Store) Memories(ctx context.Context, person string) ([]Memory, error) {
	rows, err := s.read(ctx).Query("SELECT "+memoryColumns+" FROM memories WHERE person_id=? AND (expires_at IS NULL OR expires_at>?) ORDER BY state DESC, id DESC", person, now())
	return collect(rows, err, (*Memory).fields)
}

// Facts returns the accepted facts an agent may use that match the words, best first.
func (s *Store) Facts(ctx context.Context, person, agent, query string, limit int) ([]Memory, error) {
	hits, err := s.Search(ctx, person, "memory", query, false, limit*2)
	if err != nil {
		return nil, err
	}
	out := []Memory{}
	for _, h := range hits {
		var m Memory
		err := s.read(ctx).QueryRow("SELECT "+memoryColumns+" FROM memories WHERE id=? AND person_id=? AND state='accepted' AND agent_id IN ('',?)", h.Ref, person, agent).Scan(m.fields()...)
		if err = missing(err); errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if out = append(out, m); len(out) == limit {
			break
		}
	}
	return out, nil
}

// ErrTooMany means a daily limit was reached.
var ErrTooMany = errors.New("limit reached")

// SaveMemory adds or changes a fact. Only accepted facts can be found by agents.
// Suggestions are limited to a number a day and expire after two weeks.
func (s *Store) SaveMemory(ctx context.Context, person string, m *Memory, mostToday int, dayStart int64) error {
	return s.write(ctx, func(t *tx) error {
		event := "memory.accepted"
		var accepted, expires any
		if m.State == "accepted" {
			m.AcceptedAt = now()
			accepted = m.AcceptedAt
		} else {
			event, expires = "memory.suggested", now()+14*24*3600*1000
			var n int
			if err := t.QueryRow("SELECT COUNT(*) FROM memories WHERE person_id=? AND origin<>'owner' AND created_at>=?", person, dayStart).Scan(&n); err != nil {
				return err
			}
			if mostToday > 0 && n >= mostToday {
				return ErrTooMany
			}
		}
		if m.ID == "" {
			m.ID, m.CreatedAt = NewID(), now()
			if _, err := t.Exec("INSERT INTO memories (id, person_id, agent_id, fact, state, origin, source_task_id, conflicts_with, created_at, accepted_at, expires_at) VALUES (?,?,?,?,?,?,?,?,?,?,?)",
				m.ID, person, m.Agent, m.Fact, m.State, m.Origin, null(m.SourceTask), null(m.Conflicts), m.CreatedAt, accepted, expires); err != nil {
				return err
			}
		} else {
			r, err := t.Exec("UPDATE memories SET fact=?, agent_id=?, state=?, accepted_at=?, expires_at=? WHERE id=? AND person_id=?", m.Fact, m.Agent, m.State, accepted, expires, m.ID, person)
			if err != nil {
				return err
			}
			if n, _ := r.RowsAffected(); n == 0 {
				return ErrNotFound
			}
		}
		if _, err := t.Exec("DELETE FROM search WHERE ref_id=?", m.ID); err != nil {
			return err
		}
		if m.State == "accepted" {
			if err := addSearch(t, person, "memory", m.ID, m.Fact); err != nil {
				return err
			}
		}
		return record(t, Event{Person: person, Task: m.SourceTask, Name: event, Facts: map[string]any{"memory": m.ID, "origin": m.Origin}})
	})
}

// Forget deletes a fact, its search entry and the stored text it came from.
func (s *Store) Forget(ctx context.Context, person, id string) error {
	return s.erase(ctx, func(t *tx) error {
		var task string
		if err := t.QueryRow("SELECT COALESCE(source_task_id,'') FROM memories WHERE id=? AND person_id=?", id, person).Scan(&task); err != nil {
			return missing(err)
		}
		if _, err := t.Exec("UPDATE memories SET conflicts_with=NULL WHERE conflicts_with=?", id); err != nil {
			return err
		}
		if _, err := t.Exec("DELETE FROM memories WHERE id=?", id); err != nil {
			return err
		}
		if _, err := t.Exec("DELETE FROM search WHERE ref_id=? OR ref_id IN (SELECT id FROM messages WHERE task_id=?)", id, task); err != nil {
			return err
		}
		if task != "" {
			if err := eraseTaskText(t, "SELECT id FROM tasks WHERE id=? OR parent_id=?", task, task); err != nil {
				return err
			}
			if _, err := t.Exec("UPDATE tasks SET title='' WHERE id=?", task); err != nil {
				return err
			}
			if _, err := t.Exec("UPDATE chats SET title=COALESCE((SELECT x.title FROM tasks x WHERE x.chat_id=chats.id AND x.title<>'' ORDER BY x.id LIMIT 1),'…') WHERE id=(SELECT chat_id FROM tasks WHERE id=?)", task); err != nil {
				return err
			}
		}
		return record(t, Event{Person: person, Name: "memory.forgotten", Facts: map[string]any{"memory": id}})
	})
}

// Unremember removes a fact that was just saved. The chat it came from stays.
func (s *Store) Unremember(ctx context.Context, person, id string) error {
	return s.erase(ctx, func(t *tx) error {
		if _, err := t.Exec("UPDATE memories SET conflicts_with=NULL WHERE conflicts_with=?", id); err != nil {
			return err
		}
		r, err := t.Exec("DELETE FROM memories WHERE id=? AND person_id=?", id, person)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		if _, err := t.Exec("DELETE FROM search WHERE ref_id=?", id); err != nil {
			return err
		}
		return record(t, Event{Person: person, Name: "memory.forgotten", Facts: map[string]any{"memory": id}})
	})
}

// ---- Jobs ----

// Job is work that starts by itself.
type Job struct {
	ID          string `json:"id"`
	Person      string `json:"-"`
	Agent       string `json:"agent_id"`
	Chat        string `json:"chat_id,omitempty"`
	Name        string `json:"name"`
	Ask         string `json:"ask"`
	Rule        string `json:"rule"`
	Watch       string `json:"watch"`
	WatchPart   string `json:"watch_part"`
	LastHash    string `json:"-"`
	IfMissed    string `json:"if_missed"`
	CostLimit   int64  `json:"cost_limit"`
	NextRun     int64  `json:"next_run_at,omitempty"`
	LastRun     int64  `json:"last_run_at,omitempty"`
	LastProblem string `json:"last_problem,omitempty"`
	Paused      bool   `json:"paused"`
}

const jobColumns = "id, person_id, agent_id, COALESCE(chat_id,''), name, ask, rule, watch, watch_part, last_value_hash, if_missed, cost_limit, COALESCE(next_run_at,0), COALESCE(last_run_at,0), last_problem, paused"

func (j *Job) fields() []any {
	return []any{&j.ID, &j.Person, &j.Agent, &j.Chat, &j.Name, &j.Ask, &j.Rule, &j.Watch, &j.WatchPart, &j.LastHash, &j.IfMissed, &j.CostLimit, &j.NextRun, &j.LastRun, &j.LastProblem, &j.Paused}
}

func (s *Store) Jobs(ctx context.Context, person string) ([]Job, error) {
	rows, err := s.read(ctx).Query("SELECT "+jobColumns+" FROM jobs WHERE person_id=? AND removed_at IS NULL ORDER BY id", person)
	return collect(rows, err, (*Job).fields)
}

func (s *Store) Job(ctx context.Context, person, id string) (Job, error) {
	var j Job
	return j, missing(s.read(ctx).QueryRow("SELECT "+jobColumns+" FROM jobs WHERE id=? AND person_id=? AND removed_at IS NULL", id, person).Scan(j.fields()...))
}

// DueJobs lists jobs whose time has come, and the time of the next one after.
func (s *Store) DueJobs(ctx context.Context, at int64) (due []Job, next int64, err error) {
	rows, err := s.read(ctx).Query("SELECT "+jobColumns+" FROM jobs WHERE removed_at IS NULL AND paused=0 AND next_run_at<=? ORDER BY next_run_at", at)
	if due, err = collect(rows, err, (*Job).fields); err != nil {
		return
	}
	err = s.read(ctx).QueryRow("SELECT COALESCE(MIN(next_run_at),0) FROM jobs WHERE removed_at IS NULL AND paused=0 AND next_run_at>?", at).Scan(&next)
	return
}

// SaveJob adds a job when ID is empty, and changes it otherwise.
func (s *Store) SaveJob(ctx context.Context, j *Job) error {
	return s.write(ctx, func(t *tx) error {
		event := "job.changed"
		if j.ID == "" {
			event = "job.added"
			chat, err := createChat(t, j.Person, j.Agent, "job", "")
			if err != nil {
				return err
			}
			if _, err := t.Exec("UPDATE chats SET title=? WHERE id=?", j.Name, chat.ID); err != nil {
				return err
			}
			j.ID, j.Chat = NewID(), chat.ID
			if _, err := t.Exec("INSERT INTO jobs (id, person_id, agent_id, chat_id, name, ask, rule, watch, watch_part, if_missed, cost_limit, next_run_at, paused, created_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
				j.ID, j.Person, j.Agent, j.Chat, j.Name, j.Ask, j.Rule, j.Watch, j.WatchPart, j.IfMissed, j.CostLimit, j.NextRun, j.Paused, now()); err != nil {
				return err
			}
		} else {
			if _, err := t.Exec("UPDATE jobs SET agent_id=?, name=?, ask=?, rule=?, watch=?, watch_part=?, if_missed=?, cost_limit=?, next_run_at=?, paused=? WHERE id=? AND person_id=?",
				j.Agent, j.Name, j.Ask, j.Rule, j.Watch, j.WatchPart, j.IfMissed, j.CostLimit, j.NextRun, j.Paused, j.ID, j.Person); err != nil {
				return err
			}
			if _, err := t.Exec("UPDATE chats SET title=?, agent_id=? WHERE id=?", j.Name, j.Agent, j.Chat); err != nil {
				return err
			}
		}
		return record(t, Event{Person: j.Person, Name: event, Facts: map[string]any{"job": j.ID, "rule": j.Rule, "paused": j.Paused}})
	})
}

// RanJob saves the outcome of one due time. It must be saved before the task
// starts, so that a crash cannot run the same time twice.
func (s *Store) RanJob(ctx context.Context, j Job, event string, facts map[string]any) error {
	return s.write(ctx, func(t *tx) error {
		if _, err := t.Exec("UPDATE jobs SET next_run_at=?, last_run_at=?, last_value_hash=?, last_problem=? WHERE id=?", j.NextRun, j.LastRun, j.LastHash, j.LastProblem, j.ID); err != nil {
			return err
		}
		if event == "" {
			return nil
		}
		if facts == nil {
			facts = map[string]any{}
		}
		facts["job"] = j.ID
		return record(t, Event{Person: j.Person, Name: event, Facts: facts})
	})
}

func (s *Store) RemoveJob(ctx context.Context, person, id string) error {
	return s.write(ctx, func(t *tx) error {
		r, err := t.Exec("UPDATE jobs SET removed_at=? WHERE id=? AND person_id=? AND removed_at IS NULL", now(), id, person)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		if _, err := t.Exec("UPDATE permissions SET revoked_at=? WHERE job_id=? AND revoked_at IS NULL", now(), id); err != nil {
			return err
		}
		return record(t, Event{Person: person, Name: "job.removed", Facts: map[string]any{"job": id}})
	})
}

// PauseJobs pauses every job of a person.
func (s *Store) PauseJobs(ctx context.Context, person string) error {
	return s.write(ctx, func(t *tx) error {
		_, err := t.Exec("UPDATE jobs SET paused=1 WHERE person_id=? AND removed_at IS NULL", person)
		return err
	})
}

// ---- Connections ----

// Connection is an outside service.
type Connection struct {
	ID        string            `json:"id"`
	Person    string            `json:"-"`
	Name      string            `json:"name"`
	Kind      string            `json:"kind"`
	Address   string            `json:"address"`
	Program   []string          `json:"program"`
	Variables map[string]string `json:"variables"`
	SignIn    string            `json:"sign_in"`
	Key       string            `json:"-"`
	Source    string            `json:"source"`
	Enabled   bool              `json:"enabled"`
	Problem   string            `json:"problem"`
}

type jsonInto struct{ to any }

func (j jsonInto) Scan(v any) error {
	switch x := v.(type) {
	case string:
		return json.Unmarshal([]byte(x), j.to)
	case []byte:
		return json.Unmarshal(x, j.to)
	}
	return errors.New("not text")
}

const connectionColumns = "id, person_id, name, kind, address, program, variables, sign_in, key, source, enabled, problem"

func (c *Connection) fields() []any {
	return []any{&c.ID, &c.Person, &c.Name, &c.Kind, &c.Address, list{&c.Program}, jsonInto{&c.Variables}, &c.SignIn, &c.Key, &c.Source, &c.Enabled, &c.Problem}
}

func (s *Store) Connections(ctx context.Context, person string) ([]Connection, error) {
	rows, err := s.read(ctx).Query("SELECT "+connectionColumns+" FROM connections WHERE person_id=? ORDER BY name", person)
	return collect(rows, err, (*Connection).fields)
}

func (s *Store) Connection(ctx context.Context, person, id string) (Connection, error) {
	var c Connection
	return c, missing(s.read(ctx).QueryRow("SELECT "+connectionColumns+" FROM connections WHERE id=? AND person_id=?", id, person).Scan(c.fields()...))
}

func (s *Store) SaveConnection(ctx context.Context, c *Connection) error {
	return s.write(ctx, func(t *tx) error {
		if c.Variables == nil {
			c.Variables = map[string]string{}
		}
		if c.ID == "" {
			c.ID = NewID()
			if _, err := t.Exec("INSERT INTO connections ("+connectionColumns+", created_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)", c.ID, c.Person, c.Name, c.Kind, c.Address, jsonText(c.Program), jsonText(c.Variables), c.SignIn, c.Key, c.Source, c.Enabled, c.Problem, now()); err != nil {
				return err
			}
		} else if _, err := t.Exec("UPDATE connections SET address=?, program=?, variables=?, sign_in=?, key=?, enabled=?, problem=? WHERE id=? AND person_id=?", c.Address, jsonText(c.Program), jsonText(c.Variables), c.SignIn, c.Key, c.Enabled, c.Problem, c.ID, c.Person); err != nil {
			return err
		}
		return record(t, Event{Person: c.Person, Name: "connection.changed", Facts: map[string]any{"connection": c.ID, "enabled": c.Enabled}})
	})
}

func (s *Store) RemoveConnection(ctx context.Context, person, id string) error {
	return s.remove(ctx, person, id, "DELETE FROM connections WHERE id=? AND person_id=?", "connection.removed")
}

// Ability is one thing a connected service can do.
type Ability struct {
	Connection string          `json:"connection_id"`
	Name       string          `json:"name"`
	About      string          `json:"about"`
	Schema     json.RawMessage `json:"schema"`
	Hash       string          `json:"-"`
	Kind       string          `json:"kind"`
	CheckWith  string          `json:"check_with"`
	Enabled    bool            `json:"enabled"`
	Changed    bool            `json:"changed"`
}

func (s *Store) Abilities(ctx context.Context, connection string) ([]Ability, error) {
	rows, err := s.read(ctx).Query("SELECT connection_id, name, about, input_schema, definition_hash, action_kind, check_with, enabled, changed FROM abilities WHERE connection_id=? ORDER BY name", connection)
	return collect(rows, err, func(a *Ability) []any {
		return []any{&a.Connection, &a.Name, &a.About, jsonInto{&a.Schema}, &a.Hash, &a.Kind, &a.CheckWith, &a.Enabled, &a.Changed}
	})
}

// SeenAbilities compares what a service offers now with what was reviewed. A
// changed ability is switched off until it is reviewed again. It returns the
// names that changed.
func (s *Store) SeenAbilities(ctx context.Context, c Connection, offered []Ability) ([]string, error) {
	had, err := s.Abilities(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	old := map[string]Ability{}
	for _, a := range had {
		old[a.Name] = a
	}
	var changed []string
	return changed, s.write(ctx, func(t *tx) error {
		for _, a := range offered {
			o, known := old[a.Name]
			delete(old, a.Name)
			switch {
			case !known:
				if _, err := t.Exec("INSERT INTO abilities (connection_id, name, about, input_schema, definition_hash, action_kind, enabled) VALUES (?,?,?,?,?,'careful',0)", c.ID, a.Name, a.About, string(a.Schema), a.Hash); err != nil {
					return err
				}
			case o.Hash != a.Hash:
				if _, err := t.Exec("UPDATE abilities SET about=?, input_schema=?, definition_hash=?, action_kind='careful', enabled=0, changed=1 WHERE connection_id=? AND name=?", a.About, string(a.Schema), a.Hash, c.ID, a.Name); err != nil {
					return err
				}
				if o.Enabled {
					changed = append(changed, a.Name)
				}
				if err := record(t, Event{Person: c.Person, Name: "ability.changed", Facts: map[string]any{"connection": c.ID, "definition": a.Hash}}); err != nil {
					return err
				}
			}
		}
		for name := range old { // no longer offered
			if _, err := t.Exec("DELETE FROM abilities WHERE connection_id=? AND name=?", c.ID, name); err != nil {
				return err
			}
		}
		return nil
	})
}

// ReviewAbility saves the owner's choice about one ability.
func (s *Store) ReviewAbility(ctx context.Context, person string, a Ability) error {
	return s.write(ctx, func(t *tx) error {
		r, err := t.Exec("UPDATE abilities SET action_kind=?, check_with=?, enabled=?, changed=0, reviewed_at=? WHERE connection_id=? AND name=? AND definition_hash=? AND connection_id IN (SELECT id FROM connections WHERE person_id=?)",
			a.Kind, a.CheckWith, a.Enabled, now(), a.Connection, a.Name, a.Hash, person)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return record(t, Event{Person: person, Name: "connection.changed", Facts: map[string]any{"connection": a.Connection, "kind": a.Kind, "enabled": a.Enabled, "definition": a.Hash}})
	})
}

// ---- Plugins and recipes ----

// Plugin is an installed package.
type Plugin struct {
	ID       string `json:"id"`
	Person   string `json:"-"`
	Name     string `json:"name"`
	Version  string `json:"version"`
	Manifest string `json:"-"`
	Hash     string `json:"hash"`
	Enabled  bool   `json:"enabled"`
}

func (s *Store) Plugins(ctx context.Context) ([]Plugin, error) {
	rows, err := s.read(ctx).Query("SELECT id, person_id, name, version, manifest, hash, enabled FROM plugins ORDER BY name")
	return collect(rows, err, func(p *Plugin) []any {
		return []any{&p.ID, &p.Person, &p.Name, &p.Version, &p.Manifest, &p.Hash, &p.Enabled}
	})
}

// SavePlugin installs or replaces a plugin. A replaced one is off until reviewed.
func (s *Store) SavePlugin(ctx context.Context, p *Plugin) error {
	p.ID = NewID()
	return s.write(ctx, func(t *tx) error {
		if _, err := t.Exec(`INSERT INTO plugins (id, person_id, name, version, manifest, hash, enabled, installed_at) VALUES (?,?,?,?,?,?,0,?)
			ON CONFLICT (name) DO UPDATE SET version=excluded.version, manifest=excluded.manifest, enabled=CASE WHEN plugins.hash=excluded.hash THEN plugins.enabled ELSE 0 END, hash=excluded.hash`,
			p.ID, p.Person, p.Name, p.Version, p.Manifest, p.Hash, now()); err != nil {
			return err
		}
		if err := t.QueryRow("SELECT id, enabled FROM plugins WHERE name=?", p.Name).Scan(&p.ID, &p.Enabled); err != nil {
			return err
		}
		return record(t, Event{Person: p.Person, Name: "plugin.installed", Facts: map[string]any{"plugin": p.ID, "hash": p.Hash}})
	})
}

func (s *Store) EnablePlugin(ctx context.Context, person, id, hash string, on bool) error {
	return s.write(ctx, func(t *tx) error {
		r, err := t.Exec("UPDATE plugins SET enabled=? WHERE id=? AND hash=?", on, id, hash)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return record(t, Event{Person: person, Name: "plugin.changed", Facts: map[string]any{"plugin": id, "hash": hash, "enabled": on}})
	})
}

// ClearPlugin removes what a plugin added: agents, recipes, skills and connections.
func (s *Store) ClearPlugin(ctx context.Context, person string, p Plugin) error {
	return s.write(ctx, func(t *tx) error {
		source := "plugin:" + p.Name
		for _, q := range []string{"DELETE FROM recipes WHERE source=?", "DELETE FROM skills WHERE source=?", "DELETE FROM connections WHERE source=?"} {
			if _, err := t.Exec(q, source); err != nil {
				return err
			}
		}
		if _, err := t.Exec("UPDATE jobs SET paused=1 WHERE agent_id IN (SELECT id FROM agents WHERE source=?)", source); err != nil {
			return err
		}
		if _, err := t.Exec("UPDATE agents SET archived_at=? WHERE source=? AND archived_at IS NULL", now(), source); err != nil {
			return err
		}
		return record(t, Event{Person: person, Name: "plugin.changed", Facts: map[string]any{"plugin": p.ID, "enabled": false}})
	})
}

// RemovePlugin deletes the record of a plugin.
func (s *Store) RemovePlugin(ctx context.Context, person string, p Plugin) error {
	return s.write(ctx, func(t *tx) error {
		if _, err := t.Exec("DELETE FROM plugins WHERE id=?", p.ID); err != nil {
			return err
		}
		return record(t, Event{Person: person, Name: "plugin.removed", Facts: map[string]any{"plugin": p.ID}})
	})
}

// Recipe is a ready-made request.
type Recipe struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Ask    string `json:"ask"`
	Source string `json:"source,omitempty"`
}

// Recipes lists a person's own recipes and those of plugins.
func (s *Store) Recipes(ctx context.Context, person string) ([]Recipe, error) {
	rows, err := s.read(ctx).Query("SELECT id, name, ask, source FROM recipes WHERE person_id=? OR source LIKE 'plugin:%' ORDER BY name", person)
	return collect(rows, err, func(r *Recipe) []any { return []any{&r.ID, &r.Name, &r.Ask, &r.Source} })
}

func (s *Store) SaveRecipe(ctx context.Context, person string, r *Recipe) error {
	return s.write(ctx, func(t *tx) error {
		if r.ID != "" {
			if _, err := t.Exec("DELETE FROM recipes WHERE id=? AND person_id=?", r.ID, person); err != nil {
				return err
			}
		}
		r.ID = NewID()
		_, err := t.Exec("INSERT INTO recipes (id, person_id, name, ask, source, created_at) VALUES (?,?,?,?,?,?)", r.ID, person, r.Name, r.Ask, r.Source, now())
		return err
	})
}

func (s *Store) RemoveRecipe(ctx context.Context, person, id string) error {
	return s.remove(ctx, person, id, "DELETE FROM recipes WHERE id=? AND person_id=?", "recipe.removed")
}

// ---- Outgoing messages ----

// Outgoing is a message waiting to leave for a chat app.
type Outgoing struct {
	ID, Person, Channel, Address string
	Text                         string
	Approval, Message, Task      string
	Urgent                       bool // may be sent during quiet hours
	Attempts                     int
	Again                        bool // an earlier attempt may have arrived
}

// Queue saves a message to send.
func (s *Store) Queue(ctx context.Context, o Outgoing, keepDays int) error {
	return s.write(ctx, func(t *tx) error {
		id, _, err := putContent(t, o.Person, "text/plain", "helper", []byte(o.Text), keepDays)
		if err != nil {
			return err
		}
		_, err = t.Exec("INSERT INTO outbox (id, person_id, channel, address, content_id, approval_id, task_id, urgent, created_at) VALUES (?,?,?,?,?,?,?,?,?)", NewID(), o.Person, o.Channel, o.Address, id, null(o.Approval), null(o.Task), o.Urgent, now())
		return err
	})
}

// TakeOutgoing marks the messages that are due as being sent, and returns them.
func (s *Store) TakeOutgoing(ctx context.Context, channel string, limit int) ([]Outgoing, error) {
	var out []Outgoing
	err := s.write(ctx, func(t *tx) error {
		type row struct {
			o    Outgoing
			body []byte
		}
		rows, err := t.Query(`SELECT o.id, o.person_id, o.channel, o.address, c.body, COALESCE(o.approval_id,''), COALESCE(o.message_id,''), COALESCE(o.task_id,''), o.urgent, o.attempts, o.sending_at IS NOT NULL
			FROM outbox o JOIN content c ON c.id=o.content_id WHERE o.channel=? AND o.sent_at IS NULL AND o.not_before<=? ORDER BY o.id LIMIT ?`, channel, now(), limit)
		list, err := collect(rows, err, func(r *row) []any {
			o := &r.o
			return []any{&o.ID, &o.Person, &o.Channel, &o.Address, &r.body, &o.Approval, &o.Message, &o.Task, &o.Urgent, &o.Attempts, &o.Again}
		})
		if err != nil {
			return err
		}
		for _, r := range list {
			r.o.Text = string(r.body)
			out = append(out, r.o)
			if _, err := t.Exec("UPDATE outbox SET sending_at=?, attempts=attempts+1, not_before=? WHERE id=?", now(), now()+60_000, r.o.ID); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

// Sent records a delivery.
func (s *Store) Sent(ctx context.Context, id, external string) error {
	return s.write(ctx, func(t *tx) error {
		_, err := t.Exec("UPDATE outbox SET sent_at=?, external_id=? WHERE id=?", now(), external, id)
		return err
	})
}

// SendLater puts a message back. Clean means it certainly did not arrive.
func (s *Store) SendLater(ctx context.Context, id string, at int64, clean bool) error {
	return s.write(ctx, func(t *tx) error {
		_, err := t.Exec("UPDATE outbox SET not_before=?, sending_at=CASE WHEN ?=1 THEN NULL ELSE sending_at END WHERE id=?", at, clean, id)
		return err
	})
}

// GiveUpSending removes a message that can never be delivered.
func (s *Store) GiveUpSending(ctx context.Context, id string) error {
	return s.write(ctx, func(t *tx) error { _, err := t.Exec("DELETE FROM outbox WHERE id=?", id); return err })
}

// ApprovalMessages returns where a question was shown in a chat app.
func (s *Store) ApprovalMessages(ctx context.Context, approval string) ([][2]string, error) {
	rows, err := s.read(ctx).Query("SELECT address, external_id FROM outbox WHERE approval_id=? AND external_id IS NOT NULL", approval)
	return collect(rows, err, func(x *[2]string) []any { return []any{&x[0], &x[1]} })
}

// ---- History ----

// Line is one line of the history, for reading and export.
type Line struct {
	Number      int64           `json:"number"`
	At          int64           `json:"at"`
	Person      string          `json:"person_id"`
	Task        string          `json:"task_id,omitempty"`
	Step        string          `json:"step_id,omitempty"`
	Event       string          `json:"event"`
	Facts       json.RawMessage `json:"facts"`
	Fingerprint string          `json:"content_fingerprint,omitempty"`
	Previous    string          `json:"previous_hash"`
	Hash        string          `json:"hash"`
}

func (l *Line) fields() []any {
	return []any{&l.Number, &l.At, &l.Person, &l.Task, &l.Step, &l.Event, jsonInto{&l.Facts}, &l.Fingerprint, &l.Previous, &l.Hash}
}

const lineColumns = "number, at, person_id, COALESCE(task_id,''), COALESCE(step_id,''), event, facts, COALESCE(content_fingerprint,''), previous_hash, hash"

// TaskHistory returns the history lines of one task.
func (s *Store) TaskHistory(ctx context.Context, person, task string) ([]Line, error) {
	rows, err := s.read(ctx).Query("SELECT "+lineColumns+" FROM history WHERE task_id=? AND person_id=? ORDER BY number", task, person)
	return collect(rows, err, (*Line).fields)
}

// EachLine passes the whole history to fn in order.
func (s *Store) EachLine(ctx context.Context, fn func(Line) error) error {
	for after := int64(0); ; {
		rows, err := s.read(ctx).Query("SELECT "+lineColumns+" FROM history WHERE number>? ORDER BY number LIMIT 1000", after)
		list, err := collect(rows, err, (*Line).fields)
		if err != nil || len(list) == 0 {
			return err
		}
		for _, l := range list {
			if err := fn(l); err != nil {
				return err
			}
			after = l.Number
		}
	}
}
