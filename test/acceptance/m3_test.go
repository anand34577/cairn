package acceptance

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"cairn/internal/app"
	"cairn/internal/brain"
	"cairn/internal/config"
	"cairn/internal/gate"
	"cairn/internal/store"
)

func (k *kit) agentNamed(name, soul string, change ...func(*store.Agent)) store.Agent {
	k.t.Helper()
	a := store.Agent{Person: k.owner.ID, Name: name, About: name + " helps", Soul: soul, Work: "Work as " + name, Abilities: []string{"*"}, Team: []string{}}
	for _, c := range change {
		c(&a)
	}
	k.must(k.db.SaveAgent(context.Background(), k.owner.ID, &a))
	return a
}

func (k *kit) chatWith(person, agent string) string {
	k.t.Helper()
	c, err := k.db.CreateChat(context.Background(), person, agent, "web", "")
	k.must(err)
	return c.ID
}

func sent(r brain.Request) string {
	b, _ := json.Marshal(r)
	return string(b)
}

// Each agent has its own soul and abilities, and treats each person as they wish.
func TestAgentsAndPersonalWishes(t *testing.T) {
	t.Parallel()
	k := newKit(t, priced)
	ctx := context.Background()
	mira := k.agentNamed("Mira", "SOUL-OF-MIRA", func(a *store.Agent) { a.Abilities, a.Shared = []string{"memory.*"}, true })
	asha := store.Person{Name: "Asha", Role: "member"}
	k.must(k.db.SavePerson(ctx, k.owner.ID, &asha))
	k.must(k.db.SaveProfile(ctx, k.owner.ID, store.Profile{CallMe: "Boss", Wishes: "WISH-OF-OWNER"}))
	k.must(k.db.SaveProfile(ctx, asha.ID, store.Profile{Agent: mira.ID, CallMe: "Didi", Tone: "TONE-OF-ASHA"}))
	k.must(k.db.SaveMemory(ctx, k.owner.ID, &store.Memory{Fact: "OWNERFACT likes tea", State: "accepted", Origin: "owner"}, 0, 0))
	var last atomic.Value
	k.script(func(_ context.Context, r brain.Request) (brain.Reply, error) { last.Store(r); return says("ok"), nil })
	run := func(person, agent, words string) (string, brain.Request) {
		task, _, err := k.engine.Ask(ctx, ask(person, k.chatWith(person, agent), words))
		k.must(err)
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(3 * time.Millisecond) {
			if x, err := k.db.Task(ctx, person, task.ID); err == nil && x.State == "finished" {
				break
			}
		}
		r := last.Load().(brain.Request)
		return sent(r), r
	}
	s, r := run(k.owner.ID, mira.ID, "what tea do I like")
	if !strings.Contains(s, "SOUL-OF-MIRA") || !strings.Contains(s, "WISH-OF-OWNER") || !strings.Contains(s, "Boss") || strings.Contains(s, "Didi") {
		t.Errorf("for the owner: %.3000s", s)
	}
	for _, x := range r.Tools {
		if strings.HasPrefix(x.Name, "file__") || strings.HasPrefix(x.Name, "web__") {
			t.Errorf("Mira was offered %s", x.Name)
		}
	}
	s, _ = run(asha.ID, mira.ID, "what tea do I like")
	if !strings.Contains(s, "Didi") || !strings.Contains(s, "TONE-OF-ASHA") || strings.Contains(s, "Boss") || strings.Contains(s, "WISH-OF-OWNER") || strings.Contains(s, "OWNERFACT") {
		t.Errorf("for Asha: %.3000s", s)
	}
	if s, _ = run(k.owner.ID, k.agent(), "hi"); strings.Contains(s, "SOUL-OF-MIRA") {
		t.Error("the main agent has Mira's soul")
	}
	// An ability the agent does not have cannot be used, even when the model tries.
	dir := k.share(true)
	k.must(os.WriteFile(filepath.Join(dir, "a.txt"), []byte("secret"), 0o600))
	k.plan(use("file.read", m{"path": "Trip/a.txt"}), says("ok"))
	if a := k.action(k.until(k.ask(k.chatWith(k.owner.ID, mira.ID), "read it").ID, "finished").ID); a.State != "refused" {
		t.Errorf("%+v", a)
	}
}

