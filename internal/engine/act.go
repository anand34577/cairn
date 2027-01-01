package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"cairn/internal/gate"
	"cairn/internal/hands"
	"cairn/internal/proof"
	"cairn/internal/store"
	"cairn/internal/text"
)

const (
	together    = 4 // Look actions at the same time
	tooOften    = 3 // the same action failing this often ends the task
	mostSeconds = 180
)

// record is what an action answered in the task that is repeated.
type record struct {
	step   store.Step
	body   []byte
	kind   string
	origin string
}

func (e *Engine) input(ctx context.Context, t store.Task, p store.Step) (json.RawMessage, error) {
	if p.InputID == "" {
		return nil, errNoText
	}
	b, _, _, _, err := e.Store.Content(ctx, t.Person, p.InputID)
	return b, err
}

func (e *Engine) recorded(ctx context.Context, t store.Task) (map[string]record, error) {
	steps, err := e.Store.Steps(ctx, t.ReplayOf)
	if err != nil {
		return nil, err
	}
	out := map[string]record{}
	for _, p := range steps {
		if p.Kind == "model" {
			continue
		}
		in, err := e.input(ctx, t, p)
		if err != nil {
			continue
		}
		r := record{step: p}
		if p.OutputID != "" {
			if r.body, _, r.kind, r.origin, err = e.Store.Content(ctx, t.Person, p.OutputID); err != nil {
				continue
			}
		}
		out[gate.Fingerprint(p.Name, in)] = r
	}
	return out, nil
}

// act carries out what the model proposed, in order. It returns goOn when
// every action has a result.
func (e *Engine) act(ctx context.Context, r *run, steps []store.Step) (verdict, error) {
	var open []store.Step
	for _, p := range steps {
		if p.Kind != "model" && (p.State == "proposed" || p.State == "waiting" || p.State == "starting") {
			open = append(open, p)
		}
	}
	for len(open) > 0 {
		if ctx.Err() != nil {
			return endNow, nil
		}
		// Look actions next to each other may run together.
		n := 0
		for n < len(open) && n < together && e.simple(r, open[n]) {
			n++
		}
		if n > 1 {
			var wg sync.WaitGroup
			results := make([]string, n)
			problems := make([]error, n)
			for i, p := range open[:n] {
				wg.Go(func() { results[i], problems[i] = e.one(ctx, r, p) })
			}
			wg.Wait()
			for i := range n {
				if problems[i] != nil {
					return endNow, problems[i]
				}
				if results[i] != "" {
					e.park(ctx, r.task, results[i])
					return endNow, nil
				}
			}
			open = open[n:]
			continue
		}
		wait, err := e.one(ctx, r, open[0])
		if err != nil || ctx.Err() != nil {
			return endNow, err
		}
		switch {
		case wait == WaitTeam && len(open) > 1 && open[1].Name == "team.ask":
			// Teammates can work side by side.
		case wait == WaitTeam:
			e.park(ctx, r.task, wait)
			return endNow, nil
		case wait != "":
			if wait == "over" {
				return endNow, nil
			}
			e.park(ctx, r.task, wait)
			return endNow, nil
		}
		open = open[1:]
	}
	if t, err := e.Store.Task(ctx, r.task.Person, r.task.ID); err == nil {
		r.task.Marked, r.task.ReadPrivate = t.Marked, t.ReadPrivate
		r.env.Task = r.task
	}
	if stuck, err := e.stuck(ctx, r.task); err != nil {
		return endNow, err
	} else if stuck {
		e.finish(r.task, "failed", "repeated_failure")
		return endNow, nil
	}
	return goOn, nil
}

// simple reports whether an action only looks, so it can run beside others.
func (e *Engine) simple(r *run, p store.Step) bool {
	t := r.tool(p.Name)
	return t != nil && p.Kind == "action" && p.State != "waiting" && t.Kind == gate.Look && t.Name != "team.ask" && !t.Message
}

