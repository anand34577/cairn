package acceptance

import (
	"archive/zip"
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
	"testing"
	"time"

	"cairn/internal/app"
	"cairn/internal/brain"
	"cairn/internal/engine"
	"cairn/internal/store"
)

// heard keeps every request a script received.
type heard struct {
	mu   sync.Mutex
	list []brain.Request
}

func (h *heard) add(r brain.Request) { h.mu.Lock(); h.list = append(h.list, r); h.mu.Unlock() }
func (h *heard) last() brain.Request {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.list[len(h.list)-1]
}

func zipped(t *testing.T, files map[string]string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for n, x := range files {
		w, err := z.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(w, x)
	}
	_ = z.Close()
	return b.Bytes()
}

// A skill comes from outside, is looked at, belongs to chosen agents, and is
// loaded only when it is used.
func TestAT40_Skills(t *testing.T) {
	t.Parallel()
	k := newKit(t, priced)
	b := k.browser()
	h := &heard{}
	k.script(func(_ context.Context, r brain.Request) (brain.Reply, error) {
		h.add(r)
		if strings.Contains(sent(r), "make the report") && round(r) == 0 && strings.Contains(r.System, "- weekly-report:") {
			return use("skill.read", m{"name": "weekly-report"}), nil
		}
		return says("The answer."), nil
	})
	mira, other := k.agentNamed("Mira", "Calm."), k.agentNamed("Otto", "Dry.")

	// Look at it first. Nothing is added by looking.
	pack := zipped(t, map[string]string{"w/SKILL.md": "---\nname: weekly-report\ndescription: Makes the weekly report\n---\nBegin with PURPLE numbers.", "w/extra.md": "GREEN page", "w/x.py": "print(1)"})
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(pack) }))
	defer site.Close()
	var look struct {
		Found []struct {
			store.Skill
			Warnings []struct{ Code string }
		}
		Source string
	}
	b.do("POST", "/skills/look", m{"address": site.URL + "/w.zip"}, &look)
	if len(look.Found) != 1 || len(look.Found[0].Files) != 2 || look.Found[0].Warnings[0].Code != "programs" {
		t.Fatalf("%+v", look)
	}
	var list []struct {
		store.Skill
		Mine bool
	}
	if b.get("/skills", &list); len(list) != 0 {
		t.Error("looking added a skill")
	}
	f := look.Found[0]
	var k1 store.Skill
	b.do("POST", "/skills", m{"name": f.Name, "about": f.About, "body": f.Body, "files": f.Files, "source": look.Source, "everyone": false, "agents": []string{mira.ID}}, &k1)
	if k1.Origin != "outside" {
		t.Errorf("its origin is %q", k1.Origin)
	}

	// Only the chosen agent knows it, and only by its name and description.
	task := k.ask(k.chatWith(k.owner.ID, mira.ID), "make the report")
	k.until(task.ID, "finished")
	first := h.list[0]
	if !strings.Contains(first.System, "weekly-report: Makes the weekly report") || strings.Contains(sent(first), "PURPLE") {
		t.Error("the list of skills is wrong:", first.System)
	}
	if got := lastResult(h.last()); !strings.Contains(got, "PURPLE") || !strings.Contains(got, "extra.md") {
		t.Errorf("the skill was not loaded: %q", got)
	}
	k.until(k.ask(k.chatWith(k.owner.ID, other.ID), "make the report").ID, "finished")
	if strings.Contains(sent(h.last()), "weekly-report") {
		t.Error("another agent knows the skill")
	}

	// Named by the person, it goes with the request itself.
	chat := k.chatWith(k.owner.ID, mira.ID)
	x := k.ask(chat, "/weekly_report for June")
	k.until(x.ID, "finished")
	turns := h.last().Turns
	if x.Skill != "weekly-report" || !strings.Contains(turns[len(turns)-1].Text, "PURPLE") {
		t.Errorf("%+v", x)
	}
	// Words from strangers choose no skill.
	y, _, err := k.engine.Ask(t.Context(), engine.Ask{Person: k.owner.ID, Chat: chat, Text: "/weekly-report now", Marked: true})
	k.must(err)
	if k.until(y.ID, "finished"); y.Skill != "" {
		t.Error("a stranger chose a skill")
	}

	// Only when asked: the agent does not see it, and cannot load it alone.
	b.do("PATCH", "/skills/"+k1.ID, m{"use": "asked"}, nil)
	k.until(k.ask(chat, "make the report").ID, "finished")
	if strings.Contains(h.last().System, "- weekly-report") {
		t.Error("a skill for asking only is offered")
	}
	// Away for this agent, then off for everybody.
	b.do("POST", "/skills/"+k1.ID+"/choose", m{"agent": mira.ID, "allowed": false}, nil)
	if z := k.ask(chat, "/weekly-report"); z.Skill != "" {
		t.Error("a skill that was taken away still works")
	} else {
		k.until(z.ID, "finished")
	}

	// Change, undo, and out again.
	b.do("PATCH", "/skills/"+k1.ID, m{"body": "BLUE"}, nil)
	b.do("POST", "/skills/"+k1.ID+"/undo", nil, nil)
	code, file := b.call("GET", "/skills/"+k1.ID+"/file", nil)
	if code != 200 || !bytes.HasPrefix(file, []byte("PK")) {
		t.Errorf("%d %.20s", code, file)
	}
	for _, bad := range []m{{"name": "No Good", "about": "a", "body": "b"}, {"name": "ok-name", "about": "", "body": "b"}, {"name": "ok-name", "about": "a", "body": " "}, {"name": "weekly-report", "about": "a", "body": "b"}} {
		if code, _ := b.call("POST", "/skills", bad); code < 400 || code >= 500 {
			t.Errorf("%v gave %d", bad, code)
		}
	}
	b.do("DELETE", "/skills/"+k1.ID, nil, nil)
}