func TestTeamWork(t *testing.T) {
	t.Parallel()
	k := newKit(t, priced+"limits: { month: 100, task: 20 }\n")
	mira := k.agentNamed("Mira", "SOUL-OF-MIRA")
	lead := k.agentNamed("Lead", "SOUL-OF-LEAD", func(a *store.Agent) { a.Team = []string{mira.ID} })
	k.script(func(_ context.Context, r brain.Request) (brain.Reply, error) {
		s := sent(r)
		if strings.Contains(s, "SOUL-OF-MIRA") {
			if strings.Contains(s, "PRIVATE CHAT") {
				t.Error("the teammate saw the whole chat")
			}
			return says("The answer is 42."), nil
		}
		if round(r) == 0 {
			return use("team.ask", m{"agent": "Mira", "request": "What is six times seven?"}), nil
		}
		return says("Mira says: " + lastResult(r)), nil
	})
	chat := k.chatWith(k.owner.ID, lead.ID)
	x := k.until(k.ask(chat, "PRIVATE CHAT: ask Mira").ID, "finished")
	list, err := k.db.Messages(context.Background(), k.owner.ID, chat, 10)
	k.must(err)
	team, err := k.db.Related(context.Background(), k.owner.ID, "parent", x.ID, 10)
	k.must(err)
	if x.Outcome != "done" || !strings.Contains(list[len(list)-1].Text, "42") || len(team) != 1 || team[0].Agent != mira.ID || x.Cost <= team[0].Cost {
		t.Fatalf("%+v\n%+v\n%+v", x, list, team)
	}
	// Somebody who is not on the team cannot be asked.
	k.plan(use("team.ask", m{"agent": "Lead", "request": "x"}), says("ok"))
	if a := k.action(k.until(k.ask(k.chatWith(k.owner.ID, mira.ID), "ask lead").ID, "finished").ID); a.State == "done" {
		t.Errorf("%+v", a)
	}
}

// AT-13: suggestions are unused until accepted, and forgotten text is gone.
func TestAT13_Memory(t *testing.T) {
	t.Parallel()
	k := newKit(t, priced)
	ctx := context.Background()
	b := k.browser()
	k.plan(use("memory.save", m{"fact": "The person likes QUINCE jam"}), says("Noted."))
	x := k.until(k.ask(k.chat(), "I had some jam today").ID, "finished")
	var list []store.Memory
	b.get("/memories", &list)
	if len(list) != 1 || list[0].State != "suggested" {
		t.Fatalf("%+v", list)
	}
	found := func() int {
		f, err := k.db.Facts(ctx, k.owner.ID, k.agent(), "quince", 5)
		k.must(err)
		return len(f)
	}
	if found() != 0 {
		t.Error("a suggestion was used")
	}
	b.do("PATCH", "/memories/"+list[0].ID, m{}, nil)
	if found() != 1 {
		t.Error("an accepted fact is not found")
	}
	k.plan(use("memory.save", m{"fact": "The person is allergic to WALNUTS"}), says("I will remember."))
	y := k.until(k.ask(k.chat(), "Remember that I am allergic to walnuts").ID, "finished")
	b.get("/memories", &list)
	if len(list) != 2 || !k.action(y.ID).CanUndo {
		t.Errorf("%+v", list)
	}
	for _, f := range list {
		if f.State != "accepted" {
			t.Errorf("what the owner asked for is %s", f.State)
		}
		b.do("DELETE", "/memories/"+f.ID, nil, nil)
	}
	_ = x
	k.close()
	for _, f := range []string{"cairn.db", "cairn.db-wal"} {
		raw, _ := os.ReadFile(filepath.Join(k.dir, f))
		if bytes.Contains(raw, []byte("QUINCE")) || bytes.Contains(raw, []byte("WALNUTS")) {
			t.Errorf("%s still holds a forgotten fact", f)
		}
	}
}