// stuck reports whether the last tries of one action all failed.
func (e *Engine) stuck(ctx context.Context, t store.Task) (bool, error) {
	steps, err := e.Store.Steps(ctx, t.ID)
	if err != nil {
		return false, err
	}
	count := map[string]int{}
	worst := false
	for _, p := range steps {
		if p.Kind != "action" {
			continue
		}
		key := p.Name
		if p.ActionKind == gate.Look || p.ActionKind == "" {
			in, err := e.input(ctx, t, p) // three different pages may be down
			if err != nil {
				continue
			}
			key = gate.Fingerprint(p.Name, in)
		}
		if p.State == "failed" || p.State == "refused" && !yourChoice[p.Reason] || p.Proof == proof.DidNotWork {
			count[key]++
		} else {
			count[key] = 0
		}
		worst = count[key] >= tooOften
	}
	return worst, nil
}

// change saves a new state and tells open pages.
func (e *Engine) change(ctx context.Context, r *run, p store.Step, c store.StepChange) (bool, error) {
	c.Step, c.KeepDays = p.ID, r.settings.Keep.TextDays
	open, err := e.Store.ChangeStep(context.WithoutCancel(ctx), c)
	if err == nil {
		e.publishStep(r.task, p.Name, c.State, c.Destination)
	}
	return open, err
}

// one carries out a single step. It returns what the task must wait for, "over"
// when the task ended, or nothing.
func (e *Engine) one(ctx context.Context, r *run, p store.Step) (string, error) {
	in, err := e.input(ctx, r.task, p)
	if err != nil {
		return "", errNoText
	}
	refuse := func(code, words string) (string, error) {
		c := store.StepChange{State: "refused", Reason: code, Rule: "refused:" + code}
		if words != "" {
			c.Output, c.OutputType, c.Origin = []byte(words), "text/plain", "cairn"
		}
		_, err := e.change(ctx, r, p, c)
		return "", err
	}
	tool := r.tool(p.Name)
	if tool == nil && p.State == "starting" {
		_, err := e.change(ctx, r, p, store.StepChange{State: "unknown", Proof: proof.Unknown, Reason: "interrupted"})
		return "", err
	}
	if tool == nil {
		return refuse("no_ability", "")
	}
	if p.State == "proposed" {
		if err := tool.Valid(in); err != nil {
			_, err := e.change(ctx, r, p, store.StepChange{State: "failed", ActionKind: tool.Kind, Reason: "bad_input", Proof: proof.DidNotWork, Output: []byte(cut(err.Error(), 500)), OutputType: "text/plain", Origin: "cairn"})
			return "", err
		}
	}
	if r.recorded != nil {
		return "", e.replay(ctx, r, p, tool, in)
	}
	if tool.Name == "ask.owner" {
		return e.question(ctx, r, p, in)
	}
	if tool.Name == "team.ask" && p.State == "waiting" {
		return e.teamResult(ctx, r, p)
	}

	env := *r.env
	env.RepeatKey = p.RepeatKey
	env.Task = r.task
	env.Known = func(a string) bool { return e.known(ctx, r)[hands.Plain(a)] }

	doubt := false
	if p.State == "starting" { // Cairn stopped while it ran
		switch {
		case tool.Kind == gate.Look || tool.Repeatable:
		case tool.Check != nil:
			switch tool.Check(ctx, &env, in) {
			case proof.Happened:
				_, err := e.change(ctx, r, p, store.StepChange{State: "done", Proof: proof.Checked, Output: []byte("It had already happened before Cairn was interrupted."), OutputType: "text/plain", Origin: "cairn"})
				return "", err
			case proof.CannotTell:
				_, err := e.change(ctx, r, p, store.StepChange{State: "unknown", Proof: proof.Unknown, Reason: "interrupted"})
				return "", err
			}
		default:
			_, err := e.change(ctx, r, p, store.StepChange{State: "unknown", Proof: proof.Unknown, Reason: "interrupted"})
			return "", err
		}
	}
	if tool.Kind != gate.Look {
		if doubt, err = e.doubtful(ctx, r.task, p, in); err != nil {
			return "", err
		}
	}

	if tool.Now != nil {
		on, changed := tool.Now(ctx)
		fresh := *tool
		fresh.Enabled, fresh.Changed = on, changed
		tool = &fresh
	}
	a := gate.Action{Person: r.person, Task: r.task, Name: tool.Name, Input: in, Kind: tool.Kind, Enabled: tool.Enabled, Changed: tool.Changed, Final: tool.Final, Message: tool.Message, Job: r.task.JobID, Doubt: doubt}
	if tool.Place != nil {
		a.Place = tool.Place(&env, in)
	}
	if tool.Destination != nil {
		a.Destination = tool.Destination(&env, in)
		a.Leaves = a.Destination != "" && a.Destination != "local"
	}
	if tool.ModelWords != nil {
		a.ModelWords = tool.ModelWords(&env, in)
	}
	if tool.Message {
		names, err := e.Store.FamilyNames(ctx, r.task)
		if err != nil {
			return "", err
		}
		for _, n := range names {
			if t := r.tool(n); t != nil && t.Message {
				a.Messages++
			}
		}
	}
	fingerprint := gate.Fingerprint(tool.Name, in)
	asked, err := e.Store.StepApprovals(ctx, p.ID)
	if err != nil {
		return "", err
	}
	if len(asked) > 0 {
		switch x := asked[0]; {
		case x.Answer == "" && p.State == "waiting":
			return WaitApproval, nil
		case x.Answer == "no":
			return refuse("said_no", "")
		case x.Answer == "change":
			return refuse("changed", x.Change)
		case x.Answer == "expired":
			return refuse("approval_expired", "")
		case x.Fingerprint == fingerprint:
			a.Yes = true
		}
	}
	if a.Task.Marked && a.Task.ReadPrivate && a.Leaves {
		if a.YesTask, err = e.taskYes(ctx, r.task, tool.Name); err != nil {
			return "", err
		}
	}
	d, err := e.Gate.Decide(ctx, a)
	if err != nil {
		return "", err
	}
	if d.Code != "" {
		if _, err := e.change(ctx, r, p, store.StepChange{State: "refused", ActionKind: known(tool.Kind), Reason: d.Code, Rule: d.Rule, Destination: a.Destination}); err != nil {
			return "", err
		}
		if d.Code == gate.MessageLimit {
			e.finish(r.task, "failed", d.Code)
			return "over", nil
		}
		return "", nil
	}
	if d.Ask {
		return WaitApproval, e.askOwner(ctx, r, p, tool, a, d.Rule, fingerprint, &env)
	}
	return e.carryOut(ctx, r, p, tool, a, d, &env)
}

