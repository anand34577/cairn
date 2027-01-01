package acceptance

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"cairn/internal/brain"
	"cairn/internal/brain/prices"
	"cairn/internal/config"
	"cairn/internal/gate"
	"cairn/internal/store"
)

const priced = `
models:
  main: { type: practice, model: test, price: { input: 20, output: 20 } }
use: { tasks: main }
`

// AT-11: no limit is ever crossed, including with four tasks at once and
// after a crash. Unknown prices are shown as unknown.
func TestAT11_LimitsAtOnce(t *testing.T) {
	t.Parallel()
	k := newKit(t, priced+"limits: { month: 2.40, task: 0.70 }\n")
	month := config.Micros(2.40)
	var most, active, mostActive atomic.Int64
	k.script(func(ctx context.Context, r brain.Request) (brain.Reply, error) {
		n := active.Add(1)
		defer active.Add(-1)
		for old := mostActive.Load(); n > old && !mostActive.CompareAndSwap(old, n); old = mostActive.Load() {
		}
		if m := k.month(); m > most.Load() {
			most.Store(m)
		}
		// On a busy computer the next task may need a moment to join.
		for end := time.Now().Add(2 * time.Second); mostActive.Load() < 2 && time.Now().Before(end); time.Sleep(time.Millisecond) {
		}
		time.Sleep(30 * time.Millisecond)
		return brain.Reply{Text: "ok", UsageKnown: true, Usage: prices.Usage{Input: 5000, Output: 5000}}, nil
	})
	var ids []string
	for range 14 {
		ids = append(ids, k.ask(k.chat(), "hello").ID)
	}
	refused := 0
	for _, id := range ids {
		x := k.until(id, "finished")
		if x.Cost > config.Micros(0.70) {
			t.Errorf("a task cost %d, over its limit", x.Cost)
		}
		if x.Outcome == "failed" {
			refused++
			if x.Reason != gate.MonthLimit || x.Cost != 0 {
				t.Errorf("refused with %s at cost %d", x.Reason, x.Cost)
			}
		}
	}
	if k.month() > month || most.Load() > month {
		t.Fatalf("spent %d, reserved up to %d, limit %d", k.month(), most.Load(), month)
	}
	if refused == 0 || refused == len(ids) {
		t.Fatalf("%d of %d refused: the limit was not tested", refused, len(ids))
	}
	if mostActive.Load() < 2 || mostActive.Load() > 4 {
		t.Errorf("%d tasks ran at once", mostActive.Load())
	}
}

func TestAT11_AfterACrash(t *testing.T) {
	t.Parallel()
	k := newKit(t, priced+"limits: { month: 10.00, task: 1.00 }\n")
	begun := make(chan struct{}, 9)
	k.script(func(ctx context.Context, r brain.Request) (brain.Reply, error) {
		begun <- struct{}{}
		<-ctx.Done()
		return brain.Reply{}, ctx.Err()
	})
	task := k.ask(k.chat(), "hello")
	<-begun
	k.close() // the reply never arrives
	k.script(func(context.Context, brain.Request) (brain.Reply, error) {
		return brain.Reply{Text: "ok", UsageKnown: true, Usage: prices.Usage{Input: 10, Output: 10}}, nil
	})
	k.open()
	x := k.until(task.ID, "finished")
	s := k.steps(task.ID)
	if s[0].State != "unknown" || s[0].Reason != "interrupted" || s[0].Cost == 0 {
		t.Fatalf("the interrupted call was %+v", s[0])
	}
	if !x.CostIsMost || x.Cost < s[0].Cost || k.month() != x.Cost {
		t.Errorf("the reservation was not kept: task %d, month %d, step %d", x.Cost, k.month(), s[0].Cost)
	}
	if x.Cost > config.Micros(1) {
		t.Errorf("crossed the task limit: %d", x.Cost)
	}
}

func TestAT11_LoweringALimitCountsAtOnce(t *testing.T) {
	t.Parallel()
	k := newKit(t, priced)
	k.must(k.cfg.Apply(config.Change{Set: map[string]any{"limits.month": 0.0}}))
	if x := k.until(k.ask(k.chat(), "hello").ID, "finished"); x.Reason != gate.MonthLimit || k.month() != 0 {
		t.Fatalf("%+v", x)
	}
}

