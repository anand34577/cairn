package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"cairn/internal/app"
	"cairn/internal/config"
	"cairn/internal/secrets"
	"cairn/internal/store"
	"cairn/internal/update"
)

type (
	sayer    = func(data any, words string)
	reporter = func(error) int
)

// more runs the commands that work with a running Cairn or with its data.
func more(args []string, say sayer, problem reporter) (int, bool) {
	ctx := context.Background()
	switch name, rest := args[0], args[1:]; name {
	case "run":
		if len(rest) == 0 {
			return wrongUse, false
		}
		return ask(ctx, strings.Join(rest, " "), say, problem), true
	case "replay":
		return replay(ctx, rest, say, problem), true
	case "backup":
		if len(rest) > 1 {
			return wrongUse, false
		}
		return backupTo(ctx, rest, say, problem), true
	case "restore":
		if len(rest) != 1 {
			return wrongUse, false
		}
		return restoreFrom(ctx, rest[0], say, problem), true
	case "history":
		db, _, err := openStore()
		if err != nil {
			return problem(err), true
		}
		defer db.Close()
		if len(rest) == 1 && rest[0] == "check" {
			n, err := db.VerifyHistory(ctx)
			if err == nil && n > 0 {
				err = fmt.Errorf("line %d of the history was changed", n)
			}
			if err != nil {
				return problem(err), true
			}
			say(map[string]bool{"ok": true}, "Every line of the history matches.")
			return okay, true
		}
		if len(rest) > 0 {
			return wrongUse, false
		}
		out := bufio.NewWriter(os.Stdout)
		e := json.NewEncoder(out)
		err = db.EachLine(ctx, func(l store.Line) error { return e.Encode(l) })
		if err = errors.Join(err, out.Flush()); err != nil {
			return problem(err), true
		}
		return okay, true
	case "database":
		if len(rest) != 1 || (rest[0] != "postgres" && rest[0] != "sqlite") {
			return wrongUse, false
		}
		if err := moveData(ctx, rest[0], os.Stdin); err != nil {
			return problem(err), true
		}
		say(map[string]string{"database": rest[0]}, "The data was moved and compared. The old data was left where it was.")
		return okay, true
	case "update":
		return updateNow(ctx, rest, say, problem), true
	case "demo":
		return demo(problem), true
	}
	return wrongUse, false
}

// ---- Talking to the running program ----

type client struct{ base, key string }

func connect() (*client, func(), error) {
	db, s, err := openStore()
	if err != nil {
		return nil, nil, err
	}
	defer db.Close()
	addr := s.Channels.Web.Listen
	if !alreadyRunning(addr) {
		return nil, nil, errors.New("Cairn is not running. Start it first with: cairn serve")
	}
	ctx := context.Background()
	owner, err := db.Owner(ctx)
	if err != nil {
		return nil, nil, err
	}
	link, err := db.NewSignInLink(ctx, owner.ID)
	if err != nil {
		return nil, nil, err
	}
	key, err := db.SignIn(ctx, link, "cairn command")
	if err != nil {
		return nil, nil, err
	}
	c := &client{"http://" + addr + "/api/v1", key}
	return c, func() { _ = c.call("DELETE", "/session", nil, nil) }, nil
}

func (c *client) call(method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	r, err := http.NewRequest(method, c.base+path, body)
	if err != nil {
		return err
	}
	r.Header.Set("Authorization", "Bearer "+c.key)
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		var e struct{ Message, Next, Details string }
		_ = json.NewDecoder(res.Body).Decode(&e)
		return errors.New(strings.TrimSpace(e.Message + " " + e.Next + " " + e.Details))
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(res.Body).Decode(out)
}

type taskStory struct {
	Task     store.Task      `json:"task"`
	Messages []store.Message `json:"messages"`
}

func (c *client) wait(id string) (taskStory, error) {
	for {
		var x taskStory
		if err := c.call("GET", "/tasks/"+id, nil, &x); err != nil {
			return x, err
		}
		if x.Task.State == "finished" || (x.Task.State == "waiting" && (x.Task.Reason == "approval" || x.Task.Reason == "question")) {
			return x, nil
		}
		time.Sleep(300 * time.Millisecond)
	}
}

