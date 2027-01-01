// Package app joins all parts of Cairn into one running program.
package app

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"cairn/internal/backup"
	"cairn/internal/brain"
	"cairn/internal/channels"
	"cairn/internal/config"
	"cairn/internal/engine"
	"cairn/internal/gate"
	"cairn/internal/hands"
	"cairn/internal/jobs"
	"cairn/internal/live"
	"cairn/internal/plugins"
	"cairn/internal/secrets"
	"cairn/internal/store"
	"cairn/internal/text"
	"cairn/internal/traces"
	"cairn/internal/update"
)

// Options say where things are. Tests replace the outside world here.
type Options struct {
	Settings string // folder
	Data     string // folder
	Scope    string // keeps the keys of several installations apart
	Version  string
	Addr     string // where the page answers
	Keys     secrets.Store
	NewBrain func(config.Model) (brain.Brain, error)
	Web      *hands.Web
	Waits    []time.Duration
	Later    time.Duration
	Telegram string // Telegram's address
	Every    time.Duration
	Mail     bool // allow a mail server without encryption
	// Trial starts nothing that reaches out or acts. Used to try an update.
	Trial bool
	Now   func() time.Time
}

// App is a running Cairn.
type App struct {
	Options
	Config   *config.Manager
	Store    *store.Store
	Live     *live.Hub
	Engine   *engine.Engine
	Jobs     *jobs.Runner
	Services *hands.Services
	Plugins  *plugins.Manager
	Mail     *hands.Mail
	Telegram *channels.Telegram
	Email    *channels.Email
	Backups  *backup.Keeper
	Traces   *traces.Sender
	Owner    store.Person

	mu      sync.Mutex
	working bool
	stop    context.CancelFunc
	wg      sync.WaitGroup
}

// Open prepares everything without starting work.
func Open(o Options) (*App, error) {
	if o.Now == nil {
		o.Now = time.Now
	}
	a := &App{Options: o, Live: live.New()}
	var err error
	if a.Config, err = config.Open(o.Settings); err != nil {
		return nil, err
	}
	if a.Keys == nil {
		if a.Keys, err = secrets.Open(o.Settings, o.Scope); err != nil {
			return nil, err
		}
	}
	place := filepath.Join(o.Data, "cairn.db")
	if k := a.Config.Current().Database.Key; k != "" {
		if place, err = a.Keys.Get(k); err != nil {
			return nil, errors.New("the database address is not in the key store under the name " + k)
		}
	}
	if a.Store, err = store.Open(place); err != nil {
		return nil, err
	}
	if a.Owner, err = a.Store.Owner(context.Background()); err != nil {
		a.Store.Close()
		return nil, err
	}
	current := a.Config.Current
	a.Config.OnChange(func(s *config.Settings) {
		if err := a.Store.Record(context.Background(), store.Event{Person: a.Owner.ID, Name: "settings.changed", Facts: map[string]any{"version": s.Version, "hash": s.Hash}}); err != nil {
			slog.Error("could not record a settings change", "error", err)
		}
		a.Live.Publish("", "settings.changed", map[string]string{"version": s.Hash})
		a.Engine.Wake()
	})
	if a.Web == nil {
		a.Web = hands.NewWeb(nil)
	}
	if a.NewBrain == nil {
		a.NewBrain = func(m config.Model) (brain.Brain, error) { return brain.New(m, a.Keys) }
	}
	a.Mail = &hands.Mail{Settings: current, Keys: a.Keys, Plain: o.Mail}
	a.Services = &hands.Services{Store: a.Store, Keys: a.Keys, Version: o.Version, Return: "http://" + o.Addr + "/api/v1/oauth/return",
		Changed: func(person string, c store.Connection, names []string) {
			a.Live.Publish(person, "connections.changed", map[string]any{"connection": c.Name, "changed": names})
		},
		Asked: func(person string, q hands.Question) { a.Live.Publish(person, "service.asked", q) }}
	a.Plugins = &plugins.Manager{Store: a.Store, Services: a.Services}
	a.Engine = &engine.Engine{Store: a.Store, Settings: current, Live: a.Live, Gate: &gate.Gate{Store: a.Store, Settings: current}, Keys: a.Keys, Web: a.Web,
		Undo: hands.Undo{Folder: filepath.Join(o.Data, "undo")}, NewBrain: func(m config.Model) (brain.Brain, error) { return a.NewBrain(m) }, Waits: o.Waits, Later: o.Later,
		More: a.more, Instructions: a.Plugins.Instructions, DropDraft: a.Mail.DropDraft}
	a.Jobs = &jobs.Runner{Store: a.Store, Settings: current, Live: a.Live, Web: a.Web, Wake: a.Engine.Wake, Now: o.Now}
	a.Telegram = &channels.Telegram{Store: a.Store, Settings: current, Keys: a.Keys, Engine: a.Engine, Live: a.Live, Base: o.Telegram, Every: o.Every}
	a.Email = &channels.Email{Store: a.Store, Settings: current, Mail: a.Mail, Engine: a.Engine, Every: o.Every}
	a.Backups = &backup.Keeper{Store: a.Store, Settings: o.Settings, Folder: filepath.Join(o.Data, "backups"), Version: o.Version}
	a.Traces = &traces.Sender{Store: a.Store, Settings: current, Live: a.Live}
	return a, nil
}