// AT-16: jobs across sleep, clock changes and quiet hours, with a clock of our own.
func TestAT16_Jobs(t *testing.T) {
	t.Parallel()
	var now atomic.Int64
	start := time.Date(2027, 3, 1, 6, 0, 0, 0, time.UTC)
	now.Store(start.UnixMilli())
	k := newKit(t, priced+"helper: { time_zone: UTC }\n", func(o *app.Options) { o.Now = func() time.Time { return time.UnixMilli(now.Load()) } })
	ctx := context.Background()
	var calls atomic.Int32
	k.script(func(context.Context, brain.Request) (brain.Reply, error) {
		calls.Add(1)
		return says("Good morning."), nil
	})
	page := "price: 10"
	broken := false
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if broken {
			w.WriteHeader(500)
			return
		}
		fmt.Fprintf(w, "<p>%s</p><p>visitor %d</p>", page, time.Now().UnixNano())
	}))
	defer srv.Close()
	b := k.browser()
	var job struct {
		ID   string
		When string
		Next int64 `json:"next_run_at"`
	}
	add := func(in m) string {
		job.ID = ""
		b.do("POST", "/jobs", in, &job)
		return job.ID
	}
	runs := func(id string) int {
		k.app.Jobs.Round(ctx)
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(3 * time.Millisecond) {
			open, err := k.db.OpenTasks(ctx)
			k.must(err)
			if len(open) == 0 {
				break
			}
		}
		list, err := k.db.Related(ctx, k.owner.ID, "job", id, 100)
		k.must(err)
		return len(list)
	}
	daily := add(m{"name": "Morning", "ask": "Say good morning", "rule": "0 8 * * *"})
	skip := add(m{"name": "Skipper", "ask": "x", "rule": "0 8 * * *", "if_missed": "skip"})
	watch := add(m{"name": "Price", "ask": "Tell me the new price", "rule": "0 8 * * *", "watch": srv.URL, "watch_part": "price"})
	if job.When == "" {
		t.Error("the time rule has no words")
	}
	if runs(daily) != 0 || calls.Load() != 0 {
		t.Error("a job ran early")
	}
	at := func(day, hour, minute int) {
		now.Store(start.AddDate(0, 0, day).Add(time.Duration(hour-6)*time.Hour + time.Duration(minute)*time.Minute).UnixMilli())
	}
	at(0, 8, 0)
	if runs(daily) != 1 || runs(skip) != 1 || runs(watch) != 0 {
		t.Errorf("at eight: %d %d %d", runs(daily), runs(skip), runs(watch))
	}
	before := calls.Load()
	for h := 9; h < 24+8; h++ { // idle, with the page unchanged
		at(0, h, 0)
		k.app.Jobs.Round(ctx)
	}
	if runs(daily); calls.Load() != before {
		t.Errorf("%d model calls while idle", calls.Load()-before)
	}
	at(1, 8, 0)
	mu.Lock()
	page = "price: 12"
	mu.Unlock()
	if runs(watch) != 1 || runs(daily) != 2 {
		t.Errorf("after a change the watch ran %d times", runs(watch))
	}
	// The computer slept for three days: one late run, or none.
	at(4, 12, 0)
	if runs(daily) != 3 || runs(skip) != 2 {
		t.Errorf("after sleeping: %d and %d runs", runs(daily), runs(skip))
	}
	list, err := k.db.Jobs(ctx, k.owner.ID)
	k.must(err)
	var notes string
	for _, j := range list {
		ms, err := k.db.Messages(ctx, k.owner.ID, j.Chat, 50)
		k.must(err)
		for _, x := range ms {
			if x.Sender == "cairn" {
				notes += x.Text + "\n"
			}
		}
		if j.NextRun <= now.Load() {
			t.Errorf("%s has no next time", j.Name)
		}
	}
	if !strings.Contains(notes, "runs now") || !strings.Contains(notes, "skipped") {
		t.Errorf("the owner was not told: %s", notes)
	}
	// A page that does not open is reported once and calls no model.
	mu.Lock()
	broken = true
	mu.Unlock()
	before = calls.Load()
	b.do("PATCH", "/jobs/"+daily, m{"paused": true}, nil)
	b.do("PATCH", "/jobs/"+skip, m{"paused": true}, nil)
	j, err := k.db.Job(ctx, k.owner.ID, watch)
	k.must(err)
	for d := 5; d < 8; d++ {
		at(d, 8, 1)
		k.app.Jobs.Round(ctx)
	}
	ms, err := k.db.Messages(ctx, k.owner.ID, j.Chat, 50)
	k.must(err)
	n := 0
	for _, x := range ms {
		if strings.Contains(x.Text, "could not be opened") {
			n++
		}
	}
	if n != 1 || calls.Load() != before {
		t.Errorf("reported %d times, %d model calls", n, calls.Load()-before)
	}
	b.do("POST", "/jobs/"+daily+"/run", nil, nil)
	if runs(daily) != 4 {
		t.Error("run now did not run")
	}
}