// An agent may write a skill down, but only the person puts it to use.
func TestAT40_SuggestedSkills(t *testing.T) {
	t.Parallel()
	k := newKit(t, priced)
	b := k.browser()
	h := &heard{}
	k.script(func(_ context.Context, r brain.Request) (brain.Reply, error) {
		h.add(r)
		if round(r) == 0 && strings.Contains(sent(r), "save this") {
			return use("skill.save", m{"name": "Tidy Desk", "about": "Tidies the desk", "text": "Cups first."}), nil
		}
		return says("ok"), nil
	})
	chat := k.chat()
	task := k.until(k.ask(chat, "save this as a skill").ID, "finished")
	if task.Proof != "checked" {
		t.Errorf("proof is %q", task.Proof)
	}
	k.until(k.ask(chat, "next").ID, "finished")
	if strings.Contains(h.last().System, "tidy-desk") {
		t.Error("a suggested skill is used before it was accepted")
	}
	var list []store.Skill
	if b.get("/skills", &list); len(list) != 1 || list[0].State != "suggested" {
		t.Fatalf("%+v", list)
	}
	b.do("PATCH", "/skills/"+list[0].ID, m{"state": "on"}, nil)
	k.until(k.ask(chat, "and now").ID, "finished")
	if !strings.Contains(h.last().System, "tidy-desk: Tidies the desk") {
		t.Error("the accepted skill is missing")
	}
}

// Other people see shared skills only, and cannot change them.
func TestAT40_SkillsOfOtherPeople(t *testing.T) {
	t.Parallel()
	k := newKit(t, priced)
	b := k.browser()
	var own, shared store.Skill
	b.do("POST", "/skills", m{"name": "own-one", "about": "a", "body": "PRIVATE"}, &own)
	b.do("POST", "/skills", m{"name": "for-all", "about": "a", "body": "b", "shared": true}, &shared)
	ravi := store.Person{Name: "Ravi", Role: "member"}
	k.must(k.db.SavePerson(t.Context(), k.owner.ID, &ravi))
	link, err := k.db.NewSignInLink(t.Context(), ravi.ID)
	k.must(err)
	r := k.signIn(b.base, link)
	var list []store.Skill
	if r.get("/skills", &list); len(list) != 1 || list[0].Name != "for-all" {
		t.Fatalf("%+v", list)
	}
	for _, x := range []struct {
		method, path string
		in           m
		code         int
	}{{"GET", "/skills/" + own.ID, nil, 404}, {"PATCH", "/skills/" + shared.ID, m{"body": "evil"}, 403}, {"DELETE", "/skills/" + shared.ID, nil, 403},
		{"POST", "/skills", m{"name": "mine-all", "about": "a", "body": "b", "shared": true}, 403}, {"POST", "/tools/web.read/block", m{"on": true}, 403}} {
		if code, body := r.call(x.method, x.path, x.in); code != x.code {
			t.Errorf("%s %s: %d %s", x.method, x.path, code, body)
		}
	}
	r.do("POST", "/skills/"+shared.ID+"/choose", m{"agent": "", "allowed": false}, nil) // away, for Ravi alone
	if a, _ := k.db.SkillsFor(t.Context(), k.owner.ID, k.agent()); len(a) != 2 {
		t.Error("Ravi's choice changed the owner's skills")
	}
}

