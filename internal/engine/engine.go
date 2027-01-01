// Package engine moves tasks forward one saved step at a time.
package engine

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"cairn/internal/brain"
	"cairn/internal/config"
	"cairn/internal/gate"
	"cairn/internal/hands"
	"cairn/internal/live"
	"cairn/internal/secrets"
	"cairn/internal/store"
	"cairn/internal/text"
)

const atOnce = 4 // tasks working at the same time

// Engine runs tasks.
type Engine struct {
	Store    *store.Store
	Settings func() *config.Settings
	Gate     *gate.Gate
	Live     *live.Hub
	Keys     secrets.Store
	Web      *hands.Web
	Undo     hands.Undo
	// NewBrain returns the adapter for a model.
	NewBrain func(config.Model) (brain.Brain, error)
	// More returns abilities from connected services, email and the shell.
	More func(ctx context.Context, p store.Person) ([]*hands.Tool, error)
	// Instructions adds what plugins say, after the owner's own.
	Instructions func() string
	// DropDraft removes an email draft again.
	DropDraft func(ctx context.Context, id string) error
	// Waits are the pauses between quick retries. Later waits grow from Later.
	Waits []time.Duration
	Later time.Duration

	mu      sync.Mutex
	running map[string]context.CancelCauseFunc // by task
	waiting map[string]*wait                   // tasks paused because a service is down
	parked  map[string]bool                    // tasks that need an answer or a teammate
	base    context.Context
	stop    context.CancelFunc
	wg      sync.WaitGroup
	wake    chan struct{}
}

type wait struct {
	until  time.Time
	length time.Duration
	since  time.Time
}

// Reasons a task waits.
const (
	WaitApproval = "approval"
	WaitQuestion = "question"
	WaitTeam     = "team"
)

var errStopped = errors.New("stopped by the owner")

// Start continues unfinished tasks and begins taking new ones.
func (e *Engine) Start() error {
	e.running, e.waiting, e.parked, e.wake = map[string]context.CancelCauseFunc{}, map[string]*wait{}, map[string]bool{}, make(chan struct{}, 1)
	if e.Waits == nil {
		e.Waits = []time.Duration{time.Second, 4 * time.Second}
	}
	if e.Later == 0 {
		e.Later = 2 * time.Minute
	}
	if e.Web == nil {
		e.Web = hands.NewWeb(nil)
	}
	e.base, e.stop = context.WithCancel(context.Background())
	n, err := e.Store.CloseInterrupted(e.base)
	if err != nil {
		return err
	}
	if n > 0 {
		slog.Info("continuing after an interruption", "steps", n)
	}
	e.wg.Add(1)
	go e.schedule()
	return nil
}

// Close stops working. Unfinished tasks continue at the next start.
func (e *Engine) Close() {
	e.stop()
	e.wg.Wait()
}

// Wake makes the engine look for work now.
func (e *Engine) Wake() {
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

func (e *Engine) schedule() {
	defer e.wg.Done()
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-e.base.Done():
			return
		case <-e.wake:
		case <-timer.C:
		}
		e.expire()
		next := e.startReady()
		timer.Reset(next)
	}
}

// expire closes questions nobody answered in time.
func (e *Engine) expire() {
	old, err := e.Store.ExpireApprovals(e.base)
	if err != nil && e.base.Err() == nil {
		slog.Error("could not close old questions", "error", err)
	}
	for _, a := range old {
		e.Live.Publish(a.Person, "approval.closed", map[string]string{"id": a.ID, "answer": "expired"})
		e.unpark(a.TaskID)
	}
}

func (e *Engine) unpark(task string) {
	e.mu.Lock()
	delete(e.parked, task)
	e.mu.Unlock()
	e.Wake()
}

