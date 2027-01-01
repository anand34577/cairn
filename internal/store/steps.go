package store

import (
	"context"
	"database/sql"
	"errors"
)

// Step is one saved step of a task.
type Step struct {
	ID           string `json:"id"`
	TaskID       string `json:"task_id"`
	Position     int    `json:"position"`
	Kind         string `json:"kind"` // model, action, question
	Name         string `json:"name"`
	CallID       string `json:"-"`
	ActionKind   string `json:"action_kind,omitempty"`
	State        string `json:"state"`
	Proof        string `json:"proof,omitempty"`
	Reason       string `json:"reason,omitempty"`
	Rule         string `json:"rule,omitempty"`
	Destination  string `json:"destination,omitempty"`
	RepeatKey    string `json:"-"`
	InputID      string `json:"-"`
	OutputID     string `json:"-"`
	HasInput     bool   `json:"has_input"`
	HasOutput    bool   `json:"has_output"`
	UndoRef      string `json:"-"`
	CanUndo      bool   `json:"can_undo"`
	UndoneAt     int64  `json:"undone_at,omitempty"`
	TokensIn     int64  `json:"tokens_in"`
	TokensReused int64  `json:"tokens_reused"`
	TokensOut    int64  `json:"tokens_out"`
	Cost         int64  `json:"cost"`
	StartedAt    int64  `json:"started_at,omitempty"`
	FinishedAt   int64  `json:"finished_at,omitempty"`
}

const stepColumns = `s.id, s.task_id, s.position, s.kind, s.name, s.call_id, COALESCE(s.action_kind,''), s.state, COALESCE(s.proof,''), COALESCE(s.reason,''), s.rule, COALESCE(s.destination,''), s.repeat_key,
	COALESCE(s.input_id,''), COALESCE(s.output_id,''), COALESCE(s.undo_ref,''), COALESCE(s.undone_at,0),
	COALESCE(s.tokens_in,0), COALESCE(s.tokens_reused,0), COALESCE(s.tokens_out,0), s.cost, COALESCE(s.started_at,0), COALESCE(s.finished_at,0)`

func (p *Step) fields() []any {
	return []any{&p.ID, &p.TaskID, &p.Position, &p.Kind, &p.Name, &p.CallID, &p.ActionKind, &p.State, &p.Proof, &p.Reason, &p.Rule, &p.Destination, &p.RepeatKey, &p.InputID, &p.OutputID, &p.UndoRef, &p.UndoneAt,
		&p.TokensIn, &p.TokensReused, &p.TokensOut, &p.Cost, &p.StartedAt, &p.FinishedAt}
}

func (p *Step) complete() {
	p.HasInput, p.HasOutput, p.CanUndo = p.InputID != "", p.OutputID != "", p.UndoRef != "" && p.UndoneAt == 0
}

// Steps returns the saved steps of a task in order.
func (s *Store) Steps(ctx context.Context, task string) ([]Step, error) {
	rows, err := s.read(ctx).Query("SELECT "+stepColumns+" FROM steps s WHERE s.task_id=? ORDER BY s.position", task)
	out, err := collect(rows, err, (*Step).fields)
	for i := range out {
		out[i].complete()
	}
	return out, err
}

// Step returns one step of a person's own task.
func (s *Store) Step(ctx context.Context, person, id string) (Step, error) {
	var p Step
	err := missing(s.read(ctx).QueryRow("SELECT "+stepColumns+" FROM steps s JOIN tasks t ON t.id=s.task_id WHERE s.id=? AND t.person_id=?", id, person).Scan(p.fields()...))
	p.complete()
	return p, err
}

// NewStep is an action or question the model proposed.
type NewStep struct {
	Kind, Name, CallID string
	Input              []byte
}

func addSteps(t *tx, person, task string, after int, list []NewStep, keepDays int) error {
	for i, n := range list {
		input, fp, err := putContent(t, person, "application/json", "helper", n.Input, keepDays)
		if err != nil {
			return err
		}
		id := NewID()
		if _, err := t.Exec("INSERT INTO steps (id, task_id, position, kind, name, call_id, state, repeat_key, input_id) VALUES (?,?,?,?,?,?,'proposed',?,?)",
			id, task, after+1+i, n.Kind, n.Name, n.CallID, NewID(), input); err != nil {
			return err
		}
		if err := record(t, Event{Person: person, Task: task, Step: id, Name: "action.proposed", Fingerprint: fp, Facts: map[string]any{"ability": n.Name}}); err != nil {
			return err
		}
	}
	return nil
}