func (c *client) show(x taskStory, say sayer) int {
	words, code := store.LastWords(x.Messages), okay
	switch {
	case x.Task.State == "waiting":
		words, code = strings.TrimSpace(words+"\n\nThis task waits for you. Open the page, or answer on your phone."), needsYou
	case x.Task.Outcome != "done":
		code = failed
		words = strings.TrimSpace(words + "\n\nIt did not finish: " + x.Task.Reason)
	}
	say(map[string]any{"task": x.Task, "answer": words}, words)
	return code
}

func ask(_ context.Context, words string, say sayer, problem reporter) int {
	c, end, err := connect()
	if err != nil {
		return problem(err)
	}
	defer end()
	var chat struct{ ID string }
	var sent struct{ Task store.Task }
	if err := c.call("POST", "/chats", map[string]string{}, &chat); err != nil {
		return problem(err)
	}
	if err := c.call("POST", "/chats/"+chat.ID+"/messages", map[string]string{"text": words}, &sent); err != nil {
		return problem(err)
	}
	x, err := c.wait(sent.Task.ID)
	if err != nil {
		return problem(err)
	}
	return c.show(x, say)
}

func replay(_ context.Context, args []string, say sayer, problem reporter) int {
	if len(args) == 0 {
		return wrongUse
	}
	f := flag.NewFlagSet("replay", flag.ContinueOnError)
	model := f.String("model", "", "another model")
	prompt := f.String("instructions", "", "other instructions")
	if f.Parse(args[1:]) != nil {
		return wrongUse
	}
	c, end, err := connect()
	if err != nil {
		return problem(err)
	}
	defer end()
	var t store.Task
	if err := c.call("POST", "/tasks/"+args[0]+"/again", store.Replay{Prompt: *prompt, Model: *model}, &t); err != nil {
		return problem(err)
	}
	x, err := c.wait(t.ID)
	if err != nil {
		return problem(err)
	}
	return c.show(x, say)
}

// ---- Data ----

func openQuiet() (*app.App, error) {
	o := folders().options()
	o.Trial = true
	return app.Open(o)
}

