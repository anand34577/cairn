package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// Totals is what has been spent so far, counting open reservations in full.
type Totals struct {
	Month, Day  int64 // everyone together
	Person      int64 // this person, this month
	Model       int64 // this model, this month
	Task        int64 // this task and its team
	TaskLimit   int64 // the limit of the first task of the team
	TaskSteps   int
	TaskWorked  int64 // milliseconds of finished steps
	TaskStopped bool
}

// Reservation asks to start one model call.
type Reservation struct {
	Person, Task       string // Task is empty for a model test
	Month, Day         string // for example 2026-12 and 2026-12-31
	Model, Destination string
	Purpose            string // empty for the task's own thinking, or search, reader, summary
	PriceKnown         bool
	// Decide returns how much to reserve, or a refusal code. It runs while
	// the database is locked, so no other call can use the same money.
	Decide func(Totals) (amount int64, refusal string)
}

// Reserved is a model call that may start.
type Reserved struct{ SpendingID, StepID string }

const spentSum = "SELECT COALESCE(SUM(COALESCE(actual,reserved)),0) FROM spending "

// Reserve records a model call before it starts. When refused, the refusal is
// saved as a step, so the owner can see it.
func (s *Store) Reserve(ctx context.Context, q Reservation) (out Reserved, refusal string, err error) {
	err = s.write(ctx, func(t *tx) error {
		var n Totals
		if err := t.QueryRow(`SELECT COALESCE(SUM(COALESCE(actual,reserved)),0), COALESCE(SUM(CASE WHEN day=? THEN COALESCE(actual,reserved) ELSE 0 END),0),
			COALESCE(SUM(CASE WHEN person_id=? THEN COALESCE(actual,reserved) ELSE 0 END),0), COALESCE(SUM(CASE WHEN model=? THEN COALESCE(actual,reserved) ELSE 0 END),0)
			FROM spending WHERE month=?`, q.Day, q.Person, q.Model, q.Month).Scan(&n.Month, &n.Day, &n.Person, &n.Model); err != nil {
			return err
		}
		position := 0
		if q.Task != "" {
			var root string
			if err := t.QueryRow("SELECT COALESCE(parent_id,id), state='finished' FROM tasks WHERE id=?", q.Task).Scan(&root, &n.TaskStopped); err != nil {
				return err
			}
			if err := t.QueryRow("SELECT cost_limit FROM tasks WHERE id=?", root).Scan(&n.TaskLimit); err != nil {
				return err
			}
			if err := t.QueryRow("SELECT COALESCE(SUM(cost),0) FROM tasks WHERE id=? OR parent_id=?", root, root).Scan(&n.Task); err != nil {
				return err
			}
			// Calls the service never accepted do not count as steps.
			if err := t.QueryRow(`SELECT COALESCE(SUM(CASE WHEN kind='model' AND state='failed' AND cost=0 AND reason='model_unavailable' THEN 0 ELSE 1 END),0), COALESCE(SUM(CASE WHEN kind='question' THEN 0 ELSE finished_at-started_at END),0), COALESCE(MAX(position),0)
				FROM steps WHERE task_id=?`, q.Task).Scan(&n.TaskSteps, &n.TaskWorked, &position); err != nil {
				return err
			}
		}
		var amount int64
		amount, refusal = q.Decide(n)
		state, event := "starting", "model.started"
		if refusal != "" {
			if q.Task == "" || n.TaskStopped {
				return nil
			}
			state, event, amount = "refused", "action.refused", 0
		}
		at := now()
		if q.Task != "" {
			out.StepID = NewID()
			var finished any
			if refusal != "" {
				finished = at
			}
			if _, err := t.Exec(`INSERT INTO steps (id, task_id, position, kind, name, action_kind, state, reason, rule, destination, repeat_key, cost, started_at, finished_at)
				VALUES (?,?,?,'model',?,'look',?,?,?,?,?,?,?,?)`, out.StepID, q.Task, position+1, q.Model, state, null(refusal), strings.TrimSuffix("budget:"+q.Purpose, ":"), q.Destination, NewID(), amount, at, finished); err != nil {
				return err
			}
			if _, err := t.Exec("UPDATE tasks SET cost=cost+?, price_known=CASE WHEN ?=1 THEN price_known ELSE 0 END, updated_at=? WHERE id=?", amount, q.PriceKnown, at, q.Task); err != nil {
				return err
			}
		}
		if refusal == "" {
			out.SpendingID = NewID()
			if _, err := t.Exec("INSERT INTO spending (id, person_id, task_id, step_id, month, day, model, reserved, created_at) VALUES (?,?,?,?,?,?,?,?,?)",
				out.SpendingID, q.Person, null(q.Task), null(out.StepID), q.Month, q.Day, q.Model, amount, at); err != nil {
				return err
			}
		}
		facts := map[string]any{"model": q.Model, "destination": q.Destination, "reserved": amount}
		if refusal != "" {
			facts["reason"] = refusal
		}
		return record(t, Event{Person: q.Person, Task: q.Task, Step: out.StepID, Name: event, Facts: facts})
	})
	return out, refusal, err
}