func TestAT11_UnknownPrice(t *testing.T) {
	t.Parallel()
	k := newKit(t, "models:\n  main: { type: openai-style, model: x, url: 'https://ai.example.com/v1' }\nuse: { tasks: main }\n")
	k.script(func(context.Context, brain.Request) (brain.Reply, error) { return brain.Reply{Text: "ok"}, nil })
	x := k.until(k.ask(k.chat(), "hello").ID, "finished")
	if x.PriceKnown || x.Outcome != "done" {
		t.Fatalf("%+v", x)
	}
}

// AT-15: one set of tests passes for Claude, an OpenAI-style service and a
// local model. An outage leads to waiting, not switching.
func TestAT15_OneSetForEveryService(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"claude", "openai-style", "local"} {
		t.Run(kind, func(t *testing.T) {
			srv := newService(t, kind == "claude")
			set := map[string]any{"models.main.type": "openai-style", "models.main.model": "m", "models.main.url": srv.URL + "/v1", "use.tasks": "main"}
			k := newKit(t, "")
			if kind != "local" {
				k.must(k.keys.Set("main", "sk-secret-123"))
				set["models.main.key"] = "main"
				set["models.main.price.input"], set["models.main.price.output"], set["models.main.price.reused"] = 2.0, 10.0, 0.1
			}
			if kind == "claude" {
				set["models.main.type"], set["models.main.url"] = "claude", srv.URL
			}
			k.must(k.cfg.Apply(config.Change{Set: set}))

			a, err := k.engine.TestModel(context.Background(), k.owner, "main")
			k.must(err)
			if !a.Reply || !a.Streaming || !a.Tools || !a.Images || a.Space == 0 {
				t.Errorf("the test found %+v", a)
			}
			before := k.month()

			chat := k.chat()
			x := k.until(k.ask(chat, "When?").ID, "finished")
			list, err := k.db.Messages(context.Background(), k.owner.ID, chat, 10)
			k.must(err)
			if x.Outcome != "done" || len(list) != 2 || list[1].Text != srv.reply {
				t.Fatalf("%+v %+v", x, list)
			}
			want := int64(0)
			if kind != "local" { // 200 new, 1000 reused, 30 written
				want = 200*2 + 1000/10 + 30*10
			}
			if x.Cost != want || k.month()-before != want || !x.PriceKnown {
				t.Errorf("cost %d, want %d", x.Cost, want)
			}
			if s := k.steps(x.ID)[0]; s.TokensIn != 1200 || s.TokensReused != 1000 || s.TokensOut != 30 {
				t.Errorf("counted %+v", s)
			}

			// The chat so far is sent with the next message.
			k.until(k.ask(chat, "And where?").ID, "finished")
			bodies := srv.got()
			if last := string(bodies[len(bodies)-1]); !strings.Contains(last, "When?") || !strings.Contains(last, srv.reply) || !strings.Contains(last, "And where?") {
				t.Errorf("the chat was not sent: %s", last)
			}

			// Failures.
			for code, reason := range map[int]string{401: brain.BadKey, 404: brain.NoModel, 400: brain.BadRequest} {
				srv.mu.Lock()
				srv.fail = func(int) int { return code }
				srv.mu.Unlock()
				if x := k.until(k.ask(k.chat(), "x").ID, "finished"); x.Outcome != "failed" || x.Reason != reason || x.Cost != 0 {
					t.Errorf("HTTP %d became %+v", code, x)
				}
			}
			// A short outage is retried without the owner noticing.
			start := len(srv.got())
			srv.mu.Lock()
			srv.fail = func(n int) int {
				if n <= start+2 {
					return 529
				}
				return 0
			}
			srv.mu.Unlock()
			if x := k.until(k.ask(k.chat(), "x").ID, "finished"); x.Outcome != "done" || len(k.steps(x.ID)) != 3 {
				t.Errorf("a short outage became %+v", x)
			}
		})
	}
}