// Each level of thinking reaches the service in its own form, the thoughts are
// kept and shown, and local models' marks are taken out of the answer.
func TestAT41_Thinking(t *testing.T) {
	t.Parallel()
	claude := newService(t, true)
	var mu sync.Mutex
	var bodies []string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			w.WriteHeader(404)
			return
		}
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(body))
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		words := []string{"<thi", "nk>I add", " it up.</th", "ink>\n\n", "It is ", "391."}
		if strings.Contains(string(body), `"reasoning_effort":"none"`) {
			words = []string{"391"}
		}
		for _, x := range words {
			c, _ := json.Marshal(m{"choices": []any{m{"delta": m{"content": x}}}})
			fmt.Fprintf(w, "data: %s\n\n", c)
		}
		fmt.Fprint(w, `data: {"choices":[{"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":5}}`+"\n\ndata: [DONE]\n\n")
	}))
	defer other.Close()
	k := newKit(t, fmt.Sprintf(`models:
  claude: { type: claude, model: claude-sonnet-5-6, key: c, url: %q }
  local: { type: openai-style, model: m, url: %q, thinking: medium }
use: { tasks: claude }
`, claude.URL, other.URL+"/v1"))
	k.must(k.keys.Set("c", "k"))
	for _, name := range []string{"claude", "local"} {
		a, err := k.engine.TestModel(t.Context(), k.owner, name)
		if err != nil || a.Thinking != "effort" || !a.ThinkOff {
			t.Fatalf("%s: %+v %v", name, a, err)
		}
	}
	b := k.browser()
	chat := k.chat()
	last := func() string { l := claude.got(); return string(l[len(l)-1]) }
	for level, want := range map[string]string{"high": `"effort":"high"`, "off": `"type":"disabled"`, "": `"type":"adaptive"`} {
		b.do("PATCH", "/chats/"+chat, m{"options": m{"thinking": level}}, nil)
		k.until(k.ask(chat, "hello there").ID, "finished")
		if !strings.Contains(last(), want) || (level == "" && strings.Contains(last(), "effort")) {
			t.Errorf("%q sent %s", level, last())
		}
	}
	// The model's own setting, then the agent's, then the chat's.
	b.do("PATCH", "/chats/"+chat, m{"options": m{"model": "local"}}, nil)
	x := k.until(k.ask(chat, "hello there").ID, "finished")
	mu.Lock()
	body := bodies[len(bodies)-1]
	mu.Unlock()
	if !strings.Contains(body, `"reasoning_effort":"medium"`) {
		t.Error(body)
	}
	var story struct {
		Steps    []struct{ Thinking string }
		Messages []store.Message
	}
	b.get("/tasks/"+x.ID, &story)
	if story.Steps[0].Thinking != "I add it up." || story.Messages[1].Text != "It is 391." {
		t.Errorf("%+v", story)
	}
	a, err := k.db.Agent(t.Context(), k.owner.ID, "")
	k.must(err)
	b.do("PATCH", "/agents/"+a.ID, m{"thinking": "low"}, nil)
	k.until(k.ask(chat, "hello there").ID, "finished")
	mu.Lock()
	body = bodies[len(bodies)-1]
	mu.Unlock()
	if !strings.Contains(body, `"reasoning_effort":"low"`) {
		t.Error(body)
	}
	if code, _ := b.call("PATCH", "/chats/"+chat, m{"options": m{"thinking": "wild"}}); code != 422 {
		t.Error("an unknown level was accepted")
	}
}