// StepChange moves an action to its next state.
type StepChange struct {
	Step                          string
	State                         string
	ActionKind, Rule, Destination string // set when not empty
	Proof, Reason                 string
	Output                        []byte
	OutputType, Origin, Undo      string
	Marks, ReadPrivate            bool // what the task has now read
	KeepDays                      int
}

// ChangeStep saves a new state and its history line together. It reports false
// when the task was finished meanwhile; a result is saved even then.
func (s *Store) ChangeStep(ctx context.Context, c StepChange) (bool, error) {
	open := true
	err := s.write(ctx, func(t *tx) error {
		var task, person, state string
		if err := t.QueryRow("SELECT t.id, t.person_id, t.state FROM steps s JOIN tasks t ON t.id=s.task_id WHERE s.id=?", c.Step).Scan(&task, &person, &state); err != nil {
			return missing(err)
		}
		open = state != "finished"
		if !open && c.State == "starting" {
			return nil
		}
		at := now()
		var output any
		fp := ""
		if c.Output != nil {
			id, f, err := putContent(t, person, c.OutputType, c.Origin, c.Output, c.KeepDays)
			if err != nil {
				return err
			}
			output, fp = id, f
		}
		started, finished := any(nil), any(nil)
		event := "action.finished"
		switch c.State {
		case "starting":
			started, event = at, "action.starting"
		case "refused":
			finished, event = at, "action.refused"
		case "waiting": // for a teammate
			started, event = at, "action.waiting"
		default:
			finished = at
		}
		if _, err := t.Exec(`UPDATE steps SET state=?, action_kind=COALESCE(?,action_kind), rule=COALESCE(?,rule), destination=COALESCE(?,destination), proof=?, reason=?,
			output_id=COALESCE(?,output_id), undo_ref=COALESCE(?,undo_ref), started_at=COALESCE(started_at,?), finished_at=? WHERE id=?`,
			c.State, null(c.ActionKind), null(c.Rule), null(c.Destination), null(c.Proof), null(c.Reason), output, null(c.Undo), started, finished, c.Step); err != nil {
			return err
		}
		if _, err := t.Exec("UPDATE tasks SET marked=CASE WHEN ?=1 THEN 1 ELSE marked END, read_private=CASE WHEN ?=1 THEN 1 ELSE read_private END, updated_at=? WHERE id=?", c.Marks, c.ReadPrivate, at, task); err != nil {
			return err
		}
		facts := map[string]any{"state": c.State}
		for k, v := range map[string]string{"kind": c.ActionKind, "rule": c.Rule, "reason": c.Reason, "proof": c.Proof, "destination": c.Destination} {
			if v != "" {
				facts[k] = v
			}
		}
		return record(t, Event{Person: person, Task: task, Step: c.Step, Name: event, Facts: facts, Fingerprint: fp})
	})
	return open, err
}

// MarkUndone records that an action was reversed.
func (s *Store) MarkUndone(ctx context.Context, person string, p Step) error {
	return s.write(ctx, func(t *tx) error {
		r, err := t.Exec("UPDATE steps SET undone_at=? WHERE id=? AND undone_at IS NULL", now(), p.ID)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return record(t, Event{Person: person, Task: p.TaskID, Step: p.ID, Name: "action.undone"})
	})
}

// OldUndo lists undo copies older than a time, and forgets them.
func (s *Store) OldUndo(ctx context.Context, before int64) ([]string, error) {
	var out []string
	err := s.write(ctx, func(t *tx) error {
		rows, err := t.Query("UPDATE steps SET undo_ref=NULL WHERE undo_ref IS NOT NULL AND finished_at<? RETURNING id", before)
		out, err = collect(rows, err, func(x *string) []any { return []any{x} })
		return err
	})
	return out, err
}

// ---- Approvals ----

// Approval is a question about one exact action.
type Approval struct {
	ID          string `json:"id"`
	StepID      string `json:"step_id"`
	TaskID      string `json:"task_id"`
	ChatID      string `json:"chat_id"`
	Person      string `json:"-"`
	Fingerprint string `json:"-"`
	Card        []byte `json:"-"`
	Answer      string `json:"answer,omitempty"`
	Change      string `json:"-"`
	AnsweredOn  string `json:"answered_on,omitempty"`
	AskedAt     int64  `json:"asked_at"`
	ExpiresAt   int64  `json:"expires_at"`
	AnsweredAt  int64  `json:"answered_at,omitempty"`
}

