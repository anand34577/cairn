package jobs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"strings"
	"sync"
	"time"

	"cairn/internal/config"
	"cairn/internal/hands"
	"cairn/internal/live"
	"cairn/internal/store"
	"cairn/internal/text"
)

// Late is how long after its time a job counts as missed.
const Late = 5 * time.Minute

// Runner starts jobs when they are due.
type Runner struct {
	Store    *store.Store
	Settings func() *config.Settings
	Live     *live.Hub
	Web      *hands.Web
	// Wake tells the engine that there is new work.
	Wake func()
	// Now can be replaced by tests.
	Now func() time.Time

	wake chan struct{}
	stop context.CancelFunc
	wg   sync.WaitGroup
}

// Start begins watching the clock.
func (r *Runner) Start() {
	if r.Now == nil {
		r.Now = time.Now
	}
	ctx, stop := context.WithCancel(context.Background())
	r.stop, r.wake = stop, make(chan struct{}, 1)
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		for ctx.Err() == nil {
			next := r.Round(ctx)
			// Look at the clock at least every minute: the computer may sleep,
			// and its clock may be set. Looking costs nothing.
			wait := time.Minute
			if !next.IsZero() {
				wait = min(wait, max(next.Sub(r.Now()), 50*time.Millisecond))
			}
			select {
			case <-ctx.Done():
			case <-r.wake:
			case <-time.After(wait):
			}
		}
	}()
}

// Close stops starting jobs.
func (r *Runner) Close() {
	r.stop()
	r.wg.Wait()
}

// Changed makes the runner look at the jobs again.
func (r *Runner) Changed() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// Round starts everything that is due and returns the next due time.
func (r *Runner) Round(ctx context.Context) time.Time {
	due, next, err := r.Store.DueJobs(ctx, r.Now().UnixMilli())
	if err != nil {
		if ctx.Err() == nil {
			slog.Error("could not read jobs", "error", err)
		}
		return time.Time{}
	}
	for _, j := range due {
		if err := r.one(ctx, j, false); err != nil && ctx.Err() == nil {
			slog.Error("could not start a job", "job", j.ID, "error", err)
		}
	}
	if next == 0 {
		return time.Time{}
	}
	return time.UnixMilli(next)
}

// Run starts a job now, whatever its time rule says.
func (r *Runner) Run(ctx context.Context, person, id string) error {
	j, err := r.Store.Job(ctx, person, id)
	if err != nil {
		return err
	}
	return r.one(ctx, j, true)
}

func (r *Runner) one(ctx context.Context, j store.Job, asked bool) error {
	now := r.Now()
	p, err := r.Store.Person(ctx, j.Person)
	if err != nil {
		return err
	}
	s := r.Settings().For(p.Language, p.TimeZone)
	planned := time.UnixMilli(j.NextRun)
	late := !asked && now.Sub(planned) > Late
	if !asked {
		next, err := Next(j.Rule, now, s.Zone())
		if err != nil {
			j.LastProblem, j.NextRun = "job_rule", now.AddDate(0, 0, 1).UnixMilli()
			return r.Store.RanJob(ctx, j, "", nil)
		}
		j.NextRun = next.UnixMilli()
	}
	j.LastRun = now.UnixMilli()
	tell := func(key string) {
		say := text.Get(s.Helper.Language, key, map[string]any{"name": j.Name, "time": planned.In(s.Zone()).Format("2006-01-02 15:04")})
		if m, err := r.Store.AddNote(ctx, j.Person, j.Chat, "", say, s.Keep.TextDays); err == nil {
			r.Live.Publish(j.Person, "message.added", m)
		}
	}
	defer r.Live.Publish(j.Person, "jobs.changed", nil)
	if late && j.IfMissed == "skip" {
		if err := r.Store.RanJob(ctx, j, "job.missed", map[string]any{"planned": planned.UnixMilli()}); err != nil {
			return err
		}
		tell("note.job_skipped")
		return nil
	}
	open, err := r.Store.OpenTasks(ctx)
	if err != nil {
		return err
	}
	for _, t := range open {
		if t.JobID == j.ID {
			j.LastProblem = "still_running" // the earlier run waits for an answer or is slow
			return r.Store.RanJob(ctx, j, "", nil)
		}
	}
	words := j.Ask
	var files []string
	if j.Watch != "" {
		seen, err := r.look(ctx, s, j)
		if err != nil {
			first := j.LastProblem != "watch_problem"
			j.LastProblem = "watch_problem"
			if err := r.Store.RanJob(ctx, j, "", nil); err != nil {
				return err
			}
			if first {
				tell("note.watch_problem")
			}
			return nil
		}
		h := sha256.Sum256([]byte(seen))
		hash := hex.EncodeToString(h[:])
		before := j.LastHash
		if j.LastHash = hash; before == hash || (before == "" && !asked) {
			j.LastProblem = ""
			return r.Store.RanJob(ctx, j, "", nil) // nothing new, so no model is called
		}
		f, err := r.Store.SaveFile(ctx, j.Person, "watched.txt", "text/plain", "outside", []byte("Address: "+j.Watch+"\n\n"+seen), s.Keep.TextDays)
		if err != nil {
			return err
		}
		files = []string{f.ID}
	}
	limit := j.CostLimit
	if limit == 0 {
		limit = config.Micros(s.Limits.Task)
	}
	t, m, err := r.Store.StartJob(ctx, j, store.NewTask{Person: j.Person, Agent: j.Agent, Chat: j.Chat, Job: j.ID, Text: words, Files: files, SettingsVersion: s.Version, CostLimit: limit, KeepDays: s.Keep.TextDays}, late)
	if err != nil {
		return err
	}
	if late {
		tell("note.job_late")
	}
	r.Live.Publish(j.Person, "message.added", m)
	r.Live.Publish(j.Person, "task.updated", t)
	r.Wake()
	return nil
}

// look fetches the watched thing with plain code and returns the chosen part.
func (r *Runner) look(ctx context.Context, s *config.Settings, j store.Job) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	words := ""
	if IsAddress(j.Watch) {
		f, err := r.Web.Get(ctx, s, j.Watch, nil, 10<<20)
		if err != nil {
			return "", err
		}
		if f.Status != 200 {
			return "", errStatus
		}
		if _, words, err = hands.PageText(f); err != nil {
			return "", err
		}
	} else {
		folders, err := r.Store.Folders(ctx, j.Person)
		if err != nil {
			return "", err
		}
		b, name, bad := (&hands.Env{Folders: folders}).ReadFile(j.Watch)
		if bad != nil {
			return "", errStatus
		}
		if words, err = hands.TextOf(name, b); err != nil {
			return "", err
		}
	}
	if part := strings.ToLower(strings.TrimSpace(j.WatchPart)); part != "" {
		var kept []string
		for _, line := range strings.Split(words, "\n") {
			if strings.Contains(strings.ToLower(line), part) {
				kept = append(kept, line)
			}
		}
		words = strings.Join(kept, "\n")
	}
	if len(words) > 100_000 {
		words = strings.ToValidUTF8(words[:100_000], "")
	}
	return words, nil
}

type problem string

func (p problem) Error() string { return string(p) }

const errStatus = problem("the page or file did not open")