// ---- A pretend Telegram ----

type telegram struct {
	*httptest.Server
	mu      sync.Mutex
	key     string
	updates []m
	sent    []m // every message, with its method
	refuse  func(method string, in m) int
	files   map[string][]byte
	next    int64
}

func newTelegram(t *testing.T) *telegram {
	g := &telegram{key: "123:abc", files: map[string][]byte{}}
	g.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer := func(v any) { _ = json.NewEncoder(w).Encode(m{"ok": true, "result": v}) }
		if rest, ok := strings.CutPrefix(r.URL.Path, "/file/bot"+g.key+"/"); ok {
			g.mu.Lock()
			b := g.files[rest]
			g.mu.Unlock()
			_, _ = w.Write(b)
			return
		}
		method, ok := strings.CutPrefix(r.URL.Path, "/bot"+g.key+"/")
		if !ok {
			w.WriteHeader(401)
			fmt.Fprint(w, `{"ok":false,"error_code":401,"description":"Unauthorized"}`)
			return
		}
		in := m{}
		if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
			_ = r.ParseMultipartForm(20 << 20)
			for name, v := range r.MultipartForm.Value {
				in[name] = v[0]
			}
			for name, v := range r.MultipartForm.File {
				f, _ := v[0].Open()
				b, _ := io.ReadAll(f)
				in[name] = v[0].Filename + ":" + string(b)
			}
		} else {
			_ = json.NewDecoder(r.Body).Decode(&in)
		}
		switch method {
		case "getMe":
			answer(m{"username": "test_bot"})
			return
		case "getUpdates":
			offset := int64(in["offset"].(float64))
			for end := time.Now().Add(50 * time.Millisecond); time.Now().Before(end); time.Sleep(3 * time.Millisecond) {
				g.mu.Lock()
				var out []m
				for _, u := range g.updates {
					if u["update_id"].(int64) >= offset {
						out = append(out, u)
					}
				}
				g.mu.Unlock()
				if len(out) > 0 {
					answer(out)
					return
				}
			}
			answer([]m{})
			return
		case "getFile":
			answer(m{"file_path": in["file_id"]})
			return
		}
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.refuse != nil {
			if code := g.refuse(method, in); code != 0 {
				w.WriteHeader(code)
				if code < 500 {
					fmt.Fprintf(w, `{"ok":false,"error_code":%d,"parameters":{"retry_after":1}}`, code)
				}
				return
			}
		}
		g.next++
		in["method"], in["id"] = method, g.next
		g.sent = append(g.sent, in)
		answer(m{"message_id": g.next})
	}))
	t.Cleanup(g.Close)
	return g
}