// startReady starts every task that may run and returns when to look again.
func (e *Engine) startReady() time.Duration {
	open, err := e.Store.OpenTasks(e.base)
	if err != nil {
		if e.base.Err() == nil {
			slog.Error("could not read tasks", "error", err)
		}
		return 5 * time.Second
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	next := time.Hour
	busy := map[string]bool{} // chats whose earlier task is still working
	for _, t := range open {
		if e.parked[t.ID] {
			next = min(next, 20*time.Second) // its question may expire
			continue
		}
		if busy[t.ChatID] {
			continue
		}
		busy[t.ChatID] = true
		if e.running[t.ID] != nil {
			continue
		}
		if w := e.waiting[t.ID]; w != nil {
			if left := time.Until(w.until); left > 0 {
				next = min(next, left)
				continue
			}
		}
		if len(e.running) >= atOnce {
			continue // the end of a running task wakes the engine again
		}
		ctx, cancel := context.WithCancelCause(e.base)
		e.running[t.ID] = cancel
		e.wg.Add(1)
		go func() {
			defer e.wg.Done()
			defer func() {
				if x := recover(); x != nil { // one broken task must not stop the others
					slog.Error("a task broke", "task", t.ID, "problem", x)
					e.finish(t, "failed", "internal")
				}
				cancel(nil)
				e.mu.Lock()
				delete(e.running, t.ID)
				e.mu.Unlock()
				e.Wake()
			}()
			e.work(ctx, t)
		}()
	}
	return next
}

// Ask is a new request.
type Ask struct {
	Person string
	Chat   string
	Text   string
	Files  []string
	Job    *store.Job
	Marked bool // the words came from outside, for example a changed web page
}

// Ask saves a request and starts it. If the agent asked a question in this
// chat, the message is the answer to it.
func (e *Engine) Ask(ctx context.Context, a Ask) (store.Task, store.Message, error) {
	s := e.Settings()
	if a.Job == nil {
		if t, step, ok, err := e.openQuestion(ctx, a.Person, a.Chat); err != nil {
			return t, store.Message{}, err
		} else if ok {
			m, err := e.Store.AnswerQuestion(ctx, t, step, a.Text, a.Files, s.Keep.TextDays)
			if err == nil {
				e.Live.Publish(a.Person, "message.added", m)
				e.unpark(t.ID)
				return t, m, nil
			}
			if !errors.Is(err, store.ErrAnswered) {
				return t, m, err
			}
		}
	}
	n := store.NewTask{Person: a.Person, Chat: a.Chat, Text: a.Text, Files: a.Files, SettingsVersion: s.Version, CostLimit: config.Micros(s.Limits.Task), KeepDays: s.Keep.TextDays, Marked: a.Marked}
	if a.Job != nil {
		n.Job, n.Agent, n.CostLimit = a.Job.ID, a.Job.Agent, a.Job.CostLimit
	}
	agent := n.Agent
	if agent == "" {
		if c, err := e.Store.Chat(ctx, a.Person, a.Chat); err == nil {
			agent = c.Agent
		}
	}
	if !a.Marked { // a stranger's words choose no skill
		var err error
		if n.Skill, err = e.named(ctx, a.Person, agent, a.Text); err != nil {
			return store.Task{}, store.Message{}, err
		}
	}
	t, m, err := e.Store.CreateTask(ctx, n)
	if err != nil {
		return t, m, err
	}
	e.Live.Publish(a.Person, "message.added", m)
	e.Live.Publish(a.Person, "task.updated", t)
	e.Wake()
	return t, m, nil
}

func (e *Engine) openQuestion(ctx context.Context, person, chat string) (store.Task, string, bool, error) {
	open, err := e.Store.OpenTasks(ctx)
	if err != nil {
		return store.Task{}, "", false, err
	}
	for _, t := range open {
		if t.Person != person || t.ChatID != chat || t.State != "waiting" || t.Reason != WaitQuestion {
			continue
		}
		steps, err := e.Store.Steps(ctx, t.ID)
		if err != nil {
			return t, "", false, err
		}
		for _, p := range steps {
			if p.Kind == "question" && p.State == "waiting" {
				return t, p.ID, true, nil
			}
		}
	}
	return store.Task{}, "", false, nil
}

// Retry does the same request again as a new task.
func (e *Engine) Retry(ctx context.Context, person, id string) (store.Task, error) {
	t, err := e.Store.Task(ctx, person, id)
	if err != nil {
		return t, err
	}
	_, own, err := e.Store.Conversation(ctx, t)
	if err != nil {
		return t, err
	}
	if own.ID == "" || t.Parent != "" {
		return t, store.ErrNotFound
	}
	ask := Ask{Person: person, Chat: t.ChatID, Text: own.Text, Marked: t.JobID != "" && t.Marked}
	for _, f := range own.Files {
		ask.Files = append(ask.Files, f.ID)
	}
	if t.JobID != "" {
		if j, err := e.Store.Job(ctx, person, t.JobID); err == nil {
			ask.Job = &j
		}
	}
	again, _, err := e.Ask(ctx, ask)
	return again, err
}

// Rerun repeats a finished task to compare. Its actions are never real: they
// answer with what was recorded.
func (e *Engine) Rerun(ctx context.Context, person, id string, with store.Replay) (store.Task, error) {
	t, err := e.Store.Task(ctx, person, id)
	if err != nil {
		return t, err
	}
	if t.State != "finished" || t.ReplayOf != "" || t.Parent != "" {
		return t, store.ErrNotFound
	}
	s := e.Settings()
	if _, ok := s.Models[with.Model]; with.Model != "" && !ok {
		return t, store.ErrNotFound
	}
	_, own, err := e.Store.Conversation(ctx, t)
	if err != nil {
		return t, err
	}
	words := own.Text
	if with.Prompt != "" {
		words = with.Prompt
	}
	if words == "" {
		return t, store.ErrNotFound // its text was deleted
	}
	chat, err := e.Store.CreateChat(ctx, person, t.Agent, "replay", t.ChatID)
	if err != nil {
		return t, err
	}
	var files []string
	for _, f := range own.Files {
		files = append(files, f.ID)
	}
	n, _, err := e.Store.CreateTask(ctx, store.NewTask{Person: person, Agent: t.Agent, Chat: chat.ID, Text: words, Files: files, ReplayOf: t.ID, Replay: jsonOf(with),
		SettingsVersion: s.Version, CostLimit: config.Micros(s.Limits.Task), KeepDays: s.Keep.TextDays})
	if err == nil {
		e.Live.Publish(person, "task.updated", n)
		e.Wake()
	}
	return n, err
}

// Stop ends one task and its team now.
func (e *Engine) Stop(ctx context.Context, person, id string) error {
	t, err := e.Store.Task(ctx, person, id)
	if err != nil {
		return err
	}
	team, err := e.Store.Related(ctx, person, "parent", id, 200)
	if err != nil {
		return err
	}
	for _, x := range append([]store.Task{t}, team...) {
		e.mu.Lock()
		cancel := e.running[x.ID]
		delete(e.waiting, x.ID)
		delete(e.parked, x.ID)
		e.mu.Unlock()
		if _, err := e.Store.FinishTask(ctx, x.ID, "stopped", gate.Stopped); err != nil {
			return err
		}
		if cancel != nil {
			cancel(errStopped)
		}
		e.publish(x)
	}
	e.Wake()
	return nil
}

// StopAll ends every unfinished task of a person and returns how many there were.
func (e *Engine) StopAll(ctx context.Context, person string) (int, error) {
	open, err := e.Store.OpenTasks(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	// Newest first, so that ending one task does not start the next.
	for i := len(open) - 1; i >= 0; i-- {
		if open[i].Person != person {
			continue
		}
		if err := e.Stop(ctx, person, open[i].ID); err != nil {
			return n, err
		}
		if open[i].Parent == "" {
			n++
		}
	}
	return n, nil
}

// NextTry returns when a waiting task will try again.
func (e *Engine) NextTry(id string) (time.Time, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if w := e.waiting[id]; w != nil {
		return w.until, true
	}
	return time.Time{}, false
}

func (e *Engine) publish(t store.Task) {
	if x, err := e.Store.Task(context.Background(), t.Person, t.ID); err == nil {
		e.Live.Publish(t.Person, "task.updated", x)
	}
}

// publishStep tells open pages what a task is doing now.
func (e *Engine) publishStep(t store.Task, name, state, place string) {
	root := t.ID
	if t.Parent != "" {
		root = t.Parent
	}
	e.Live.Publish(t.Person, "step.updated", map[string]string{"task_id": root, "chat_id": t.ChatID, "name": name, "state": state, "destination": place})
}

func (e *Engine) finish(t store.Task, outcome, reason string) {
	ctx := context.WithoutCancel(e.base)
	ended, err := e.Store.FinishTask(ctx, t.ID, outcome, reason)
	if err != nil {
		slog.Error("could not finish a task", "task", t.ID, "error", err)
	}
	if ended && reason != "" && reason != gate.Stopped {
		// The page shows why a task ended. A chat app needs a message.
		if c, err := e.Store.Chat(ctx, t.Person, t.ChatID); err == nil && c.Channel != "web" && c.Channel != "team" && c.Channel != "replay" {
			s := e.Settings()
			lang := s.Helper.Language
			if p, err := e.Store.Person(ctx, t.Person); err == nil && p.Language != "" {
				lang = p.Language
			}
			say := strings.TrimSpace(text.Get(lang, "reason."+reason, nil) + " " + text.Get(lang, "reason."+reason+".next", nil))
			if m, err := e.Store.AddNote(ctx, t.Person, t.ChatID, t.ID, say, s.Keep.TextDays); err == nil {
				e.Live.Publish(t.Person, "message.added", m)
			}
		}
	}
	e.ended(t)
}

// ended tidies up after a task and tells the task that waits for it.
func (e *Engine) ended(t store.Task) {
	e.mu.Lock()
	delete(e.waiting, t.ID)
	delete(e.parked, t.ID)
	e.mu.Unlock()
	e.publish(t)
	if t.Parent != "" {
		e.unpark(t.Parent)
	}
}

// park makes a task wait for an answer. It uses no place while it waits.
func (e *Engine) park(ctx context.Context, t store.Task, reason string) {
	e.mu.Lock()
	e.parked[t.ID] = true
	e.mu.Unlock()
	if _, err := e.Store.SetWaiting(ctx, t.ID, reason); err != nil {
		slog.Error("could not pause a task", "task", t.ID, "error", err)
	}
	e.publish(t)
	// The answer may have come while the task was being parked.
	if ready, err := e.answered(ctx, t, reason); err == nil && ready {
		e.unpark(t.ID)
	}
}

func (e *Engine) answered(ctx context.Context, t store.Task, reason string) (bool, error) {
	steps, err := e.Store.Steps(ctx, t.ID)
	if err != nil {
		return false, err
	}
	for _, p := range steps {
		if p.State != "waiting" {
			continue
		}
		switch reason {
		case WaitApproval:
			list, err := e.Store.StepApprovals(ctx, p.ID)
			return err == nil && len(list) > 0 && list[0].Answer != "", err
		case WaitQuestion:
			return false, nil
		case WaitTeam:
			team, err := e.Store.Related(ctx, t.Person, "parent", t.ID, 200)
			if err != nil {
				return false, err
			}
			for _, x := range team {
				if x.ParentStep == p.ID && x.State != "finished" {
					return false, nil
				}
			}
		}
	}
	return true, nil
}

// work runs one task until it is finished or has to wait.
func (e *Engine) work(ctx context.Context, t store.Task) {
	ok, err := e.Store.SetWorking(ctx, t.ID)
	if err != nil || !ok {
		return
	}
	e.publish(t)
	r, reason, err := e.prepare(ctx, t)
	if err != nil {
		if ctx.Err() == nil {
			slog.Error("could not prepare a task", "task", t.ID, "error", err)
			e.finish(t, "failed", "internal")
		}
		return
	}
	if reason != "" {
		e.finish(t, "failed", reason)
		return
	}
	for ctx.Err() == nil {
		steps, err := e.Store.Steps(ctx, t.ID)
		if err == nil {
			var next verdict
			if next, err = e.act(ctx, r, steps); err == nil && next == goOn {
				next, err = e.think(ctx, r)
			}
			if err == nil && next == endNow {
				return
			}
		}
		if err != nil && ctx.Err() == nil {
			slog.Error("a task could not go on", "task", t.ID, "error", err)
			e.finish(t, "failed", "internal")
			return
		}
	}
}

// think asks the model what to do next, trying again when a service is down.
func (e *Engine) think(ctx context.Context, r *run) (verdict, error) {
	for _, name := range r.models {
		for try := 0; ; try++ {
			again, next, err := e.turn(ctx, r, name)
			if err != nil || !again {
				return next, err
			}
			if try >= len(e.Waits) {
				break
			}
			select {
			case <-ctx.Done():
				return endNow, nil
			case <-time.After(e.Waits[try]):
			}
		}
	}
	// Every quick try failed. Wait and try later, without changing company.
	t := r.task
	e.mu.Lock()
	w := e.waiting[t.ID]
	if w == nil {
		w = &wait{length: e.Later, since: time.Now()}
		e.waiting[t.ID] = w
	} else {
		w.length = min(w.length*2, 30*time.Minute)
	}
	w.until = time.Now().Add(w.length)
	tooLong := time.Since(w.since) > 24*time.Hour
	e.mu.Unlock()
	if tooLong {
		e.finish(t, "failed", brain.Unavailable)
		return endNow, nil
	}
	if _, err := e.Store.SetWaiting(ctx, t.ID, brain.Unavailable); err != nil {
		return endNow, err
	}
	e.publish(t)
	return endNow, nil
}