const approvalQuery = `SELECT a.id, a.step_id, s.task_id, COALESCE(t.chat_id,''), a.person_id, a.action_fingerprint, c.body, COALESCE(a.answer,''), COALESCE(a.answered_on,''), a.asked_at, a.expires_at, COALESCE(a.answered_at,0), h.body
	FROM approvals a JOIN steps s ON s.id=a.step_id JOIN tasks t ON t.id=s.task_id LEFT JOIN content c ON c.id=a.card_id LEFT JOIN content h ON h.id=a.change_id `

func (s *Store) approvals(ctx context.Context, where string, args ...any) ([]Approval, error) {
	type row struct {
		a      Approval
		change []byte
	}
	rows, err := s.read(ctx).Query(approvalQuery+where, args...)
	list, err := collect(rows, err, func(r *row) []any {
		a := &r.a
		return []any{&a.ID, &a.StepID, &a.TaskID, &a.ChatID, &a.Person, &a.Fingerprint, &a.Card, &a.Answer, &a.AnsweredOn, &a.AskedAt, &a.ExpiresAt, &a.AnsweredAt, &r.change}
	})
	out := make([]Approval, len(list))
	for i, r := range list {
		out[i] = r.a
		out[i].Change = string(r.change)
	}
	return out, err
}

// OpenApprovals lists a person's unanswered questions.
func (s *Store) OpenApprovals(ctx context.Context, person string) ([]Approval, error) {
	return s.approvals(ctx, "WHERE a.person_id=? AND a.answer IS NULL ORDER BY a.id", person)
}

// StepApprovals lists every question asked about a step, newest first.
func (s *Store) StepApprovals(ctx context.Context, step string) ([]Approval, error) {
	return s.approvals(ctx, "WHERE a.step_id=? ORDER BY a.id DESC", step)
}

// Approval returns one of a person's questions.
func (s *Store) Approval(ctx context.Context, person, id string) (Approval, error) {
	list, err := s.approvals(ctx, "WHERE a.id=? AND a.person_id=?", id, person)
	if err == nil && len(list) == 0 {
		err = ErrNotFound
	}
	if err != nil {
		return Approval{}, err
	}
	return list[0], nil
}

// AskApproval saves the question and makes the step and its task wait.
func (s *Store) AskApproval(ctx context.Context, c StepChange, fingerprint string, card []byte, expires int64) (Approval, error) {
	a := Approval{ID: NewID(), StepID: c.Step, Fingerprint: fingerprint, Card: card, AskedAt: now(), ExpiresAt: expires}
	err := s.write(ctx, func(t *tx) error {
		if err := t.QueryRow("SELECT t.id, t.person_id, COALESCE(t.chat_id,'') FROM steps s JOIN tasks t ON t.id=s.task_id WHERE s.id=? AND t.state<>'finished'", c.Step).Scan(&a.TaskID, &a.Person, &a.ChatID); err != nil {
			return missing(err)
		}
		id, fp, err := putContent(t, a.Person, "application/json", "cairn", card, c.KeepDays)
		if err != nil {
			return err
		}
		if _, err := t.Exec("INSERT INTO approvals (id, step_id, person_id, action_fingerprint, card_id, asked_at, expires_at) VALUES (?,?,?,?,?,?,?)", a.ID, a.StepID, a.Person, fingerprint, id, a.AskedAt, expires); err != nil {
			return err
		}
		if _, err := t.Exec("UPDATE steps SET state='waiting', action_kind=COALESCE(?,action_kind), rule=?, destination=COALESCE(?,destination) WHERE id=?", null(c.ActionKind), c.Rule, null(c.Destination), c.Step); err != nil {
			return err
		}
		channel, address, urgent, err := phoneOf(t, a.Person, a.ChatID)
		if err != nil {
			return err
		}
		if channel == "telegram" {
			if _, err := t.Exec("INSERT INTO outbox (id, person_id, channel, address, content_id, approval_id, task_id, urgent, created_at) VALUES (?,?,?,?,?,?,?,?,?)",
				NewID(), a.Person, channel, address, id, a.ID, a.TaskID, urgent, now()); err != nil {
				return err
			}
		}
		return record(t, Event{Person: a.Person, Task: a.TaskID, Step: a.StepID, Name: "approval.asked", Fingerprint: fp, Facts: map[string]any{"approval": a.ID, "rule": c.Rule, "action": fingerprint, "expires": expires}})
	})
	return a, err
}