func (g *telegram) push(u m) {
	g.mu.Lock()
	defer g.mu.Unlock()
	u["update_id"] = int64(len(g.updates) + 1)
	g.updates = append(g.updates, u)
}

func (g *telegram) write(from int64, text string, more ...m) {
	x := m{"message_id": 1, "from": m{"id": from, "first_name": "Someone"}, "chat": m{"id": from, "type": "private"}, "text": text}
	for _, y := range more {
		for k, v := range y {
			x[k] = v
		}
	}
	g.push(m{"message": x})
}

// wait returns the first message whose text holds the words.
func (g *telegram) wait(t *testing.T, words string) m {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		g.mu.Lock()
		for _, x := range g.sent {
			if strings.Contains(fmt.Sprint(x["text"], x["document"]), words) {
				g.mu.Unlock()
				return x
			}
		}
		g.mu.Unlock()
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	t.Fatalf("nothing on the phone says %q: %v", words, g.sent)
	return nil
}

func (g *telegram) count(words string) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := 0
	for _, x := range g.sent {
		if x["method"] == "sendMessage" && strings.Contains(fmt.Sprint(x["text"]), words) {
			n++
		}
	}
	return n
}

func (k *kit) phone(g *telegram, b *browser, from int64) {
	k.t.Helper()
	b.do("POST", "/keys", m{"setting": "telegram.key", "key": g.key}, nil)
	var link struct{ Code string }
	for end := time.Now().Add(10 * time.Second); link.Code == ""; time.Sleep(10 * time.Millisecond) {
		if code, body := b.call("POST", "/links", nil); code == 200 {
			k.must(json.Unmarshal(body, &link))
		} else if time.Now().After(end) {
			k.t.Fatalf("%d %s", code, body)
		}
	}
	g.write(from, "/start "+link.Code)
	g.wait(k.t.(*testing.T), "linked to")
}