// more returns the abilities that depend on what is set up.
func (a *App) more(ctx context.Context, p store.Person) ([]*hands.Tool, error) {
	out, err := a.Services.Tools(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	// The mail account and the shell belong to the owner alone.
	if p.Role == "owner" {
		out = append(out, a.Mail.Tools()...)
		out = append(out, hands.ShellTools(a.Config.Current().Safety.Shell)...)
	}
	return out, nil
}

// Start begins working.
func (a *App) Start() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.working || a.Trial {
		return nil
	}
	if err := a.Engine.Start(); err != nil {
		return err
	}
	a.Jobs.Start()
	a.Telegram.Start()
	a.Email.Start()
	a.Traces.Start()
	ctx, stop := context.WithCancel(context.Background())
	a.stop, a.working = stop, true
	a.wg.Add(1)
	go func() { defer a.wg.Done(); a.housekeeping(ctx) }()
	return nil
}

// Pause stops all work. Unfinished tasks continue at the next Start.
func (a *App) Pause() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.working {
		return
	}
	a.stop()
	a.Jobs.Close()
	a.Telegram.Close()
	a.Email.Close()
	a.Engine.Close()
	a.Traces.Close()
	a.Services.Close("")
	a.wg.Wait()
	a.working = false
}

// Close stops all work and closes the data.
func (a *App) Close() {
	a.Pause()
	a.Services.Close("")
	_ = a.Store.Close()
}

// Restore replaces everything with a copy, after making one of the present state.
func (a *App) Restore(ctx context.Context, path string) error {
	a.Pause()
	defer func() {
		if err := a.Start(); err != nil {
			slog.Error("could not start again", "error", err)
		}
	}()
	if _, err := a.Backups.Make(ctx, a.Owner.ID); err != nil {
		return err
	}
	if err := a.Backups.Restore(ctx, path); err != nil {
		return err
	}
	owner, err := a.Store.Owner(ctx)
	if err != nil {
		return err
	}
	a.Owner = owner
	if err := a.Config.Reload(); err != nil {
		return err
	}
	return a.Store.Record(ctx, store.Event{Person: owner.ID, Name: "backup.restored"})
}