// ErrAnswered means a question was already answered, or expired.
var ErrAnswered = errors.New("already answered")

// AnswerApproval records one answer. Only the first one counts.
func (s *Store) AnswerApproval(ctx context.Context, person, id, answer, change, on string, keepDays int) error {
	expired := false
	err := s.write(ctx, func(t *tx) error {
		var task, step, state string
		var had sql.NullString
		var expires int64
		if err := t.QueryRow("SELECT t.id, s.id, t.state, a.answer, a.expires_at FROM approvals a JOIN steps s ON s.id=a.step_id JOIN tasks t ON t.id=s.task_id WHERE a.id=? AND a.person_id=?", id, person).
			Scan(&task, &step, &state, &had, &expires); err != nil {
			return missing(err)
		}
		if had.Valid || state == "finished" {
			return ErrAnswered
		}
		if expires <= now() {
			answer, change, expired = "expired", "", true
		}
		var changeID any
		if change != "" {
			c, _, err := putContent(t, person, "text/plain", "owner", []byte(change), keepDays)
			if err != nil {
				return err
			}
			changeID = c
		}
		if _, err := t.Exec("UPDATE approvals SET answer=?, change_id=?, answered_by=?, answered_on=?, answered_at=? WHERE id=?", answer, changeID, person, on, now(), id); err != nil {
			return err
		}
		return record(t, Event{Person: person, Task: task, Step: step, Name: "approval.answered", Facts: map[string]any{"approval": id, "answer": answer, "on": on}})
	})
	if err == nil && expired {
		return ErrAnswered
	}
	return err
}

// ExpireApprovals closes questions nobody answered in time and returns them.
func (s *Store) ExpireApprovals(ctx context.Context) ([]Approval, error) {
	list, err := s.approvals(ctx, "WHERE a.answer IS NULL AND a.expires_at<=? ORDER BY a.id", now())
	if err != nil {
		return nil, err
	}
	out := list[:0]
	for _, a := range list {
		if err := s.AnswerApproval(ctx, a.Person, a.ID, "expired", "", "", 0); errors.Is(err, ErrAnswered) {
			out = append(out, a)
		} else if err != nil {
			return out, err
		}
	}
	return out, nil
}

// AnswerQuestion saves the owner's reply to a question from the agent.
func (s *Store) AnswerQuestion(ctx context.Context, x Task, step, text string, files []string, keepDays int) (Message, error) {
	var m Message
	err := s.write(ctx, func(t *tx) error {
		r, err := t.Exec("UPDATE steps SET state='done', finished_at=? WHERE id=? AND task_id=? AND kind='question' AND state='waiting'", now(), step, x.ID)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return ErrAnswered
		}
		var fp string
		if m, fp, err = addMessage(t, x.Person, x.ChatID, x.ID, "owner", "owner", text, files, keepDays); err != nil {
			return err
		}
		output, _, err := putContent(t, x.Person, "text/plain", "owner", []byte(text), keepDays)
		if err != nil {
			return err
		}
		if _, err := t.Exec("UPDATE steps SET output_id=? WHERE id=?", output, step); err != nil {
			return err
		}
		return record(t, Event{Person: x.Person, Task: x.ID, Step: step, Name: "question.answered", Fingerprint: fp})
	})
	return m, err
}

// AskQuestion posts the agent's question and waits for the owner.
func (s *Store) AskQuestion(ctx context.Context, x Task, step, text string, keepDays int) (Message, error) {
	var m Message
	return m, s.write(ctx, func(t *tx) (err error) {
		if m, _, err = addMessage(t, x.Person, x.ChatID, x.ID, "helper", "helper", text, nil, keepDays); err != nil {
			return err
		}
		if _, err = t.Exec("UPDATE steps SET state='waiting', action_kind='look', rule='look', started_at=? WHERE id=?", now(), step); err != nil {
			return err
		}
		return record(t, Event{Person: x.Person, Task: x.ID, Step: step, Name: "question.asked"})
	})
}
