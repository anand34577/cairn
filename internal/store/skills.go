package store

import (
	"context"
	"encoding/json"
	"errors"
)

// SkillFile is a text that belongs to a skill.
type SkillFile struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// Skill is a written way of doing one kind of work.
type Skill struct {
	ID         string          `json:"id"`
	Person     string          `json:"-"`
	Name       string          `json:"name"`
	About      string          `json:"about"`
	Body       string          `json:"body,omitempty"`
	Files      []SkillFile     `json:"files,omitempty"`
	Needs      []string        `json:"needs"`
	Use        string          `json:"use"` // auto, or asked: only when the person names it
	Everyone   bool            `json:"everyone"`
	Shared     bool            `json:"shared"`
	State      string          `json:"state"` // on, off or suggested
	Origin     string          `json:"origin"`
	Source     string          `json:"source,omitempty"`
	SourceTask string          `json:"source_task_id,omitempty"`
	CreatedAt  int64           `json:"created_at"`
	UpdatedAt  int64           `json:"updated_at"`
	Choices    map[string]bool `json:"choices"` // by agent, empty for all agents of this person
}

const skillColumns = "id, person_id, name, about, body, files, needs, use_when, everyone, shared, state, origin, source, COALESCE(source_task_id,''), created_at, updated_at"

// fromJSON reads a JSON text column into any value.
type fromJSON struct{ to any }

func (j fromJSON) Scan(v any) error {
	switch x := v.(type) {
	case string:
		return json.Unmarshal([]byte(x), j.to)
	case []byte:
		return json.Unmarshal(x, j.to)
	}
	return nil
}

func (k *Skill) fields() []any {
	return []any{&k.ID, &k.Person, &k.Name, &k.About, &k.Body, fromJSON{&k.Files}, list{&k.Needs}, &k.Use, &k.Everyone, &k.Shared, &k.State, &k.Origin, &k.Source, &k.SourceTask, &k.CreatedAt, &k.UpdatedAt}
}

// Allows reports whether an agent of this person has the skill.
func (k Skill) Allows(agent string) bool {
	if on, chosen := k.Choices[""]; chosen && !on {
		return false
	}
	if on, chosen := k.Choices[agent]; chosen && agent != "" {
		return on
	}
	return k.Everyone
}

// Skills lists a person's own skills and the shared ones that are on.
func (s *Store) Skills(ctx context.Context, person string) ([]Skill, error) {
	t := s.read(ctx)
	rows, err := t.Query("SELECT "+skillColumns+" FROM skills WHERE person_id=? OR (shared=1 AND state='on') ORDER BY CASE state WHEN 'suggested' THEN 0 ELSE 1 END, name, id", person)
	out, err := collect(rows, err, (*Skill).fields)
	if err != nil {
		return nil, err
	}
	type choice struct {
		skill, agent string
		on           bool
	}
	rows, err = t.Query("SELECT skill_id, agent_id, allowed FROM skill_choices WHERE person_id=?", person)
	choices, err := collect(rows, err, func(c *choice) []any { return []any{&c.skill, &c.agent, &c.on} })
	for i := range out {
		out[i].Choices = map[string]bool{}
		for _, c := range choices {
			if c.skill == out[i].ID {
				out[i].Choices[c.agent] = c.on
			}
		}
	}
	return out, err
}

// Skill returns one skill a person may see.
func (s *Store) Skill(ctx context.Context, person, id string) (Skill, error) {
	list, err := s.Skills(ctx, person)
	if err != nil {
		return Skill{}, err
	}
	for _, k := range list {
		if k.ID == id {
			return k, nil
		}
	}
	return Skill{}, ErrNotFound
}

// SkillsFor lists the skills that are on for one agent of a person. A person's
// own skill hides a shared one with the same name.
func (s *Store) SkillsFor(ctx context.Context, person, agent string) ([]Skill, error) {
	all, err := s.Skills(ctx, person)
	if err != nil {
		return nil, err
	}
	out, at := []Skill{}, map[string]int{}
	for _, k := range all {
		if k.State != "on" || !k.Allows(agent) {
			continue
		}
		if i, had := at[k.Name]; had {
			if k.Person == person && out[i].Person != person {
				out[i] = k
			}
			continue
		}
		at[k.Name] = len(out)
		out = append(out, k)
	}
	return out, nil
}

// ErrTaken means another thing already has this name.
var ErrTaken = errors.New("the name is taken")

