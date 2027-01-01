package store

import (
	"context"
	"encoding/json"
)

// ChatOptions are what a person chose for one chat only.
type ChatOptions struct {
	Model    string   `json:"model,omitempty"`    // name in the settings, empty for the agent's own
	Thinking string   `json:"thinking,omitempty"` // empty for the agent's own
	Off      []string `json:"off,omitempty"`      // abilities the agent does not get here
	LookOnly bool     `json:"look_only,omitempty"`
}

// ChatChange changes one chat. Empty fields stay as they are.
type ChatChange struct {
	Title   *string      `json:"title"`
	Pinned  *bool        `json:"pinned"`
	Options *ChatOptions `json:"options"`
}

// ChangeChat renames or pins a chat, or changes its options.
func (s *Store) ChangeChat(ctx context.Context, person, id string, c ChatChange) error {
	return s.write(ctx, func(t *tx) error {
		facts := map[string]any{"chat": id}
		set := func(column string, v any) error {
			r, err := t.Exec("UPDATE chats SET "+column+"=? WHERE id=? AND person_id=? AND removed_at IS NULL", v, id, person)
			if err != nil {
				return err
			}
			if n, _ := r.RowsAffected(); n == 0 {
				return ErrNotFound
			}
			return nil
		}
		if c.Title != nil {
			if err := set("title", *c.Title); err != nil {
				return err
			}
		}
		if c.Pinned != nil {
			if err := set("pinned", *c.Pinned); err != nil {
				return err
			}
		}
		if c.Options != nil {
			b, err := json.Marshal(c.Options)
			if err != nil {
				return err
			}
			if err := set("options", string(b)); err != nil {
				return err
			}
			facts["model"], facts["thinking"], facts["off"], facts["look_only"] = c.Options.Model, c.Options.Thinking, len(c.Options.Off), c.Options.LookOnly
		}
		return record(t, Event{Person: person, Name: "chat.changed", Facts: facts})
	})
}

// RemoveChat erases every word of a chat. What its tasks did, cost and reached
// stays in the history. It does nothing, and says why, while a task is open
// ("busy") or a job writes into it ("job").
func (s *Store) RemoveChat(ctx context.Context, person, id string) (why string, err error) {
	err = s.erase(ctx, func(t *tx) error {
		var open int
		if err := t.QueryRow("SELECT COUNT(*) FROM tasks WHERE chat_id=? AND person_id=? AND state<>'finished'", id, person).Scan(&open); err != nil {
			return err
		}
		if open > 0 {
			why = "busy"
			return nil
		}
		if err := t.QueryRow("SELECT COUNT(*) FROM jobs WHERE chat_id=? AND removed_at IS NULL", id).Scan(&open); err != nil {
			return err
		}
		if open > 0 {
			why = "job"
			return nil
		}
		r, err := t.Exec("UPDATE chats SET removed_at=?, title=NULL, options='{}', summary_id=NULL, summary_upto=NULL WHERE id=? AND person_id=? AND removed_at IS NULL", now(), id, person)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		ids := "SELECT id FROM tasks WHERE chat_id=? OR parent_id IN (SELECT id FROM tasks WHERE chat_id=?)"
		if _, err := t.Exec("DELETE FROM search WHERE ref_id IN (SELECT id FROM messages WHERE chat_id=? OR task_id IN ("+ids+"))", id, id, id); err != nil {
			return err
		}
		if _, err := t.Exec("UPDATE tasks SET title='', saved_case=0, replay='' WHERE id IN ("+ids+")", id, id); err != nil {
			return err
		}
		if err := eraseTaskText(t, ids, id, id); err != nil {
			return err
		}
		if _, err := t.Exec("DELETE FROM content WHERE id IN (SELECT content_id FROM messages WHERE chat_id=? AND content_id IS NOT NULL)", id); err != nil {
			return err
		}
		return record(t, Event{Person: person, Name: "content.erased", Facts: map[string]any{"chat": id, "reason": "asked"}})
	})
	return why, err
}

// Spoken returns what the person and the agent said in a chat after one task,
// oldest first.
func (s *Store) Spoken(ctx context.Context, person, chat, after string) ([]Message, error) {
	return s.messages(ctx, person, "WHERE m.chat_id=? AND m.person_id=? AND m.task_id>? AND m.sender IN ('owner','helper') AND c.id IS NOT NULL ORDER BY m.task_id, m.id", chat, person, after)
}

// DropSummary lets the whole chat be sent again.
func (s *Store) DropSummary(ctx context.Context, person, chat string) error {
	return s.write(ctx, func(t *tx) error {
		r, err := t.Exec("UPDATE chats SET summary_id=NULL, summary_upto=NULL WHERE id=? AND person_id=?", chat, person)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return record(t, Event{Person: person, Name: "chat.changed", Facts: map[string]any{"chat": chat, "summary": false}})
	})
}

// LastUndo is the newest step of a chat that can still be undone.
func (s *Store) LastUndo(ctx context.Context, person, chat string) (id, name string, err error) {
	err = missing(s.read(ctx).QueryRow(`SELECT p.id, p.name FROM steps p JOIN tasks t ON t.id=p.task_id
		WHERE t.chat_id=? AND t.person_id=? AND p.undo_ref IS NOT NULL AND p.undone_at IS NULL AND p.state='done' ORDER BY t.id DESC, p.position DESC LIMIT 1`, chat, person).Scan(&id, &name))
	return
}