func TestAT15_OutageWaits(t *testing.T) {
	t.Parallel()
	down, other := newService(t, true), newService(t, false)
	down.fail = func(int) int { return 503 }
	k := newKit(t, fmt.Sprintf("models:\n  main: { type: claude, model: claude-sonnet-5-6, url: '%s', key: main }\n  other: { type: openai-style, model: m, url: '%s' }\nuse: { tasks: main }\n", down.URL, other.URL))
	k.must(k.keys.Set("main", "k"))
	x := k.until(k.ask(k.chat(), "hello").ID, "waiting")
	if len(down.got()) != 3 || len(other.got()) != 0 || x.Reason != brain.Unavailable || x.Cost != 0 {
		t.Fatalf("%d tries, %d sent elsewhere, %+v", len(down.got()), len(other.got()), x)
	}
	if _, ok := k.engine.NextTry(x.ID); !ok {
		t.Error("no next try is planned")
	}
	// It survives a restart, and finishes when the service is back.
	k.close()
	down.mu.Lock()
	down.fail = nil
	down.mu.Unlock()
	k.open()
	if x = k.until(x.ID, "finished"); x.Outcome != "done" {
		t.Fatalf("%+v", x)
	}

	// With the owner's permission the second company is used.
	down.mu.Lock()
	down.fail = func(int) int { return 503 }
	down.mu.Unlock()
	k.must(k.cfg.Apply(config.Change{Set: map[string]any{"use.fallback": "other"}}))
	if x = k.until(k.ask(k.chat(), "hello").ID, "finished"); x.Outcome != "done" || len(other.got()) != 1 {
		t.Fatalf("%+v", x)
	}
}

// AT-18: the displayed request is byte for byte what was sent, except the key.
func TestAT18_ExactRequest(t *testing.T) {
	t.Parallel()
	for _, claude := range []bool{true, false} {
		srv := newService(t, claude)
		k := newKit(t, "")
		k.must(os.WriteFile(filepath.Join(k.dir, "helper.md"), []byte("Always be brief. हमेशा छोटा।"), 0o600))
		k.must(k.cfg.Reload())
		kind := "openai-style"
		if claude {
			kind = "claude"
		}
		k.must(k.keys.Set("main", "sk-secret-123"))
		k.must(k.cfg.Apply(config.Change{Set: map[string]any{"models.main.type": kind, "models.main.model": "m", "models.main.url": srv.URL, "models.main.key": "main", "use.tasks": "main"}}))
		b := k.browser()
		x := k.until(k.ask(k.chat(), "नमस्ते <b>&\"quotes\"</b> \u2028 🙂").ID, "finished")
		code, raw := b.call("GET", "/steps/"+k.steps(x.ID)[0].ID+"/request", nil)
		var shown struct {
			Body  string
			Parts []brain.Part
		}
		k.must(json.Unmarshal(raw, &shown))
		if code != 200 || shown.Body != string(srv.got()[0]) {
			t.Fatalf("shown and sent differ (%d %.300s):\n%s\n%s", code, raw, shown.Body, srv.got()[0])
		}
		if strings.Contains(shown.Body, "sk-secret") || srv.keys[0] != "sk-secret-123" {
			t.Error("the key is in the wrong place")
		}
		names := map[string]string{}
		for _, p := range shown.Parts {
			names[p.Source+" "+p.Name] = p.Text
		}
		if names["owner instructions"] != "Always be brief. हमेशा छोटा।" || !strings.Contains(names["owner message"], "नमस्ते") || !strings.Contains(names["owner soul"], "Calm") || names["cairn rules"] == "" || len(names) != 5 {
			t.Errorf("parts: %+v", shown.Parts)
		}
	}
}

