package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"cairn/internal/brain"
	"cairn/internal/gate"
	"cairn/internal/hands"
	"cairn/internal/jobs"
	"cairn/internal/proof"
	"cairn/internal/store"
)

type ownIn struct {
	Fact, Words, Text, Path, File, Name, Request string
	Names                                        []string
	Step, From                                   int
	Rule, Watch, Part                            string
	OnlyMe                                       bool `json:"only_this_agent"`
}

func own(in json.RawMessage) (v ownIn) { _ = json.Unmarshal(in, &v); return }

// dayStart is the beginning of today for one person.
func (r *run) dayStart() int64 {
	n := time.Now().In(r.settings.Zone())
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, n.Location()).UnixMilli()
}

// ownTools are the abilities that belong to Cairn itself.
func (e *Engine) ownTools(r *run) []*hands.Tool {
	P, O := hands.P, hands.Object
	out := []*hands.Tool{
		{Name: "ask.owner", Kind: gate.Look, Enabled: r.task.Parent == "" && r.task.ReplayOf == "",
			About:  "Ask the person one short question and wait for the answer. Only when you cannot go on without it.",
			Schema: O("question", map[string]any{"question": P("string", "One question"), "choices": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "maxItems": 5}})},
		{Name: "result.read", Kind: gate.Look, Enabled: true, Outside: true, Private: true,
			About:  "Read more of a long result or of an attached file.",
			Schema: O("from", map[string]any{"step": P("integer", "Step number given with the result"), "file": P("string", "Or the id of an attached file"), "from": P("integer", "Character to start at")}),
			Run: func(ctx context.Context, _ *hands.Env, in json.RawMessage) (hands.Result, error) {
				return e.more(ctx, r, own(in))
			}},
		{Name: "memory.save", Kind: gate.Undoable, Enabled: r.task.ReplayOf == "",
			About:  "Remember a lasting fact about the person or their wishes. If they asked for it, it counts at once. Otherwise it is a suggestion they must accept. Never save secrets, or things that only matter today.",
			Schema: O("fact", map[string]any{"fact": P("string", "One fact in one sentence that is clear on its own"), "only_this_agent": P("boolean", "True if other agents should not use it")}),
			Run: func(ctx context.Context, _ *hands.Env, in json.RawMessage) (hands.Result, error) {
				return e.remember(ctx, r, own(in))
			}},
		{Name: "memory.find", Kind: gate.Look, Enabled: true, Private: true,
			About:  "Find what the person told you to remember.",
			Schema: O("words", map[string]any{"words": P("string", "Whole words to look for")}),
			Run: func(ctx context.Context, _ *hands.Env, in json.RawMessage) (hands.Result, error) {
				list, err := e.Store.Facts(ctx, r.person.ID, r.agent.ID, own(in).Words, 20)
				if err != nil {
					return hands.Result{}, err
				}
				var b strings.Builder
				for _, m := range list {
					fmt.Fprintf(&b, "- %s (saved %s)\n", m.Fact, time.UnixMilli(m.CreatedAt).In(r.settings.Zone()).Format("2 Jan 2006"))
				}
				if b.Len() == 0 {
					return hands.Result{Text: "Nothing is remembered about this."}, nil
				}
				return hands.Result{Text: b.String()}, nil
			}},
		{Name: "chat.find", Kind: gate.Look, Enabled: true, Private: true,
			About:  "Find words in earlier chats with this person.",
			Schema: O("words", map[string]any{"words": P("string", "Whole words to look for")}),
			Run: func(ctx context.Context, _ *hands.Env, in json.RawMessage) (hands.Result, error) {
				list, err := e.Store.Search(ctx, r.person.ID, "message", own(in).Words, false, 10)
				if err != nil {
					return hands.Result{}, err
				}
				var b strings.Builder
				for _, h := range list {
					fmt.Fprintf(&b, "- %s\n", cut(strings.Join(strings.Fields(h.Text), " "), 400))
				}
				if b.Len() == 0 {
					return hands.Result{Text: "Nothing was found."}, nil
				}
				return hands.Result{Text: b.String()}, nil
			}},
		{Name: "job.add", Kind: gate.Careful, Enabled: r.task.Parent == "" && r.task.ReplayOf == "",
			About: "Set up work that starts by itself at set times, or when a web page or file changes. For a reminder, let the request say what to remind of.",
			Schema: O("name rule request", map[string]any{"name": P("string", "Short name"), "rule": P("string", "Five-part time rule in the person's time zone, for example 0 8 * * 1-5"),
				"request": P("string", "What to do each time, written as a request to you"), "watch": P("string", "Web address or shared file to check. The request then runs only when it changed"),
				"part": P("string", "Only watch the lines with these words")}),
			Card: func(_ *hands.Env, in json.RawMessage) []hands.Field {
				j := own(in)
				out := []hands.Field{{Name: "name", Value: j.Name}, {Name: "when", Value: jobs.Say(j.Rule, r.settings.Helper.Language, r.settings.Zone())}, {Name: "request", Value: j.Request}}
				if j.Watch != "" {
					out = append(out, hands.Field{Name: "watch", Value: j.Watch})
				}
				return out
			},
			Run: func(ctx context.Context, env *hands.Env, in json.RawMessage) (hands.Result, error) {
				q := own(in)
				j := store.Job{Person: r.person.ID, Agent: r.agent.ID, Name: q.Name, Ask: q.Request, Rule: q.Rule, Watch: q.Watch, WatchPart: q.Part, IfMissed: "run_late", CostLimit: r.task.CostLimit}
				if code := jobs.Prepare(&j, env, time.Now()); code != "" {
					return hands.Result{Failed: true, Reason: code, Text: "This job cannot be set up: " + code}, nil
				}
				if err := e.Store.SaveJob(ctx, &j); err != nil {
					return hands.Result{}, err
				}
				e.Live.Publish(r.person.ID, "jobs.changed", nil)
				_, err := e.Store.Job(ctx, r.person.ID, j.ID)
				res := hands.Result{Looked: true, Undo: "job:" + j.ID, Text: "The job is set up. Next time: " + stamp(r.settings, j.NextRun)}
				if err == nil {
					res.Found = proof.Happened
				}
				return res, nil
			}},
		{Name: "message.owner", Kind: gate.Look, Message: true, Enabled: r.task.Parent == "" && r.task.ReplayOf == "",
			About:  "Send the person a short message while you are still working. Your final answer is sent anyway.",
			Schema: O("text", map[string]any{"text": P("string", "The message")}),
			Run: func(ctx context.Context, _ *hands.Env, in json.RawMessage) (hands.Result, error) {
				m, err := e.Store.AddNote(ctx, r.person.ID, r.task.ChatID, r.task.ID, own(in).Text, r.settings.Keep.TextDays)
				if err != nil {
					return hands.Result{}, err
				}
				e.Live.Publish(r.person.ID, "message.added", m)
				return hands.Result{Text: "The message is in the chat.", Reference: m.ID}, nil
			}},
		{Name: "file.give", Kind: gate.Look, Enabled: true, Private: true,
			About:  "Give the person a file from a shared folder, together with your answer.",
			Schema: O("path", map[string]any{"path": P("string", "Path of the file")}),
			Place:  hands.PlaceToLook,
			Run: func(ctx context.Context, env *hands.Env, in json.RawMessage) (hands.Result, error) {
				b, name, res := env.ReadFile(own(in).Path)
				if res != nil {
					return *res, nil
				}
				f, err := e.Store.SaveFile(ctx, r.person.ID, name, typeOf(name, b), "helper", b, r.settings.Keep.TextDays)
				return hands.Result{Files: []store.File{f}}, err
			}},
		{Name: "file.keep", Kind: gate.Undoable, Enabled: true, Repeatable: true,
			About:  "Save an attached file or picture into a shared folder.",
			Schema: O("file path", map[string]any{"file": P("string", "Id of the attached file"), "path": P("string", "Where to save it, with a file name")}),
			Place:  hands.PlaceToChange,
			Run: func(ctx context.Context, env *hands.Env, in json.RawMessage) (hands.Result, error) {
				q := own(in)
				b, _, _, _, err := e.Store.Content(ctx, r.person.ID, q.File)
				if err != nil {
					return hands.Result{Failed: true, Reason: "not_there", Text: "There is no attached file with this id."}, nil
				}
				return env.WriteFile(q.Path, b)
			}},
	}
	out = append(out, e.skillTools(r)...)
	if len(e.team(context.Background(), r)) > 0 {
		out = append(out, &hands.Tool{Name: "team.ask", Kind: gate.Look, Enabled: r.task.ReplayOf == "",
			About:  "Give one part of the work to another agent and wait for its answer. Ask several at once when the parts do not depend on each other.",
			Schema: O("agent request", map[string]any{"agent": P("string", "Name of the agent"), "request": P("string", "Everything it needs to know, and what to give back")})})
	}
	out = append(out,
		&hands.Tool{Name: "ability.details", Kind: gate.Look, Enabled: true, About: "Load how to use abilities from the list of more abilities.",
			Schema: O("names", map[string]any{"names": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "minItems": 1, "maxItems": 10}}),
			Run: func(_ context.Context, _ *hands.Env, in json.RawMessage) (hands.Result, error) {
				var b strings.Builder
				for _, n := range own(in).Names {
					if t := r.tool(n); t != nil && t.Enabled {
						fmt.Fprintf(&b, "%s\n%s\nInput: %s\n\n", t.Name, t.About, jsonOf(t.Schema))
					} else {
						fmt.Fprintf(&b, "%s: there is no such ability.\n\n", n)
					}
				}
				return hands.Result{Text: b.String()}, nil
			}},
		&hands.Tool{Name: "ability.use", Kind: gate.Look, Enabled: true, About: "Use an ability from the list of more abilities. Load its details first.",
			Schema: O("name input", map[string]any{"name": P("string", "Name from the list"), "input": map[string]any{"type": "object"}}),
			Run: func(context.Context, *hands.Env, json.RawMessage) (hands.Result, error) {
				return hands.Result{Failed: true, Reason: "bad_input", Text: "Name an ability from the list."}, nil
			}})
	return out
}