func backupTo(ctx context.Context, args []string, say sayer, problem reporter) int {
	a, err := openQuiet()
	if err != nil {
		return problem(err)
	}
	defer a.Close()
	info, err := a.Backups.Make(ctx, a.Owner.ID)
	if err != nil {
		return problem(err)
	}
	path := filepath.Join(a.Backups.Folder, info.Name)
	if len(args) == 1 {
		if err := copyFile(path, args[0]); err != nil {
			return problem(err)
		}
		path = args[0]
	}
	say(map[string]any{"file": path, "size": info.Size}, path+"\n\nThis copy was restored and compared. Keys are not in it: enter them again on another computer.")
	return okay
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

func restoreFrom(ctx context.Context, path string, say sayer, problem reporter) int {
	a, err := openQuiet()
	if err != nil {
		return problem(err)
	}
	defer a.Close()
	if alreadyRunning(a.Config.Current().Channels.Web.Listen) {
		return problem(errors.New("Cairn is running. Stop it first, or restore from the page"))
	}
	if err := a.Restore(ctx, path); err != nil {
		return problem(err)
	}
	say(map[string]bool{"ok": true}, "Everything was restored. A copy of what was here before is in "+a.Backups.Folder)
	return okay
}

const databaseKey = "database-address"

// moveData copies everything to the other kind of database, compares both, and
// only then changes the setting.
func moveData(ctx context.Context, to string, input io.Reader) error {
	f := folders()
	m, err := config.Open(f.settings)
	if err != nil {
		return err
	}
	if alreadyRunning(m.Current().Channels.Web.Listen) {
		return errors.New("Cairn is running. Stop it first")
	}
	from, _, err := openStore()
	if err != nil {
		return err
	}
	defer from.Close()
	if from.OnServer() == (to == "postgres") {
		return errors.New("the data is already there")
	}
	keys, err := secrets.Open(f.settings, f.scope)
	if err != nil {
		return err
	}
	place := filepath.Join(f.data, "cairn.db")
	if to == "postgres" {
		fmt.Fprintln(os.Stderr, "Paste the address, such as postgres://user:password@host/database, and press Enter:")
		line, err := bufio.NewReader(input).ReadString('\n')
		if place = strings.TrimSpace(line); place == "" {
			return errors.Join(errors.New("no address was given"), err)
		}
		if !strings.HasPrefix(place, "postgres://") && !strings.HasPrefix(place, "postgresql://") {
			return errors.New("the address must start with postgres://")
		}
	} else if _, err := os.Stat(place); err == nil {
		// Keep the older file: nothing is thrown away.
		if err := os.Rename(place, place+"."+time.Now().Format("20060102-150405")); err != nil {
			return err
		}
	}
	target, err := store.Open(place)
	if err != nil {
		return err
	}
	defer target.Close()
	if people, err := target.People(ctx); err != nil {
		return err
	} else if len(people) > 0 {
		return errors.New("that database already holds a Cairn. Use an empty one")
	}
	var first, second bytes.Buffer
	if err := from.Dump(ctx, &first); err != nil {
		return err
	}
	if err := target.Load(ctx, bytes.NewReader(first.Bytes())); err != nil {
		return err
	}
	if err := target.Dump(ctx, &second); err != nil {
		return err
	}
	if !bytes.Equal(first.Bytes(), second.Bytes()) {
		return errors.New("the copy is different, so nothing was changed")
	}
	if to == "sqlite" {
		return m.Apply(config.Change{Set: map[string]any{"database.key": ""}})
	}
	if err := keys.Set(databaseKey, place); err != nil {
		return err
	}
	return m.Apply(config.Change{Set: map[string]any{"database.key": databaseKey}})
}

// ---- Updates ----

func updateNow(ctx context.Context, args []string, say sayer, problem reporter) int {
	if len(args) == 1 && args[0] == "back" {
		if err := update.Back(update.Self()); err != nil {
			return problem(err)
		}
		say(map[string]bool{"ok": true}, "The earlier version is back. Start Cairn again.")
		return okay
	}
	if len(args) > 0 {
		return wrongUse
	}
	a, err := openQuiet()
	if err != nil {
		return problem(err)
	}
	defer a.Close()
	u := a.Updater()
	r, err := u.Look(ctx)
	if errors.Is(err, update.ErrNone) {
		say(map[string]string{"version": version}, "This is the newest version.")
		return okay
	}
	if errors.Is(err, update.ErrOff) {
		return problem(errors.New("no update address is set. See updates.url and updates.public_key in the settings file"))
	}
	if err == nil {
		err = u.Install(ctx, r)
	}
	if err != nil {
		return problem(err)
	}
	say(map[string]string{"version": r.Version}, "Version "+r.Version+" is installed. Start Cairn again.")
	return okay
}

// startUpdated starts the program that was just installed. If it does not
// answer, the earlier program and its data come back.
func startUpdated(db, addr string) error {
	self := update.Self()
	kept := db + ".before-update"
	hasFile := false
	if _, err := os.Stat(db); err == nil {
		_ = os.Remove(kept)
		if err := copyFile(db, kept); err != nil {
			return err
		}
		hasFile = true
	}
	start := func() *exec.Cmd {
		c := exec.Command(self, "serve")
		c.Stdout, c.Stderr = os.Stdout, os.Stderr
		return c
	}
	next, err := versionOf(self)
	if err == nil {
		err = update.Healthy(context.Background(), start(), addr, next, os.Environ(), false)
	}
	if err == nil {
		return nil
	}
	if backErr := update.Back(self); backErr != nil {
		return errors.Join(err, backErr)
	}
	if hasFile {
		_, _ = os.Remove(db+"-wal"), os.Remove(db+"-shm")
		if copyErr := errors.Join(os.Remove(db), os.Rename(kept, db)); copyErr != nil {
			return errors.Join(err, copyErr)
		}
	}
	return errors.Join(fmt.Errorf("the new version did not work, so the earlier one is back: %w", err), start().Start())
}

func versionOf(program string) (string, error) {
	b, err := exec.Command(program, "version", "--json").Output()
	if err != nil {
		return "", err
	}
	var v struct{ Version string }
	return v.Version, json.Unmarshal(b, &v)
}

// ---- Demo ----

// demo starts a separate Cairn with invented accounts and made-up replies. It
// is deleted when it stops.
func demo(problem reporter) int {
	dir, err := os.MkdirTemp("", "cairn-demo-*")
	if err != nil {
		return problem(err)
	}
	defer os.RemoveAll(dir)
	home, files := filepath.Join(dir, "home"), filepath.Join(dir, "Sample accounts")
	if err := app.Demo(home, files, version); err != nil {
		return problem(err)
	}
	_ = os.Setenv("CAIRN_HOME", home)
	fmt.Println("This is a demo with invented accounts. Everything in it is deleted when you stop it.")
	if err := serve(os.Getenv("CAIRN_NO_BROWSER") == ""); err != nil {
		return problem(err)
	}
	return okay
}