// SaveSkill adds a skill when ID is empty, and changes it otherwise.
// Suggestions are limited to a number a day.
func (s *Store) SaveSkill(ctx context.Context, by string, k *Skill, mostToday int, dayStart int64) error {
	return s.write(ctx, func(t *tx) error {
		var n int
		if err := t.QueryRow("SELECT COUNT(*) FROM skills WHERE person_id=? AND name=? AND id<>? AND source NOT LIKE 'plugin:%'", k.Person, k.Name, k.ID).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return ErrTaken
		}
		if k.State == "suggested" && mostToday > 0 {
			if err := t.QueryRow("SELECT COUNT(*) FROM skills WHERE person_id=? AND origin<>'owner' AND state='suggested' AND created_at>=?", k.Person, dayStart).Scan(&n); err != nil {
				return err
			}
			if n >= mostToday {
				return ErrTooMany
			}
		}
		k.UpdatedAt = now()
		if k.ID == "" {
			k.ID, k.CreatedAt = NewID(), k.UpdatedAt
			if _, err := t.Exec("INSERT INTO skills (id, person_id, name, about, body, files, needs, use_when, everyone, shared, state, origin, source, source_task_id, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
				k.ID, k.Person, k.Name, k.About, k.Body, jsonText(k.Files), jsonText(k.Needs), k.Use, k.Everyone, k.Shared, k.State, k.Origin, k.Source, null(k.SourceTask), k.CreatedAt, k.UpdatedAt); err != nil {
				return err
			}
		} else if err := updateSkill(t, k); err != nil {
			return err
		}
		return skillVersion(t, k, by)
	})
}

func updateSkill(t *tx, k *Skill) error {
	r, err := t.Exec("UPDATE skills SET name=?, about=?, body=?, files=?, needs=?, use_when=?, everyone=?, shared=?, state=?, updated_at=? WHERE id=?",
		k.Name, k.About, k.Body, jsonText(k.Files), jsonText(k.Needs), k.Use, k.Everyone, k.Shared, k.State, k.UpdatedAt, k.ID)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func skillVersion(t *tx, k *Skill, by string) error {
	var n int64
	if err := t.QueryRow("SELECT COALESCE(MAX(number),0)+1 FROM skill_versions WHERE skill_id=?", k.ID).Scan(&n); err != nil {
		return err
	}
	b, err := json.Marshal(k)
	if err != nil {
		return err
	}
	if _, err := t.Exec("INSERT INTO skill_versions (skill_id, number, body, saved_by, saved_at) VALUES (?,?,?,?,?)", k.ID, n, string(b), by, now()); err != nil {
		return err
	}
	if _, err := t.Exec("DELETE FROM skill_versions WHERE skill_id=? AND number<=?", k.ID, n-20); err != nil {
		return err
	}
	return record(t, Event{Person: by, Name: "skill.saved", Facts: map[string]any{"skill": k.ID, "version": n, "state": k.State, "origin": k.Origin}})
}

// UndoSkill returns a skill to its earlier words. Who may use it stays as it is.
func (s *Store) UndoSkill(ctx context.Context, by string, k Skill) error {
	return s.write(ctx, func(t *tx) error {
		var n int64
		var body string
		if err := t.QueryRow("SELECT COALESCE(MAX(number),0) FROM skill_versions WHERE skill_id=?", k.ID).Scan(&n); err != nil {
			return err
		}
		if err := t.QueryRow("SELECT body FROM skill_versions WHERE skill_id=? AND number=?", k.ID, n-1).Scan(&body); err != nil {
			return missing(err)
		}
		var old Skill
		if err := json.Unmarshal([]byte(body), &old); err != nil {
			return err
		}
		k.Name, k.About, k.Body, k.Files, k.Needs, k.UpdatedAt = old.Name, old.About, old.Body, old.Files, old.Needs, now()
		var taken int
		if err := t.QueryRow("SELECT COUNT(*) FROM skills WHERE person_id=? AND name=? AND id<>? AND source NOT LIKE 'plugin:%'", k.Person, k.Name, k.ID).Scan(&taken); err != nil {
			return err
		}
		if taken > 0 {
			return ErrTaken
		}
		if err := updateSkill(t, &k); err != nil {
			return err
		}
		if _, err := t.Exec("DELETE FROM skill_versions WHERE skill_id=? AND number=?", k.ID, n); err != nil {
			return err
		}
		return record(t, Event{Person: by, Name: "skill.restored", Facts: map[string]any{"skill": k.ID, "version": n - 1}})
	})
}

// RemoveSkill deletes one of a person's own skills.
func (s *Store) RemoveSkill(ctx context.Context, person, id string) error {
	return s.write(ctx, func(t *tx) error {
		r, err := t.Exec("DELETE FROM skills WHERE id=? AND person_id=?", id, person)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return record(t, Event{Person: person, Name: "skill.removed", Facts: map[string]any{"skill": id}})
	})
}

// ChooseSkill saves whether one agent of a person has a skill. An empty agent
// means all of them. Without a choice, the skill's own rule counts again.
func (s *Store) ChooseSkill(ctx context.Context, person, skill, agent string, allowed *bool) error {
	return s.write(ctx, func(t *tx) error {
		if _, err := t.Exec("DELETE FROM skill_choices WHERE person_id=? AND skill_id=? AND agent_id=?", person, skill, agent); err != nil {
			return err
		}
		facts := map[string]any{"skill": skill, "agent": agent}
		if allowed != nil {
			facts["allowed"] = *allowed
			if _, err := t.Exec("INSERT INTO skill_choices (person_id, skill_id, agent_id, allowed) VALUES (?,?,?,?)", person, skill, agent, *allowed); err != nil {
				return err
			}
		}
		return record(t, Event{Person: person, Name: "skill.chosen", Facts: facts})
	})
}