func (e *Engine) carryOut(ctx context.Context, r *run, p store.Step, tool *hands.Tool, a gate.Action, d gate.Decision, env *hands.Env) (string, error) {
	open, err := e.change(ctx, r, p, store.StepChange{State: "starting", ActionKind: tool.Kind, Rule: d.Rule, Destination: a.Destination})
	if err != nil || !open {
		return "", err
	}
	if tool.Name == "team.ask" {
		return e.teamStart(ctx, r, p, a.Input)
	}
	limited, cancel := context.WithTimeout(ctx, mostSeconds*time.Second)
	res, err := func() (res hands.Result, err error) {
		defer cancel()
		defer func() {
			if x := recover(); x != nil {
				slog.Error("an ability broke", "ability", tool.Name, "problem", x)
				res, err = hands.Result{Failed: true, Reason: "internal", Text: "The ability broke."}, hands.ErrUnsure
			}
		}()
		return tool.Do(limited, d.Pass, env, a.Input)
	}()
	if err != nil && e.base.Err() != nil {
		// Cairn is closing. The step stays open, and the next start finds out
		// whether it happened, just as after a crash.
		return "", err
	}
	c := store.StepChange{State: "done", OutputType: "text/plain", Origin: "cairn", Undo: res.Undo}
	if tool.Outside {
		c.Origin = "outside"
	}
	switch {
	case err != nil && tool.Kind == gate.Look:
		c.State, c.Reason, c.Proof, c.Origin = "failed", "problem", proof.DidNotWork, "cairn"
		if errors.Is(limited.Err(), context.DeadlineExceeded) {
			c.Reason = "too_slow"
		}
		c.Output = []byte(cut(err.Error(), 500))
	case err != nil:
		c.State, c.Reason, c.Proof, c.Origin = "unknown", "no_answer", proof.Unknown, "cairn"
		if tool.Check != nil && ctx.Err() == nil {
			switch tool.Check(ctx, env, a.Input) {
			case proof.Happened:
				c.State, c.Reason, c.Proof = "done", "", proof.Checked
			case proof.DidNotHappen:
				c.State, c.Reason, c.Proof = "failed", "problem", proof.DidNotWork
			}
		}
		c.Output = []byte(cut(strings.TrimSpace(res.Text+"\n"+err.Error()), 500))
	case res.Failed:
		c.State, c.Reason, c.Proof = "failed", res.Reason, proof.DidNotWork
		c.Output = []byte(res.Text)
	default:
		if tool.Kind != gate.Look {
			if c.Proof = proof.Decide(res.Found, res.Looked, res.Reference); c.Proof == proof.DidNotWork {
				c.State = "failed"
			}
		}
		c.Output = []byte(res.Text)
	}
	if ctx.Err() != nil && c.State == "failed" {
		c.Reason = gate.Stopped
	}
	if c.State == "done" && tool.Outside && r.settings.Safety.CarefulReader && res.Picture == nil {
		words, err := e.condense(ctx, r, strings.TrimSpace(tool.Name+" "+a.Destination), res.Text)
		if err != nil {
			c.State, c.Reason, c.Proof, c.Origin = "failed", "reader_problem", proof.DidNotWork, "cairn"
			words = "Outside text could not be read safely."
		}
		c.Output = []byte(words)
	}
	if res.Picture != nil && c.State == "done" {
		c.Output, c.OutputType = res.Picture.Data, res.Picture.Type
	}
	if len(res.Files) > 0 && c.State == "done" {
		var ids []string
		for _, f := range res.Files {
			ids = append(ids, f.ID)
		}
		c.Output, c.OutputType, c.Origin = []byte(jsonOf(ids)), filesType, "cairn"
	}
	c.Marks = tool.Outside && len(c.Output) > 0 && c.Origin == "outside"
	c.ReadPrivate = tool.Private && c.State == "done"
	_, err = e.change(ctx, r, p, c)
	return "", err
}