func typeOf(name string, b []byte) string {
	if p := hands.AsPicture(b); p != nil {
		return p.Type
	}
	if t := map[string]string{".pdf": "application/pdf", ".txt": "text/plain", ".md": "text/markdown", ".csv": "text/csv", ".ics": "text/calendar",
		".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document", ".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"}[strings.ToLower(filepath.Ext(name))]; t != "" {
		return t
	}
	return "application/octet-stream"
}

// TypeOf names the kind of a file by its content, never by what a sender claims.
func TypeOf(name string, b []byte) string { return typeOf(name, b) }

func (e *Engine) more(ctx context.Context, r *run, q ownIn) (hands.Result, error) {
	body := ""
	if q.File != "" {
		b, name, _, _, err := e.Store.Content(ctx, r.person.ID, q.File)
		if err != nil {
			return hands.Result{Failed: true, Reason: "not_there", Text: "There is no attached file with this id."}, nil
		}
		if pic := hands.AsPicture(b); pic != nil {
			return hands.Result{Picture: pic}, nil
		}
		if body, err = hands.TextOf(name, b); err != nil {
			return hands.Result{Failed: true, Reason: "unreadable", Text: err.Error()}, nil
		}
	} else {
		steps, err := e.Store.Steps(ctx, r.task.ID)
		if err != nil {
			return hands.Result{}, err
		}
		for _, p := range steps {
			if p.Position == q.Step && p.Kind == "action" && p.OutputID != "" {
				b, _, _, _, err := e.Store.Content(ctx, r.person.ID, p.OutputID)
				if err != nil {
					return hands.Result{}, err
				}
				body = string(b)
			}
		}
	}
	if q.From < 0 || q.From >= len(body) {
		return hands.Result{Failed: true, Reason: "bad_input", Text: "There is nothing at this place."}, nil
	}
	for q.From > 0 && body[q.From]&0xC0 == 0x80 {
		q.From--
	}
	part := cut(body[q.From:], mostResult-200)
	if left := len(body) - q.From - len(part); left > 0 {
		part += fmt.Sprintf("\n[%d more characters, from %d]", left, q.From+len(part))
	}
	return hands.Result{Text: part}, nil
}