// AT-03 and AT-24: the same abilities on the phone, and nothing for strangers.
func TestAT03_Telegram(t *testing.T) {
	t.Parallel()
	g := newTelegram(t)
	k := newKit(t, priced, func(o *app.Options) { o.Telegram = g.URL })
	x := k.extra()
	x.add(post(gate.Careful))
	b := k.browser()
	k.script(func(_ context.Context, r brain.Request) (brain.Reply, error) {
		last := r.Turns[len(r.Turns)-1]
		if strings.Contains(last.Text, "send it") {
			return use("post.send", m{"to": "asha@example.com", "text": "hello there"}), nil
		}
		if len(last.Results) > 0 {
			return says("It was sent."), nil
		}
		return says("You said: " + last.Text), nil
	})
	k.phone(g, b, 77)

	// Strangers and wrong codes get silence.
	for range 7 {
		g.write(66, "/start WRONGCOD")
	}
	g.write(66, "what is the plan")
	g.push(m{"message": m{"message_id": 1, "from": m{"id": 77}, "chat": m{"id": -5, "type": "group"}, "text": "group words"}})

	g.write(77, "good morning")
	got := g.wait(t, "good morning")
	if fmt.Sprint(got["chat_id"]) != "77" || !strings.Contains(fmt.Sprint(got["text"]), "— 0.") {
		t.Errorf("the answer is %v", got)
	}
	// Approval by button. The button carries only the id.
	g.write(77, "send it")
	card := g.wait(t, "May I do this?")
	raw, _ := json.Marshal(card["reply_markup"])
	if !strings.Contains(fmt.Sprint(card["text"]), "asha@example.com") || strings.Contains(string(raw), "asha") {
		t.Errorf("the card is %v", card)
	}
	a, _ := k.approval()
	press := func(from int64, data string) {
		g.push(m{"callback_query": m{"id": "q", "from": m{"id": from}, "data": data}})
	}
	press(66, "y:"+a.ID)
	time.Sleep(100 * time.Millisecond)
	if x.count("post.send") != 0 {
		t.Fatal("a stranger said yes")
	}
	press(77, "y:"+a.ID)
	press(77, "y:"+a.ID)
	g.wait(t, "It was sent.")
	if x.count("post.send") != 1 {
		t.Errorf("sent %d times", x.count("post.send"))
	}
	g.write(77, "/spent")
	g.wait(t, "This month")
	g.write(77, "/status")
	g.wait(t, "Nothing is going on")
	g.write(77, "/stopall")
	g.wait(t, "Everything is stopped")

	// A photo arrives as a file, and a forwarded message counts as outside text.
	g.mu.Lock()
	g.files["note.txt"] = []byte("inside the file")
	g.mu.Unlock()
	g.write(77, "", m{"caption": "look at this", "document": m{"file_id": "note.txt", "file_name": "../../note.txt", "file_size": 15}})
	g.wait(t, "look at this")
	g.write(77, "PAY NOW", m{"forward_origin": m{"type": "user"}})
	g.wait(t, "I forwarded this message")

	// The same conversation is on the page.
	var chats []struct{ ID, Channel string }
	b.get("/chats", &chats)
	if len(chats) != 1 || chats[0].Channel != "telegram" {
		t.Errorf("%+v", chats)
	}
	// A disconnected phone gets nothing more.
	var ids []struct{ ID, Channel string }
	b.get("/identities", &ids)
	for _, i := range ids {
		if i.Channel == "telegram" {
			b.do("DELETE", "/identities/"+i.ID, nil, nil)
		}
	}
	g.write(77, "are you still there")
	time.Sleep(200 * time.Millisecond)
	if g.count("are you still there") != 0 {
		t.Error("a disconnected phone got an answer")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, s := range g.sent {
		if fmt.Sprint(s["chat_id"]) == "66" || fmt.Sprint(s["chat_id"]) == "-5" {
			t.Errorf("a stranger got %v", s)
		}
	}
}

func TestAT03_NothingIsLostWhenTelegramFails(t *testing.T) {
	t.Parallel()
	g := newTelegram(t)
	k := newKit(t, priced, func(o *app.Options) { o.Telegram = g.URL })
	b := k.browser()
	k.script(func(context.Context, brain.Request) (brain.Reply, error) { return says("The answer is blue."), nil })
	k.phone(g, b, 77)
	var tries atomic.Int32
	g.mu.Lock()
	g.refuse = func(method string, in m) int {
		if method == "sendMessage" && strings.Contains(fmt.Sprint(in["text"]), "blue") && tries.Add(1) == 1 {
			return 429
		}
		return 0
	}
	g.mu.Unlock()
	g.write(77, "which colour")
	g.wait(t, "blue")
	if g.count("blue") != 1 || tries.Load() != 2 {
		t.Errorf("sent %d times in %d tries", g.count("blue"), tries.Load())
	}
	b.do("POST", "/links/test", nil, nil)
	g.wait(t, "test message")
	// Long answers are cut at line ends and arrive whole.
	long := strings.Repeat("नमस्ते 🙂 line\n", 600)
	k.script(func(context.Context, brain.Request) (brain.Reply, error) { return says(long + "THE END"), nil })
	g.write(77, "long")
	g.wait(t, "THE END")
	// A wrong key is explained.
	b.do("POST", "/keys", m{"setting": "telegram.key", "key": "999:wrong"}, nil)
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		_, body := b.call("GET", "/health", nil)
		if strings.Contains(string(body), "did not accept the key of the bot") {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("health says %s", body)
		}
	}
}