// known lists the addresses this task has really seen.
func (e *Engine) known(ctx context.Context, r *run) map[string]bool {
	if r.opening == nil {
		return nil
	}
	req := *r.opening
	h, err := e.replies(ctx, r, &req, "")
	if err != nil {
		return nil
	}
	return h.known(req)
}

// doubtful reports whether this exact action may already have happened.
func (e *Engine) doubtful(ctx context.Context, t store.Task, p store.Step, in json.RawMessage) (bool, error) {
	steps, err := e.Store.Steps(ctx, t.ID)
	if err != nil {
		return false, err
	}
	for _, x := range steps {
		if x.ID != p.ID && x.Name == p.Name && x.State == "unknown" {
			if old, err := e.input(ctx, t, x); err != nil || bytes.Equal(old, in) {
				return true, nil
			}
		}
	}
	return false, nil
}

// taskYes reports whether the owner allowed an ability for the whole task.
func (e *Engine) taskYes(ctx context.Context, t store.Task, name string) (bool, error) {
	steps, err := e.Store.Steps(ctx, t.ID)
	if err != nil {
		return false, err
	}
	for _, p := range steps {
		if p.Name != name || p.Kind != "action" {
			continue
		}
		list, err := e.Store.StepApprovals(ctx, p.ID)
		if err != nil {
			return false, err
		}
		for _, a := range list {
			if a.Answer == "yes_task" {
				return true, nil
			}
		}
	}
	return false, nil
}

// ---- Approvals ----

// Card is what the owner sees before saying yes.
type Card struct {
	Ability     string        `json:"ability"`
	Kind        string        `json:"kind"`
	Rule        string        `json:"rule"`
	Fields      []hands.Field `json:"fields"`
	Why         string        `json:"why"`
	Destination string        `json:"destination,omitempty"`
	Outside     bool          `json:"outside"` // the task has read text from strangers
	Standing    bool          `json:"standing"`
	WholeTask   bool          `json:"whole_task"`
	Job         string        `json:"job,omitempty"`
	Phrase      string        `json:"phrase,omitempty"`
}