// asksToRemember reports whether the person's own words ask for it.
func asksToRemember(words string) bool {
	words = strings.ToLower(words)
	for _, w := range []string{"remember", "don't forget", "do not forget", "note that", "keep in mind", "याद रख", "याद रखें", "मत भूल", "ध्यान रख", "yaad rakh"} {
		if strings.Contains(words, w) {
			return true
		}
	}
	return false
}

func (e *Engine) remember(ctx context.Context, r *run, q ownIn) (hands.Result, error) {
	fact := strings.TrimSpace(q.Fact)
	if fact == "" || len(fact) > 1000 {
		return hands.Result{Failed: true, Reason: "bad_input", Text: "Give one short fact."}, nil
	}
	m := store.Memory{Fact: fact, State: "suggested", Origin: "helper", SourceTask: r.task.ID}
	if q.OnlyMe {
		m.Agent = r.agent.ID
	}
	limit := 3
	switch {
	case r.task.Marked:
		m.Origin = "outside"
	case asksToRemember(r.own.Text) && r.task.Parent == "" && r.task.JobID == "":
		m.State, m.Origin, limit = "accepted", "owner", 0
	}
	// Two facts that share most of their words may contradict each other.
	near, err := e.Store.Facts(ctx, r.person.ID, r.agent.ID, fact, 5)
	if err != nil {
		return hands.Result{}, err
	}
	for _, x := range near {
		if strings.EqualFold(x.Fact, fact) {
			return hands.Result{Text: "This is already remembered.", Looked: true, Found: proof.Happened}, nil
		}
		if m.Conflicts == "" && alike(x.Fact, fact) {
			m.Conflicts = x.ID
			m.State = "suggested" // the person chooses between the two
		}
	}
	if err := e.Store.SaveMemory(ctx, r.person.ID, &m, limit, r.dayStart()); err == store.ErrTooMany {
		return hands.Result{Failed: true, Reason: "too_many_suggestions", Text: "Enough was suggested today. Do not try again."}, nil
	} else if err != nil {
		return hands.Result{}, err
	}
	e.Live.Publish(r.person.ID, "memory.changed", nil)
	res := hands.Result{Looked: true, Undo: "memory:" + m.ID, Text: "Saved. It counts from now on."}
	if m.State == "suggested" {
		res.Text = "Suggested. It is not used until the person accepts it on the Memory page."
		if m.Conflicts != "" {
			res.Text = "This differs from something already remembered. The person will choose on the Memory page."
		}
	}
	list, err := e.Store.Memories(ctx, r.person.ID)
	if err != nil {
		return res, err
	}
	res.Found = proof.DidNotHappen
	for _, x := range list {
		if x.ID == m.ID {
			res.Found = proof.Happened
		}
	}
	return res, nil
}