// A chat can be summed up by hand, and the person can correct the summary.
func TestAT42_TidyAChat(t *testing.T) {
	t.Parallel()
	k := newKit(t, priced)
	b := k.browser()
	h := &heard{}
	k.script(func(_ context.Context, r brain.Request) (brain.Reply, error) {
		h.add(r)
		if strings.HasPrefix(r.System, "Summarise a chat") {
			return says("They like TEAL walls."), nil
		}
		return says("noted"), nil
	})
	chat := k.chat()
	if code, _ := b.call("POST", "/chats/"+chat+"/tidy", m{}); code != 409 {
		t.Error("an empty chat was summed up")
	}
	k.until(k.ask(chat, "I like ORIGINAL teal walls").ID, "finished")
	before := k.month()
	b.do("POST", "/chats/"+chat+"/tidy", m{"focus": "the colour"}, nil)
	if !strings.Contains(sent(h.last()), "the colour") || k.month() <= before {
		t.Error("the wish was not passed on, or the cost was not counted")
	}
	var s engine.ChatState
	if b.get("/chats/"+chat+"/state", &s); s.Summary != "They like TEAL walls." || s.Hidden != 2 || s.Most == 0 {
		t.Errorf("%+v", s)
	}
	next := func() string { k.until(k.ask(chat, "go on").ID, "finished"); return sent(h.last()) }
	if got := next(); !strings.Contains(got, "TEAL") || strings.Contains(got, "ORIGINAL") {
		t.Error("the summary does not stand for the chat")
	}
	b.do("PUT", "/chats/"+chat+"/summary", m{"text": "They like PINK walls."}, nil)
	if got := next(); !strings.Contains(got, "PINK") || strings.Contains(got, "TEAL") {
		t.Error("the correction does not count")
	}
	b.do("PUT", "/chats/"+chat+"/summary", m{"text": ""}, nil)
	if got := next(); !strings.Contains(got, "ORIGINAL") || strings.Contains(got, "PINK walls.\\n</from>") {
		t.Error("the whole chat does not count again")
	}
}

// A task with very many results goes on with a summary of its first part, and
// keeps its last result, its proofs and the addresses it has seen.
func TestAT42_LongTask(t *testing.T) {
	t.Parallel()
	k := newKit(t, strings.Replace(priced, "input: 20, output: 20", "input: 0.01, output: 0.01", 1)+"limits: { steps: 200, task: 5, month: 100 }\n")
	dir := k.share(true)
	for i := range 80 {
		k.must(os.WriteFile(filepath.Join(dir, fmt.Sprintf("big%d.txt", i)), []byte(fmt.Sprintf("File %d. https://seen.example/page\n", i)+strings.Repeat("many words here ", 700)), 0o600))
	}
	h := &heard{}
	most, sums := 0, 0
	k.script(func(_ context.Context, r brain.Request) (brain.Reply, error) {
		h.add(r)
		if strings.HasPrefix(r.System, "An assistant is in the middle") {
			sums++
			return says("SUMMARY: read the file many times. See https://seen.example/page"), nil
		}
		most = max(most, r.Size())
		n := len(h.list)
		if n > 70 {
			return says("Done. See https://seen.example/page"), nil
		}
		if n == 1 {
			return use("file.write", m{"path": filepath.Join(dir, "new.txt"), "text": "x"}), nil
		}
		return use("file.read", m{"path": filepath.Join(dir, fmt.Sprintf("big%d.txt", n))}), nil
	})
	x := k.until(k.ask(k.chat(), "read it again and again").ID, "finished")
	if x.Outcome != "done" || sums == 0 || most > 400_000 || x.Proof != "checked" {
		t.Fatalf("%+v, %d summaries, at most %d bytes", x, sums, most)
	}
	last := h.last()
	if !strings.Contains(sent(last), "SUMMARY: read the file") || !strings.Contains(sent(last), "again and again") {
		t.Error("the summary or the request is missing")
	}
	list, err := k.db.TaskMessages(t.Context(), k.owner.ID, x.ID)
	k.must(err)
	for _, m := range list {
		if m.Sender == "cairn" {
			t.Error("a known address is called unknown:", m.Text)
		}
	}
}