func (e *Engine) askOwner(ctx context.Context, r *run, p store.Step, tool *hands.Tool, a gate.Action, rule, fingerprint string, env *hands.Env) error {
	card := Card{Ability: tool.Name, Kind: tool.Kind, Rule: rule, Why: cut(r.own.Text, 500), Destination: a.Destination, Outside: r.task.Marked, Job: r.task.JobID,
		Standing: r.task.JobID != "" && !tool.Final && tool.Kind == gate.Careful && rule != "doubt", WholeTask: rule == "marked_private", Phrase: tool.Phrase}
	if tool.Card != nil {
		card.Fields = tool.Card(env, a.Input)
	} else {
		card.Fields = plainCard(a.Input)
	}
	e.origins(ctx, r, card.Fields)
	expires := time.Now().Add(time.Duration(r.settings.Limits.ApprovalMinutes) * time.Minute).UnixMilli()
	x, err := e.Store.AskApproval(ctx, store.StepChange{Step: p.ID, ActionKind: tool.Kind, Rule: rule, Destination: a.Destination, KeepDays: r.settings.Keep.TextDays}, fingerprint, []byte(jsonOf(card)), expires)
	if errors.Is(err, store.ErrNotFound) {
		return nil // stopped meanwhile
	}
	if err == nil {
		e.Live.Publish(r.person.ID, "approval.asked", map[string]string{"id": x.ID, "task_id": r.task.ID, "chat_id": r.task.ChatID})
	}
	return err
}

func plainCard(in json.RawMessage) []hands.Field {
	d := json.NewDecoder(bytes.NewReader(in))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return nil
	}
	var out []hands.Field
	for d.More() {
		name, _ := d.Token()
		var v json.RawMessage
		if d.Decode(&v) != nil {
			break
		}
		s := string(v)
		var words string
		if json.Unmarshal(v, &words) == nil {
			s = words
		}
		key, _ := name.(string)
		out = append(out, hands.Field{Name: "=" + key, Value: cut(s, 2_000)})
	}
	return out
}

// origins finds out where each value on a card came from, by looking for it.
func (e *Engine) origins(ctx context.Context, r *run, fields []hands.Field) {
	if r.opening == nil {
		return
	}
	req := *r.opening
	_, _ = e.replies(ctx, r, &req, "")
	owner, memory, outside := "", "", ""
	for _, t := range req.Turns {
		if t.Role == "owner" {
			for _, p := range unwrapped(t.Text) {
				switch p[0] {
				case "memory":
					memory += p[1] + "\n"
				case "outside":
					outside += p[1] + "\n"
				default:
					owner += p[1] + "\n"
				}
			}
		}
		for _, x := range t.Results {
			outside += x.Text + "\n"
		}
	}
	// Values from outside come first: they need the most attention.
	for i := range fields {
		v := strings.TrimSpace(fields[i].Value)
		switch {
		case v == "":
		case strings.Contains(strings.ToLower(owner), strings.ToLower(v)):
			fields[i].Origin = "owner"
		case strings.Contains(outside, v):
			fields[i].Origin = "outside"
		case strings.Contains(memory, v):
			fields[i].Origin = "memory"
		default:
			fields[i].Origin = "helper"
		}
	}
	sorted := make([]hands.Field, 0, len(fields))
	for _, first := range []bool{true, false} {
		for _, f := range fields {
			if (f.Origin == "outside") == first {
				sorted = append(sorted, f)
			}
		}
	}
	copy(fields, sorted)
}

// Answer is what the owner says to an approval.
type Answer struct {
	Say    string // yes, yes_task, no or change
	Change string
	Phrase string
	On     string // web or telegram
	// A standing permission for the job this belongs to.
	PerDay int
	Until  int64
}

// ErrPhrase means the words that must be typed were not right.
var ErrPhrase = errors.New("wrong phrase")

// Reply records the owner's answer and lets the task go on.
func (e *Engine) Reply(ctx context.Context, person, id string, a Answer) error {
	x, err := e.Store.Approval(ctx, person, id)
	if err != nil {
		return err
	}
	var card Card
	if err := json.Unmarshal(x.Card, &card); err != nil {
		return store.ErrAnswered // its text was deleted
	}
	if a.Say == "yes_task" && !card.WholeTask {
		return store.ErrNotFound
	}
	if strings.HasPrefix(a.Say, "yes") && card.Phrase != "" && !strings.EqualFold(strings.TrimSpace(a.Phrase), card.Phrase) {
		return ErrPhrase
	}
	if a.PerDay > 0 && (!card.Standing || a.Say != "yes" || a.PerDay > 100 || a.Until > time.Now().AddDate(1, 0, 1).UnixMilli() || a.Until < time.Now().UnixMilli()) {
		return store.ErrNotFound
	}
	if err := e.Store.AnswerApproval(ctx, person, id, a.Say, a.Change, a.On, e.Settings().Keep.TextDays); err != nil {
		return err
	}
	if a.PerDay > 0 {
		if err := e.Store.AddPermission(ctx, person, &store.Permission{Ability: card.Ability, Destination: card.Destination, JobID: card.Job, PerDay: a.PerDay, Until: a.Until}); err != nil {
			return err
		}
	}
	e.Live.Publish(person, "approval.closed", map[string]string{"id": id, "answer": a.Say, "task_id": x.TaskID, "chat_id": x.ChatID})
	e.unpark(x.TaskID)
	return nil
}