// AT-19: invalid files are refused clearly, and undo restores the earlier
// file, comments included. (The schema is checked in internal/config.)
func TestAT19_Settings(t *testing.T) {
	t.Parallel()
	first := "# my notes\nlimits:\n  month: 5   # careful!\n  task: 0.25\n"
	k := newKit(t, first)
	b := k.browser()
	read := func() string {
		x, err := os.ReadFile(filepath.Join(k.dir, "cairn.yaml"))
		k.must(err)
		return string(x)
	}
	first = read() // with the line that names the database, when it is not the usual one
	version := func() string {
		_, raw := b.call("GET", "/settings", nil)
		var s struct{ Version string }
		k.must(json.Unmarshal(raw, &s))
		return s.Version
	}
	v := version()
	if code, body := b.call("PATCH", "/settings", map[string]any{"version": v, "set": map[string]any{"limits.month": 7}}); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	if s := read(); !strings.Contains(s, "month: 7") || !strings.Contains(s, "# careful!") || !strings.Contains(s, "# my notes") {
		t.Errorf("comments were lost:\n%s", s)
	}
	if code, _ := b.call("PATCH", "/settings", map[string]any{"version": v, "set": map[string]any{"limits.month": 8}}); code != 409 {
		t.Errorf("an old version was accepted: %d", code)
	}
	code, body := b.call("PATCH", "/settings", map[string]any{"version": version(), "set": map[string]any{"limits.month": -1}})
	if code != 422 || !strings.Contains(string(body), "between 0 and 100000") || k.cfg.Current().Limits.Month != 7 {
		t.Errorf("%d %s", code, body)
	}
	if code, _ = b.call("PATCH", "/settings", map[string]any{"version": version(), "set": map[string]any{"channels.web.listen": "0.0.0.0:80"}}); code == 200 {
		t.Error("the page could open Cairn to the network")
	}
	if code, _ = b.call("POST", "/settings/undo", nil); code != 200 || read() != first {
		t.Errorf("undo gave:\n%s", read())
	}

	// A mistake made in a text editor keeps the earlier settings active.
	k.must(os.WriteFile(filepath.Join(k.dir, "cairn.yaml"), []byte("limits:\n  mnth: 3\n"), 0o600))
	err := k.cfg.Reload()
	if err == nil || !strings.Contains(err.Error(), `"limits.mnth"`) || !strings.Contains(err.Error(), "line 2") || k.cfg.Current().Limits.Month != 5 {
		t.Errorf("%v %v", err, k.cfg.Current().Limits.Month)
	}
	if _, body := b.call("GET", "/health", nil); !strings.Contains(string(body), "mnth") {
		t.Errorf("the page does not say so: %s", body)
	}
	// Also across a restart.
	again, err := config.Open(k.dir)
	if err != nil || again.Current().Limits.Month != 5 {
		t.Errorf("%v", err)
	}
}

// Part of AT-08: a crash loses nothing. Each saved point of an answer is cut.
func TestCrashAtEverySavedPoint(t *testing.T) {
	t.Parallel()
	k := newKit(t, priced)
	ctx := context.Background()
	k.app.Pause()
	make := func() store.Task {
		x, _, err := k.db.CreateTask(ctx, store.NewTask{Person: k.owner.ID, Agent: k.agent(), Chat: k.chat(), Text: "hi", CostLimit: 5e6, KeepDays: 30})
		k.must(err)
		return x
	}
	queued, working, starting, sent := make(), make(), make(), make()
	for _, x := range []store.Task{working, starting, sent} {
		_, err := k.db.SetWorking(ctx, x.ID)
		k.must(err)
	}
	for _, x := range []store.Task{starting, sent} {
		r, _, err := k.db.Reserve(ctx, store.Reservation{Day: k.cfg.Current().Day(), Person: k.owner.ID, Task: x.ID, Month: k.cfg.Current().Month(), Model: "test", PriceKnown: true, Decide: func(store.Totals) (int64, string) { return 100, "" }})
		k.must(err)
		if x.ID == sent.ID {
			k.must(k.db.SaveRequest(ctx, r.StepID, []byte("{}"), 30))
		}
	}
	k.close()
	k.script(func(context.Context, brain.Request) (brain.Reply, error) { return brain.Reply{Text: "answer"}, nil })
	k.open()
	for _, x := range []store.Task{queued, working, starting, sent} {
		if y := k.until(x.ID, "finished"); y.Outcome != "done" {
			t.Errorf("%+v", y)
		}
		list, err := k.db.Messages(ctx, k.owner.ID, x.ChatID, 10)
		k.must(err)
		if len(list) != 2 {
			t.Errorf("%d messages instead of 2", len(list))
		}
	}
	if n, err := k.db.VerifyHistory(ctx); err != nil || n != 0 {
		t.Errorf("history broken at %d %v", n, err)
	}
}