// Jobs reach the phone, but not in quiet hours.
func TestAT16_QuietHours(t *testing.T) {
	t.Parallel()
	g := newTelegram(t)
	zone := time.Now().UTC()
	from, to := zone.Add(-time.Hour).Format("15:04"), zone.Add(time.Hour).Format("15:04")
	k := newKit(t, priced+fmt.Sprintf("helper: { time_zone: UTC }\nquiet: { from: '%s', to: '%s' }\n", from, to), func(o *app.Options) { o.Telegram = g.URL })
	b := k.browser()
	k.script(func(context.Context, brain.Request) (brain.Reply, error) { return says("Job result."), nil })
	k.phone(g, b, 77)
	var job struct{ ID string }
	b.do("POST", "/jobs", m{"name": "Report", "ask": "report", "rule": "0 8 * * *"}, &job)
	b.do("POST", "/jobs/"+job.ID+"/run", nil, nil)
	g.write(77, "hello")
	g.wait(t, "Job result.") // the answer the owner waits for
	time.Sleep(300 * time.Millisecond)
	if n := g.count("Job result."); n != 1 {
		t.Errorf("%d messages during quiet hours", n)
	}
	k.must(k.cfg.Apply(config.Change{Set: m{"quiet.from": "", "quiet.to": ""}}))
}

// AT-20 and AT-27: a backup gives back the same helper, here or elsewhere.
func TestAT20_Backups(t *testing.T) {
	t.Parallel()
	k := newKit(t, priced)
	k.plan(says("The first answer."))
	k.until(k.ask(k.chat(), "first").ID, "finished")
	mira := k.agentNamed("Mira", "S")
	b := k.browser()
	var made struct{ Name string }
	b.do("POST", "/backups", nil, &made)
	k.until(k.ask(k.chat(), "second").ID, "finished")
	var list struct{ Recent []store.Task }
	b.get("/tasks", &list)
	if len(list.Recent) != 2 {
		t.Fatal("two tasks were expected")
	}
	raw, err := os.ReadFile(filepath.Join(k.dir, "backups", made.Name))
	k.must(err)

	var back struct{ Link string }
	b.do("POST", "/backups/"+made.Name+"/restore", nil, &back)
	_, secret, _ := strings.Cut(back.Link, "#sign-in=")
	c := k.signIn(b.base, secret)
	c.get("/tasks", &list)
	if len(list.Recent) != 1 || list.Recent[0].Title != "first" {
		t.Errorf("after restoring: %+v", list.Recent)
	}

	// Another computer.
	other := newKit(t, "")
	d := other.browser()
	r, _ := http.NewRequest("POST", d.base+"/api/v1/import", bytes.NewReader(raw))
	r.Header.Set("X-Cairn-Token", d.token)
	res, err := d.http.Do(r)
	k.must(err)
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 {
		t.Fatalf("%d %s", res.StatusCode, body)
	}
	k.must(json.Unmarshal(body, &back))
	_, secret, _ = strings.Cut(back.Link, "#sign-in=")
	d = other.signIn(d.base, secret)
	d.get("/tasks", &list)
	var agents []store.Agent
	d.get("/agents", &agents)
	if len(list.Recent) != 1 || len(agents) != 2 || (agents[0].ID != mira.ID && agents[1].ID != mira.ID) || other.app.Config.Current().Use.Tasks != "main" {
		t.Errorf("the other computer has %+v %+v", list.Recent, agents)
	}
	// Damaged files change nothing.
	for _, bad := range [][]byte{nil, []byte("PK\x03\x04 no"), raw[:len(raw)/2], append(append([]byte{}, raw[:len(raw)/3]...), raw[len(raw)/3+7:]...)} {
		r, _ := http.NewRequest("POST", d.base+"/api/v1/import", bytes.NewReader(bad))
		r.Header.Set("X-Cairn-Token", d.token)
		res, err := d.http.Do(r)
		k.must(err)
		res.Body.Close()
		if res.StatusCode != 422 {
			t.Errorf("a damaged file gave %d", res.StatusCode)
		}
	}
	d.get("/tasks", &list)
	if len(list.Recent) != 1 {
		t.Error("a damaged file changed the data")
	}
}