// SaveRequest keeps the exact bytes about to be sent.
func (s *Store) SaveRequest(ctx context.Context, step string, body []byte, keepDays int) error {
	return s.write(ctx, func(t *tx) error {
		var person string
		if err := t.QueryRow("SELECT t.person_id FROM steps p JOIN tasks t ON t.id=p.task_id WHERE p.id=?", step).Scan(&person); err != nil {
			return err
		}
		id, _, err := putContent(t, person, "application/json", "cairn", body, keepDays)
		if err != nil {
			return err
		}
		_, err = t.Exec("UPDATE steps SET input_id=? WHERE id=?", id, step)
		return err
	})
}

// ModelResult is how a model call ended.
type ModelResult struct {
	State, Reason                     string // done, failed or unknown
	Cost                              int64
	CostKnown                         bool // false keeps the full reservation as the cost
	TokensIn, TokensReused, TokensOut int64
	Output                            []byte    // the whole reply, as JSON
	Next                              []NewStep // actions the model proposed
	Answer                            string    // posted to the chat when Outcome is set
	Files                             []string  // files that go with the answer
	Note                              string    // what Cairn itself says about the answer
	Outcome, TaskReason               string    // finish the task in the same transaction
	KeepDays                          int
}

// FinishModel saves the end of a model call: its real cost, its reply, the
// actions it proposed and, when it answered, the answer with any note about it.
// All of it, or none. It returns the new messages.
func (s *Store) FinishModel(ctx context.Context, r Reserved, m ModelResult) ([]Message, error) {
	var said []Message
	err := s.write(ctx, func(t *tx) error {
		var person, task string
		var reserved int64
		var actual sql.NullInt64
		if err := t.QueryRow("SELECT person_id, COALESCE(task_id,''), reserved, actual FROM spending WHERE id=?", r.SpendingID).Scan(&person, &task, &reserved, &actual); err != nil {
			return err
		}
		if actual.Valid {
			return errors.New("this model call was already finished")
		}
		cost := reserved
		if m.CostKnown {
			cost = m.Cost
			if _, err := t.Exec("UPDATE spending SET actual=? WHERE id=?", cost, r.SpendingID); err != nil {
				return err
			}
		}
		at := now()
		facts := map[string]any{"state": m.State, "cost": cost, "tokens_in": m.TokensIn, "tokens_out": m.TokensOut}
		if m.Reason != "" {
			facts["reason"] = m.Reason
		}
		if task == "" {
			return record(t, Event{Person: person, Name: "model.finished", Facts: facts})
		}
		var chat, state string
		if err := t.QueryRow("SELECT COALESCE(chat_id,''), state FROM tasks WHERE id=?", task).Scan(&chat, &state); err != nil {
			return err
		}
		var output any
		var fp string
		if m.Output != nil {
			id, f, err := putContent(t, person, "application/json", "helper", m.Output, m.KeepDays)
			if err != nil {
				return err
			}
			output, fp = id, f
		}
		var position int
		if err := t.QueryRow(`UPDATE steps SET state=?, reason=?, cost=?, tokens_in=?, tokens_reused=?, tokens_out=?, output_id=?, finished_at=? WHERE id=? RETURNING position`,
			m.State, null(m.Reason), cost, m.TokensIn, m.TokensReused, m.TokensOut, output, at, r.StepID).Scan(&position); err != nil {
			return err
		}
		if _, err := t.Exec("UPDATE tasks SET cost=cost+?, updated_at=? WHERE id=?", cost-reserved, at, task); err != nil {
			return err
		}
		if err := record(t, Event{Person: person, Task: task, Step: r.StepID, Name: "model.finished", Facts: facts, Fingerprint: fp}); err != nil {
			return err
		}
		if state == "finished" {
			return nil
		}
		if err := addSteps(t, person, task, position, m.Next, m.KeepDays); err != nil {
			return err
		}
		if m.Outcome == "" {
			return nil
		}
		if m.Answer != "" {
			a, _, err := addMessage(t, person, chat, task, "helper", "helper", m.Answer, m.Files, m.KeepDays)
			if err != nil {
				return err
			}
			said = []Message{a}
			if m.Note != "" {
				if a, _, err = addMessage(t, person, chat, task, "cairn", "cairn", m.Note, nil, m.KeepDays); err != nil {
					return err
				}
				said = append(said, a)
			}
		}
		_, err := finishTask(t, task, m.Outcome, m.TaskReason)
		return err
	})
	if err != nil {
		return nil, err
	}
	if len(said) > 0 && len(m.Files) > 0 {
		var person string
		if err := s.read(ctx).QueryRow("SELECT person_id FROM messages WHERE id=?", said[0].ID).Scan(&person); err == nil {
			said[0].Files, _ = s.files(ctx, person, m.Files)
		}
	}
	return said, nil
}