// What the person chooses for a chat holds for every step in it, whatever the
// model tries, and for teammates too.
func TestAT43_ChoicesForAChat(t *testing.T) {
	t.Parallel()
	k := newKit(t, priced)
	b := k.browser()
	dir := k.share(true)
	file := filepath.Join(dir, "a.txt")
	mate := k.agentNamed("Mate", "Helps.")
	lead := k.agentNamed("Lead", "Leads.", func(a *store.Agent) { a.Team = []string{mate.ID} })
	k.script(func(_ context.Context, r brain.Request) (brain.Reply, error) {
		switch {
		case round(r) > 0:
			return says("tried"), nil
		case strings.Contains(r.System, "Leads.") && strings.Contains(r.Turns[len(r.Turns)-1].Text, "ask the mate"):
			return use("team.ask", m{"agent": "Mate", "request": "write it"}), nil
		}
		return use("file.write", m{"path": file, "text": "x"}), nil
	})
	chat := k.chatWith(k.owner.ID, lead.ID)
	try := func(words, reason string) {
		t.Helper()
		x := k.until(k.ask(chat, words).ID, "finished")
		if _, err := os.Stat(file); err == nil {
			t.Fatalf("%s: the file was written", words)
		}
		if got := k.action(x.ID).Reason; got != reason {
			t.Errorf("%s: %q", words, got)
		}
	}
	b.do("PATCH", "/chats/"+chat, m{"options": m{"look_only": true}}, nil)
	try("write it", "no_ability")
	try("ask the mate to do it", "team_failed")
	b.do("PATCH", "/chats/"+chat, m{"options": m{"off": []string{"file.*"}}}, nil)
	try("write it", "no_ability")
	var v engine.View
	b.get("/agents/"+lead.ID+"/sees?chat="+chat, &v)
	for _, x := range v.Tools {
		if strings.HasPrefix(x.Name, "file.") && x.State != "not_here" {
			t.Errorf("%+v", x)
		}
	}
	b.do("PATCH", "/chats/"+chat, m{"options": m{}}, nil)
	k.until(k.ask(chat, "write it").ID, "finished")
	if _, err := os.Stat(file); err != nil {
		t.Error("the choice did not end")
	}

	// Rename, pin, download, delete.
	b.do("PATCH", "/chats/"+chat, m{"title": "  My plans ", "pinned": true}, nil)
	var list []store.Chat
	if b.get("/chats", &list); list[0].Title != "My plans" || !list[0].Pinned {
		t.Errorf("%+v", list)
	}
	if code, body := b.call("GET", "/chats/"+chat+"/file", nil); code != 200 || !strings.Contains(string(body), "write it") {
		t.Errorf("%d %s", code, body)
	}
	b.do("DELETE", "/chats/"+chat, nil, nil)
	if b.get("/chats", &list); len(list) != 0 {
		t.Error("the chat is still listed")
	}
	if code, _ := b.call("POST", "/chats/"+chat+"/messages", m{"text": "hello"}); code != 404 {
		t.Error("a deleted chat accepts messages")
	}
}

// What the page shows is exactly what the AI gets.
func TestAT43_TheViewIsTheTruth(t *testing.T) {
	t.Parallel()
	k := newKit(t, priced)
	b := k.browser()
	a := k.agentNamed("Mira", "Calm as a lake.", func(a *store.Agent) { a.Abilities = []string{"memory.*", "web.read"} })
	b.do("POST", "/skills", m{"name": "some-skill", "about": "Does something", "body": "b"}, nil)
	b.do("PUT", "/profile", m{"agent_id": a.ID, "call_me": "Captain"}, nil)
	h := &heard{}
	k.script(func(_ context.Context, r brain.Request) (brain.Reply, error) { h.add(r); return says("ok"), nil })
	k.until(k.ask(k.chatWith(k.owner.ID, a.ID), "hello").ID, "finished")
	var v engine.View
	b.get("/agents/"+a.ID+"/sees", &v)
	got := h.last()
	want := brain.Unwrap("cairn", "rules", got.System)
	if len(v.Parts) != len(want) || !strings.Contains(got.System, "Captain") {
		t.Fatalf("%d parts, not %d", len(v.Parts), len(want))
	}
	for i := range want {
		if v.Parts[i].Part != want[i] {
			t.Errorf("part %d differs:\n%+v\n%+v", i, v.Parts[i].Part, want[i])
		}
	}
	has := map[string]bool{}
	for _, x := range v.Tools {
		has[strings.ReplaceAll(x.Name, ".", "__")] = x.State == "has"
	}
	for _, x := range got.Tools {
		if !has[x.Name] {
			t.Errorf("%s is sent but not shown", x.Name)
		}
		delete(has, x.Name)
	}
	for name, on := range has {
		if on && name != "ask__owner" && name != "result__read" && name != "skill__read" {
			t.Errorf("%s is shown but not sent", name)
		}
	}
	b.do("POST", "/tools/web.read/block", m{"on": true}, nil)
	var tools []struct {
		Name    string
		Blocked bool
		Agents  []string
	}
	b.get("/tools", &tools)
	for _, x := range tools {
		if x.Blocked != (x.Name == "web.read") {
			t.Errorf("%+v", x)
		}
	}
	b.do("POST", "/tools/web.read/block", m{"on": false}, nil)
}