// Updater returns what finds and installs new versions.
func (a *App) Updater() *update.Updater {
	s := a.Config.Current()
	return &update.Updater{URL: s.Updates.URL, PublicKey: s.Updates.PublicKey, Version: a.Version, Program: update.Self(), Copy: func(ctx context.Context, folder string) error {
		info, err := a.Backups.Make(ctx, a.Owner.ID)
		if err != nil {
			return err
		}
		db, err := store.Open(filepath.Join(folder, "cairn.db"))
		if err != nil {
			return err
		}
		defer db.Close()
		k := &backup.Keeper{Store: db, Settings: folder}
		return k.Restore(ctx, filepath.Join(a.Backups.Folder, info.Name))
	}}
}

// housekeeping deletes what is old, makes the daily copy and closes idle connections.
func (a *App) housekeeping(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	hour := time.Time{}
	for {
		if time.Since(hour) > time.Hour {
			hour = time.Now()
			a.hourly(ctx)
		}
		a.Services.Rest(5 * time.Minute)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (a *App) hourly(ctx context.Context) {
	report := func(what string, err error) {
		if err != nil && ctx.Err() == nil {
			slog.Error(what, "error", err)
		}
	}
	s := a.Config.Current()
	report("could not note the time", a.Store.Mark(ctx, "clock.last", strconv.FormatInt(time.Now().UnixMilli(), 10)))
	if day, _ := a.Store.Marked(ctx, "history.checked"); day != s.Day() {
		line, err := a.Store.VerifyHistory(ctx)
		report("could not check the history", err)
		if err == nil {
			problem := ""
			if line > 0 {
				problem = strconv.FormatInt(line, 10)
			}
			report("could not note the history check", errors.Join(a.Store.Mark(ctx, "history.problem", problem), a.Store.Mark(ctx, "history.checked", s.Day())))
		}
	}
	_, err := a.Store.EraseExpired(ctx)
	report("could not delete old text", err)
	old, err := a.Store.OldUndo(ctx, time.Now().AddDate(0, 0, -30).UnixMilli())
	report("could not list old copies", err)
	for _, k := range old {
		a.Engine.Undo.Drop(k)
	}
	list, err := a.Backups.List()
	report("could not list backups", err)
	if err == nil && (len(list) == 0 || time.Since(time.UnixMilli(list[0].MadeAt)) > 24*time.Hour) {
		_, err := a.Backups.Make(ctx, a.Owner.ID)
		report("could not make a backup", err)
		problem := ""
		if err != nil {
			problem = "backup_failed"
		}
		report("could not note the backup", a.Store.Mark(ctx, "backup.problem", problem))
	}
	report("could not remove old backups", a.Backups.Tidy(s.Keep.Backups))
	report("could not check the disk", a.disk(ctx, int64(s.Keep.DiskGB)<<30))
}

// Used returns how many bytes a folder holds.
func Used(folder string) int64 {
	var n int64
	_ = filepath.WalkDir(folder, func(_ string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if i, err := d.Info(); err == nil {
				n += i.Size()
			}
		}
		return nil
	})
	return n
}

// disk makes room when Cairn's data grows past its limit: first extra backups,
// then the oldest text. It never deletes the last backup or the history.
func (a *App) disk(ctx context.Context, most int64) error {
	if Used(a.Data) <= most {
		return nil
	}
	if err := a.Backups.Tidy(1); err != nil {
		return err
	}
	gone := int64(0)
	for days := a.Config.Current().Keep.TextDays / 2; Used(a.Data) > most && days >= 1; days /= 2 {
		n, err := a.Store.EraseOlder(ctx, time.Now().AddDate(0, 0, -days).UnixMilli())
		if err != nil {
			return err
		}
		gone += n
	}
	mark := time.Now().Format("2006-01-02")
	if had, _ := a.Store.Marked(ctx, "disk.told"); gone > 0 && had != mark {
		a.Live.Publish(a.Owner.ID, "note", map[string]string{"text": text.Get(a.Config.Current().Helper.Language, "note.disk", nil)})
		return a.Store.Mark(ctx, "disk.told", mark)
	}
	return nil
}