// CloseInterrupted marks model calls that were running when the program
// stopped. Their full reservation stays counted as spent. Actions keep their
// state: the engine decides about each one.
func (s *Store) CloseInterrupted(ctx context.Context) (int, error) {
	n := 0
	err := s.write(ctx, func(t *tx) error {
		type open struct{ step, task, person string }
		rows, err := t.Query("SELECT p.id, p.task_id, t.person_id FROM steps p JOIN tasks t ON t.id=p.task_id WHERE p.state='starting' AND p.kind='model'")
		found, err := collect(rows, err, func(o *open) []any { return []any{&o.step, &o.task, &o.person} })
		if err != nil {
			return err
		}
		for _, x := range found {
			if _, err := t.Exec("UPDATE steps SET state='unknown', reason='interrupted', finished_at=started_at WHERE id=?", x.step); err != nil {
				return err
			}
			if err := record(t, Event{Person: x.person, Task: x.task, Step: x.step, Name: "model.finished", Facts: map[string]any{"state": "unknown", "reason": "interrupted"}}); err != nil {
				return err
			}
		}
		n = len(found)
		_, err = t.Exec("UPDATE tasks SET state='queued' WHERE state='working'")
		return err
	})
	return n, err
}

// Spent is an amount for one day and one model.
type Spent struct {
	Day    string `json:"day"`
	Model  string `json:"model"`
	Job    string `json:"job"`
	Amount int64  `json:"amount"`
}

// MonthSpent returns the total for a month, counting reservations. An empty
// person means everyone.
func (s *Store) MonthSpent(ctx context.Context, person, month string) (int64, error) {
	var n int64
	if person == "" {
		return n, s.read(ctx).QueryRow(spentSum+"WHERE month=?", month).Scan(&n)
	}
	return n, s.read(ctx).QueryRow(spentSum+"WHERE month=? AND person_id=?", month, person).Scan(&n)
}

// SpentByDay returns one person's costs in a month by day, model and job.
func (s *Store) SpentByDay(ctx context.Context, person, month string) ([]Spent, error) {
	rows, err := s.read(ctx).Query(`SELECT p.day, p.model, COALESCE(j.name,''), SUM(COALESCE(p.actual,p.reserved)) FROM spending p LEFT JOIN tasks t ON t.id=p.task_id LEFT JOIN jobs j ON j.id=t.job_id
		WHERE p.person_id=? AND p.month=? GROUP BY 1,2,3 ORDER BY 1,2,3`, person, month)
	return collect(rows, err, func(x *Spent) []any { return []any{&x.Day, &x.Model, &x.Job, &x.Amount} })
}