func TestStop(t *testing.T) {
	t.Parallel()
	k := newKit(t, priced)
	begun := make(chan struct{}, 9)
	k.script(func(ctx context.Context, r brain.Request) (brain.Reply, error) {
		begun <- struct{}{}
		<-ctx.Done()
		return brain.Reply{}, &brain.Error{Code: brain.Unavailable, Billable: true}
	})
	chat := k.chat()
	first, second := k.ask(chat, "one"), k.ask(chat, "two")
	<-begun
	if k.task(second.ID).State != "queued" {
		t.Error("two tasks of one chat ran together")
	}
	start := time.Now()
	n, err := k.engine.StopAll(context.Background(), k.owner.ID)
	k.must(err)
	if n != 2 || time.Since(start) > 3*time.Second {
		t.Errorf("stopped %d in %s", n, time.Since(start))
	}
	time.Sleep(50 * time.Millisecond)
	if len(begun) != 0 {
		t.Error("the next task started while stopping everything")
	}
	for _, x := range []store.Task{first, second} {
		if y := k.task(x.ID); y.Outcome != "stopped" || y.Reason == brain.Unavailable {
			t.Errorf("%+v", y)
		}
	}
	if !k.task(first.ID).CostIsMost {
		t.Error("a stopped call must count in full")
	}
}

// Part of AT-24: only the signed-in page on this computer gets anything.
func TestStrangersGetNothing(t *testing.T) {
	t.Parallel()
	k := newKit(t, priced)
	b := k.browser()
	x := k.ask(k.chat(), "private words")
	k.until(x.ID, "finished")
	good := b.token
	for name, h := range map[string][]string{
		"another website":     {"Origin", "https://evil.example"},
		"a sandboxed page":    {"Origin", "null"},
		"another site's page": {"Sec-Fetch-Site", "cross-site"},
		"another local port":  {"Sec-Fetch-Site", "same-site"},
		"a renamed host":      {"Host", "evil.example:80"},
	} {
		if code, body := b.call("GET", "/tasks", nil, h...); code != 403 || bytes.Contains(body, []byte("private")) {
			t.Errorf("%s got %d", name, code)
		}
	}
	b.token = "wrong"
	if code, _ := b.call("POST", "/stop-all", nil); code != 403 {
		t.Errorf("a change without the token gave %d", code)
	}
	b.token = good
	stranger := &browser{t: t, base: b.base, http: b.http}
	jar := b.http.Jar
	b.http.Jar = nil
	for _, p := range []string{"/tasks", "/chats", "/settings", "/models", "/events", "/session", "/tasks/" + x.ID} {
		if code, _ := stranger.call("GET", p, nil); code != 401 {
			t.Errorf("a stranger got %d from %s", code, p)
		}
	}
	if _, body := stranger.call("GET", "/health", nil); bytes.Contains(body, []byte("model")) {
		t.Errorf("health tells a stranger %s", body)
	}
	b.http.Jar = jar

	link, err := k.db.NewSignInLink(context.Background(), k.owner.ID)
	k.must(err)
	for i, want := range []int{200, 401} {
		if code, _ := b.call("POST", "/session", map[string]string{"link": link}); code != want {
			t.Errorf("use %d of a link gave %d", i+1, code)
		}
	}
	_, raw := b.call("GET", "/session", nil)
	var s struct{ Token string }
	k.must(json.Unmarshal(raw, &s))
	b.token = s.Token
	if code, _ := b.call("DELETE", "/session", nil); code != 200 {
		t.Error("could not sign out")
	}
	if code, _ := b.call("GET", "/tasks", nil); code != 401 {
		t.Error("still signed in after signing out")
	}
}

func TestSentTwiceHappensOnce(t *testing.T) {
	t.Parallel()
	k := newKit(t, priced)
	b := k.browser()
	chat := k.chat()
	_, one := b.call("POST", "/chats/"+chat+"/messages", map[string]string{"text": "hi"}, "Idempotency-Key", "same")
	_, two := b.call("POST", "/chats/"+chat+"/messages", map[string]string{"text": "hi"}, "Idempotency-Key", "same")
	list, err := k.db.Tasks(context.Background(), k.owner.ID, 0, 10)
	k.must(err)
	if !bytes.Equal(one, two) || len(list) != 1 {
		t.Errorf("%d tasks", len(list))
	}
}