// alike reports whether two facts are about the same thing.
func alike(a, b string) bool {
	set := func(s string) map[string]bool {
		m := map[string]bool{}
		for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return strings.ContainsRune(" .,;:!?\"'()-", r) }) {
			if len([]rune(w)) > 2 {
				m[w] = true
			}
		}
		return m
	}
	x, y := set(a), set(b)
	both := 0
	for w := range x {
		if y[w] {
			both++
		}
	}
	small := min(len(x), len(y))
	return small > 1 && both*10 >= small*6
}

// unwrapped splits a turn into the source and text of each piece.
func unwrapped(s string) [][2]string {
	var out [][2]string
	for _, p := range brain.Unwrap("owner", "message", s) {
		out = append(out, [2]string{p.Source, p.Text})
	}
	return out
}

// Offer describes an ability for the page.
type Offer struct {
	Name    string `json:"name"`
	About   string `json:"about"`
	Kind    string `json:"kind"`
	Enabled bool   `json:"enabled"`
	Service string `json:"service,omitempty"`
}

// Offers lists every ability a person's agents could have.
func (e *Engine) Offers(ctx context.Context, person store.Person) ([]Offer, error) {
	r := &run{person: person, agent: store.Agent{Abilities: []string{"*"}}, settings: e.Settings()}
	list, err := e.toolsFor(ctx, r)
	if err != nil {
		return nil, err
	}
	out := []Offer{}
	for _, t := range list {
		if slices.Contains(always, t.Name) {
			continue
		}
		o := Offer{Name: t.Name, About: t.About, Kind: t.Kind, Enabled: t.Enabled}
		if t.ModelWords != nil && t.Schema != nil && t.Card == nil && t.Private && t.Outside {
			o.Service, _, _ = strings.Cut(t.Name, ".")
		}
		out = append(out, o)
	}
	return out, nil
}