// ---- Questions and teams ----

func (e *Engine) question(ctx context.Context, r *run, p store.Step, in json.RawMessage) (string, error) {
	if p.State == "waiting" {
		return WaitQuestion, nil
	}
	var q struct {
		Question string
		Choices  []string
	}
	_ = json.Unmarshal(in, &q)
	words := q.Question
	for _, c := range q.Choices {
		words += "\n- " + c
	}
	m, err := e.Store.AskQuestion(ctx, r.task, p.ID, words, r.settings.Keep.TextDays)
	if err != nil {
		return "", err
	}
	e.Live.Publish(r.person.ID, "message.added", m)
	return WaitQuestion, nil
}

func (e *Engine) team(ctx context.Context, r *run) []store.Agent {
	if r.task.Parent != "" || len(r.agent.Team) == 0 {
		return nil
	}
	all, err := e.Store.Agents(ctx, r.person.ID)
	if err != nil {
		return nil
	}
	var out []store.Agent
	for _, a := range all {
		for _, id := range r.agent.Team {
			if a.ID == id && a.ID != r.agent.ID {
				out = append(out, a)
			}
		}
	}
	return out
}

func (e *Engine) teamStart(ctx context.Context, r *run, p store.Step, in json.RawMessage) (string, error) {
	// After a crash the teammate's task may already be there.
	if had, err := e.teammate(ctx, r, p); err != nil {
		return "", err
	} else if had != nil {
		_, err := e.change(ctx, r, p, store.StepChange{State: "waiting"})
		return WaitTeam, err
	}
	var q struct{ Agent, Request string }
	_ = json.Unmarshal(in, &q)
	var mate *store.Agent
	for _, a := range e.team(ctx, r) {
		if strings.EqualFold(a.Name, strings.TrimSpace(q.Agent)) {
			mate = &a
			break
		}
	}
	if mate == nil {
		_, err := e.change(ctx, r, p, store.StepChange{State: "failed", Reason: "no_teammate", Proof: proof.DidNotWork, Output: []byte("There is no agent with this name in the team."), OutputType: "text/plain", Origin: "cairn"})
		return "", err
	}
	c, err := e.Store.CreateChat(ctx, r.person.ID, mate.ID, "team", r.task.ChatID)
	if err != nil {
		return "", err
	}
	x, _, err := e.Store.CreateTask(ctx, store.NewTask{Person: r.person.ID, Agent: mate.ID, Chat: c.ID, Text: q.Request, Parent: r.task.ID, ParentStep: p.ID, Job: r.task.JobID,
		SettingsVersion: r.task.Settings, CostLimit: r.task.CostLimit, KeepDays: r.settings.Keep.TextDays, Marked: r.task.Marked, ReadPrivate: r.task.ReadPrivate})
	if err != nil {
		return "", err
	}
	if _, err := e.change(ctx, r, p, store.StepChange{State: "waiting", Destination: mate.Name}); err != nil {
		return "", err
	}
	e.Live.Publish(r.person.ID, "task.updated", x)
	e.Wake()
	return WaitTeam, nil
}

func (e *Engine) teammate(ctx context.Context, r *run, p store.Step) (*store.Task, error) {
	list, err := e.Store.Related(ctx, r.person.ID, "parent", r.task.ID, 200)
	if err != nil {
		return nil, err
	}
	for _, x := range list {
		if x.ParentStep == p.ID {
			return &x, nil
		}
	}
	return nil, nil
}