// The same commands work on the page and on the phone.
func TestAT44_Commands(t *testing.T) {
	t.Parallel()
	g := newTelegram(t)
	k := newKit(t, strings.Replace(priced, "use:", "  second: { type: practice, model: second-model }\nuse:", 1), func(o *app.Options) { o.Telegram = g.URL })
	b := k.browser()
	k.script(func(_ context.Context, r brain.Request) (brain.Reply, error) {
		if strings.HasPrefix(r.System, "Summarise a chat") {
			return says("SHORT"), nil
		}
		return says("an answer"), nil
	})
	b.do("POST", "/skills", m{"name": "good-skill", "about": "Is good", "body": "b"}, nil)
	type answer struct {
		Known   bool
		Text    string
		Choices []engine.Choice
		Chat    string
	}
	chat := k.chat()
	do := func(words string) (a answer) {
		t.Helper()
		b.do("POST", "/commands", m{"chat": chat, "text": words}, &a)
		return
	}
	for _, c := range engine.Commands("en") {
		if c.Name == "new" || c.Name == "stopall" {
			continue
		}
		if a := do("/" + c.Name); !a.Known || a.Text == "" || strings.Contains(a.Text, "{") {
			t.Errorf("/%s: %+v", c.Name, a)
		}
	}
	do("/look off")
	for words, want := range map[string]string{"/think high": "a lot", "/model second": "second-model", "/remember I like tea": "remember", "/memory": "", "/skills": "/good_skill", "/nothere": "no command /nothere", "/COST": "Today"} {
		if a := do(words); !a.Known || !strings.Contains(a.Text, want) {
			t.Errorf("%s: %+v", words, a)
		}
	}
	if c, _ := k.db.Chat(t.Context(), k.owner.ID, chat); c.Options.Thinking != "high" || c.Options.Model != "second" || c.Options.LookOnly {
		t.Errorf("%+v", c.Options)
	}
	for _, words := range []string{"/good-skill go", "/home/me is full", "/usr is a folder", "hello"} {
		if a := do(words); a.Known {
			t.Errorf("%q is not a command: %+v", words, a)
		}
	}
	if a := do("/memory"); !strings.Contains(a.Text, "I like tea") {
		t.Error(a.Text)
	}

	k.phone(g, b, 55)
	g.write(55, "hello")
	g.wait(t, "an answer")
	g.write(55, "/think")
	menu, _ := json.Marshal(g.wait(t, "How long should the AI think"))
	if !strings.Contains(string(menu), "x:/think max") {
		t.Error(string(menu))
	}
	g.push(m{"callback_query": m{"id": "q", "from": m{"id": 55}, "data": "x:/think max"}})
	g.wait(t, "Thinking in this chat: as much as possible")
	g.push(m{"callback_query": m{"id": "q", "from": m{"id": 66}, "data": "x:/stopall"}}) // a stranger
	g.write(55, "/compact")
	g.wait(t, "The AI now gets the summary")
	g.write(55, "/help")
	g.wait(t, "/tidy  Sum up this chat")
	if g.count("Everything is stopped") != 0 {
		t.Error("a stranger stopped everything")
	}
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		g.mu.Lock()
		all := fmt.Sprint(g.sent)
		g.mu.Unlock()
		if strings.Contains(all, "command:good_skill") {
			break
		}
		if time.Now().After(end) {
			t.Error("the menu does not have the skill")
			break
		}
	}
}