// Part of AT-25 and the rule that a saved key never goes to a new address.
func TestKeys(t *testing.T) {
	t.Parallel()
	k := newKit(t, "")
	srv := newService(t, true)
	b := k.browser()
	if code, body := b.call("POST", "/models/claude", map[string]any{"type": "claude", "model": "m", "url": srv.URL, "key": "sk-planted-key", "use": true}); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	srv.fail = func(n int) int { return 401 }
	x := k.until(k.ask(k.chat(), "hi").ID, "finished")
	var seen bytes.Buffer
	for _, p := range []string{"/models", "/settings", "/tasks", "/tasks/" + x.ID, "/steps/" + k.steps(x.ID)[0].ID + "/request", "/health"} {
		_, body := b.call("GET", p, nil)
		seen.Write(body)
	}
	if code, body := b.call("POST", "/models/claude", map[string]any{"type": "claude", "model": "m", "url": "https://evil.example"}); code != 400 || !strings.Contains(string(body), "key_again") {
		t.Errorf("a saved key could go to a new address: %d %s", code, body)
	}
	if code, _ := b.call("POST", "/models/claude", map[string]any{"type": "claude", "model": "", "url": srv.URL, "key": "sk-other"}); code != 422 {
		t.Error("an empty model name was accepted")
	}
	if v, _ := k.keys.Get("claude"); v != "sk-planted-key" {
		t.Error("a refused change replaced the key")
	}
	k.close()
	k.must(filepath.WalkDir(k.dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		f, err := os.ReadFile(p)
		seen.Write(f)
		return err
	}))
	if bytes.Contains(seen.Bytes(), []byte("planted")) {
		t.Error("the key was written somewhere")
	}
}

func TestPassWorksOnceForOneThing(t *testing.T) {
	t.Parallel()
	k := newKit(t, priced)
	req := brain.Request{Model: "test", Turns: []brain.Turn{{Role: "owner", Text: "hi"}}}
	b, _ := brain.New(k.cfg.Current().Models["main"], k.keys)
	if _, err := b.Reply(context.Background(), gate.Pass{}, req, brain.Hooks{}); !errors.Is(err, gate.ErrPass) {
		t.Error("worked without a pass")
	}
	issue := func() gate.Pass {
		a, _, err := (&gate.Gate{Store: k.db, Settings: k.cfg.Current}).ModelCall(context.Background(), gate.Call{Person: k.owner, Limits: k.cfg.Current(), Name: "main", Fingerprint: req.Fingerprint(), PriceKnown: true})
		k.must(err)
		return a.Pass
	}
	p := issue()
	changed := req
	changed.System = "changed"
	if _, err := b.Reply(context.Background(), p, changed, brain.Hooks{}); !errors.Is(err, gate.ErrPass) {
		t.Error("worked for something else")
	}
	if _, err := b.Reply(context.Background(), p, req, brain.Hooks{}); err != nil {
		t.Error(err)
	}
	if _, err := b.Reply(context.Background(), p, req, brain.Hooks{}); !errors.Is(err, gate.ErrPass) {
		t.Error("worked twice")
	}
}

func TestOldTextIsErased(t *testing.T) {
	t.Parallel()
	k := newKit(t, priced)
	x := k.until(k.ask(k.chat(), "zebrasecretword").ID, "finished")
	n, err := k.db.EraseOlder(context.Background(), time.Now().Add(time.Hour).UnixMilli())
	k.must(err)
	if n < 3 || k.task(x.ID).Title == "" {
		t.Errorf("erased %d", n)
	}
	if bad, err := k.db.VerifyHistory(context.Background()); err != nil || bad != 0 {
		t.Error("history no longer matches")
	}
	k.close()
	for _, f := range []string{"cairn.db", "cairn.db-wal"} {
		b, _ := os.ReadFile(filepath.Join(k.dir, f))
		// The title stays on purpose, once in tasks and once in chats.
		if c := bytes.Count(b, []byte("ebrasecretword")); c > 2 {
			t.Errorf("%s still holds the text %d times", f, c)
		}
	}
}