func (e *Engine) teamResult(ctx context.Context, r *run, p store.Step) (string, error) {
	x, err := e.teammate(ctx, r, p)
	if err != nil {
		return "", err
	}
	if x != nil && x.State != "finished" {
		return WaitTeam, nil
	}
	c := store.StepChange{State: "failed", Reason: "team_failed", Proof: proof.DidNotWork, OutputType: "text/plain", Origin: "helper"}
	if x != nil {
		list, err := e.Store.TaskMessages(ctx, r.person.ID, x.ID)
		if err != nil {
			return "", err
		}
		for _, m := range list {
			if m.Sender == "helper" {
				c.Output = []byte(m.Text)
			}
		}
		if len(c.Output) > 0 && (x.Outcome == "done" || x.Outcome == "partly_done") {
			c.State, c.Reason, c.Proof = "done", "", ""
			if x.Outcome == "partly_done" {
				c.Output = append([]byte("Not everything worked. "), c.Output...)
			}
			c.Output = append(c.Output, []byte("\n"+e.whatHappened(ctx, *x))...)
		} else if x.Reason != "" {
			c.Output = []byte(text.Get("en", "reason."+x.Reason, nil))
		}
		if x.Marked && len(c.Output) > 0 {
			c.Origin = "outside" // it may repeat what strangers wrote
		}
		c.Marks, c.ReadPrivate = x.Marked, x.ReadPrivate
	}
	_, err = e.change(ctx, r, p, c)
	return "", err
}

// whatHappened lists the real results of a teammate, whatever it claims.
func (e *Engine) whatHappened(ctx context.Context, x store.Task) string {
	steps, err := e.Store.Steps(ctx, x.ID)
	if err != nil {
		return ""
	}
	out := "Cairn's record of its actions:"
	n := 0
	for _, p := range steps {
		if p.Kind == "action" && p.ActionKind != gate.Look && p.ActionKind != "" {
			result := p.Proof
			if result == "" {
				result = p.State
			}
			out += " " + p.Name + "=" + result + ";"
			n++
		}
	}
	if n == 0 {
		return out + " it changed and sent nothing."
	}
	return out
}

// replay answers an action from the recorded task. Nothing real happens.
func (e *Engine) replay(ctx context.Context, r *run, p store.Step, tool *hands.Tool, in json.RawMessage) error {
	x, ok := r.recorded[gate.Fingerprint(tool.Name, in)]
	if !ok {
		_, err := e.change(ctx, r, p, store.StepChange{State: "refused", ActionKind: tool.Kind, Reason: "not_recorded", Rule: "replay"})
		return err
	}
	c := store.StepChange{State: x.step.State, ActionKind: tool.Kind, Rule: "replay", Proof: x.step.Proof, Reason: x.step.Reason, Output: x.body, OutputType: x.kind, Origin: x.origin, Marks: tool.Outside, ReadPrivate: tool.Private}
	if c.State != "done" && c.State != "failed" && c.State != "unknown" {
		c.State = "refused"
	}
	_, err := e.change(ctx, r, p, c)
	return err
}

// ---- Undo ----

// UndoStep reverses an action that can be undone.
func (e *Engine) UndoStep(ctx context.Context, person, id string) error {
	p, err := e.Store.Step(ctx, person, id)
	if err != nil {
		return err
	}
	if !p.CanUndo {
		return store.ErrNotFound
	}
	what, ref, _ := strings.Cut(p.UndoRef, ":")
	switch what {
	case "memory":
		err = e.Store.Unremember(ctx, person, ref)
	case "job":
		err = e.Store.RemoveJob(ctx, person, ref)
	case "skill":
		err = e.Store.RemoveSkill(ctx, person, ref)
	case "draft":
		if e.DropDraft == nil {
			return hands.ErrChanged
		}
		err = e.DropDraft(ctx, ref)
	default:
		folders, ferr := e.Store.Folders(ctx, person)
		if ferr != nil {
			return ferr
		}
		env := &hands.Env{Folders: folders}
		err = e.Undo.Back(p.UndoRef, env.Allowed)
	}
	if err != nil {
		return err
	}
	if err := e.Store.MarkUndone(ctx, person, p); err != nil {
		return err
	}
	if t, err := e.Store.Task(ctx, person, p.TaskID); err == nil {
		e.publish(t)
	}
	return nil
}

// known keeps records clean when an ability claims a kind that does not exist.
// The Gate has already refused it.
func known(kind string) string {
	switch kind {
	case gate.Look, gate.Undoable, gate.Careful:
		return kind
	}
	return gate.Never
}
