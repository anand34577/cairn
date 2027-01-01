package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"cairn/internal/config"
	"cairn/internal/engine"
	"cairn/internal/hands"
	"cairn/internal/jobs"
	"cairn/internal/plugins"
	"cairn/internal/store"
	"cairn/internal/text"
)

type (
	req = *http.Request
	who = store.Session
)

const (
	mostFile   = 20 << 20
	returnPath = "/api/v1/oauth/return"
)

// ok runs something that answers only whether it worked.
func ok(fn func(s *Server, r req, w who) error) func(*Server, req, who) (any, error) {
	return func(s *Server, r req, w who) (any, error) { return nil, fn(s, r, w) }
}

func moreRoutes() []route {
	return []route{
		// Files
		{Method: "POST", Path: "/files", Summary: "Upload a file. Its name goes in the header X-File-Name, URL-encoded", most: mostFile, run: upload},
		{Method: "GET", Path: "/files/{id}", Summary: "Download a file", raw: download},
		{Method: "POST", Path: "/listen", Summary: "Turn speech into text", most: mostFile, run: func(s *Server, r req, w who) (any, error) {
			b, err := io.ReadAll(r.Body)
			if err != nil {
				return nil, err
			}
			words, err := s.Engine.Listen(r.Context(), w.Person, "voice.webm", b)
			return map[string]string{"text": words}, voiceError(err)
		}},

		// Tasks
		{Method: "POST", Path: "/tasks/{id}/again", Summary: "Run a task again without real actions, with other instructions or another model", run: func(s *Server, r req, w who) (any, error) {
			var in store.Replay
			if err := read(r, &in); err != nil {
				return nil, err
			}
			if _, known := s.Config.Current().Models[in.Model]; in.Model != "" && !known {
				return nil, fail(400, "bad_request")
			}
			return s.Engine.Rerun(r.Context(), w.Person.ID, r.PathValue("id"), in)
		}},
		{Method: "GET", Path: "/tasks/{id}/handover", Summary: "A note with what is done and what is left", run: handover},
		{Method: "GET", Path: "/tasks/{id}/history", Summary: "The saved history of one task", run: func(s *Server, r req, w who) (any, error) {
			return s.Store.TaskHistory(r.Context(), w.Person.ID, r.PathValue("id"))
		}},
		{Method: "POST", Path: "/tasks/{id}/case", Summary: "Keep a task as a test case, or stop keeping it", run: ok(func(s *Server, r req, w who) error {
			var in struct{ On bool }
			if err := read(r, &in); err != nil {
				return err
			}
			return s.Store.SaveCase(r.Context(), w.Person.ID, r.PathValue("id"), in.On, s.Config.Current().Keep.TextDays)
		})},
		{Method: "GET", Path: "/cases", Summary: "List saved test cases", run: func(s *Server, r req, w who) (any, error) {
			return s.Store.SavedCases(r.Context(), w.Person.ID)
		}},
		{Method: "DELETE", Path: "/tasks/{id}/content", Summary: "Forget the text of a task", run: ok(func(s *Server, r req, w who) error {
			return s.Store.ForgetTask(r.Context(), w.Person.ID, r.PathValue("id"))
		})},
		{Method: "GET", Path: "/steps/{id}/why", Summary: "What is recorded about a step: the rule, the answer, and what had been read", run: why},
		{Method: "GET", Path: "/steps/{id}/result", Summary: "The whole result of a step", run: func(s *Server, r req, w who) (any, error) {
			p, err := s.Store.Step(r.Context(), w.Person.ID, r.PathValue("id"))
			if err != nil {
				return nil, err
			}
			b, _, kind, origin, err := s.Store.Content(r.Context(), w.Person.ID, p.OutputID)
			if err != nil {
				return nil, err
			}
			out := map[string]any{"type": kind, "origin": origin, "file": p.OutputID}
			if !strings.HasPrefix(kind, "image/") {
				out["text"] = strings.ToValidUTF8(string(b), "")
			}
			return out, nil
		}},
		{Method: "POST", Path: "/steps/{id}/undo", Summary: "Undo an action", run: ok(func(s *Server, r req, w who) error {
			return s.Engine.UndoStep(r.Context(), w.Person.ID, r.PathValue("id"))
		})},
		{Method: "GET", Path: "/search", Summary: "Find words in tasks, messages, files and memory", run: search},

		// Approvals
		{Method: "GET", Path: "/approvals", Summary: "List approvals that wait for an answer", run: func(s *Server, r req, w who) (any, error) { return approvalList(s, r, w) }},
		{Method: "POST", Path: "/approvals/{id}", Summary: "Answer an approval: yes, yes_task, no or change", run: ok(func(s *Server, r req, w who) error {
			var in struct {
				Say, Change, Phrase string
				PerDay              int   `json:"per_day"`
				Until               int64 `json:"until"`
			}
			if err := read(r, &in); err != nil {
				return err
			}
			if !slices.Contains([]string{"yes", "yes_task", "no", "change"}, in.Say) || (in.Say == "change" && strings.TrimSpace(in.Change) == "") {
				return fail(400, "bad_request")
			}
			return s.Engine.Reply(r.Context(), w.Person.ID, r.PathValue("id"), engine.Answer{Say: in.Say, Change: in.Change, Phrase: in.Phrase, On: "web", PerDay: in.PerDay, Until: in.Until})
		})},
		{Method: "GET", Path: "/permissions", Summary: "List standing permissions", run: func(s *Server, r req, w who) (any, error) { return s.Store.Permissions(r.Context(), w.Person.ID) }},
		{Method: "DELETE", Path: "/permissions/{id}", Summary: "End a standing permission", run: ok(func(s *Server, r req, w who) error {
			return s.Store.RemovePermission(r.Context(), w.Person.ID, r.PathValue("id"))
		})},
		{Method: "GET", Path: "/questions", Summary: "List questions from connected services", run: func(s *Server, r req, w who) (any, error) { return s.Services.Questions(w.Person.ID), nil }},
		{Method: "POST", Path: "/questions/{id}", Summary: "Answer a connected service", run: ok(func(s *Server, r req, w who) error {
			var in struct {
				Accept  bool
				Content map[string]any
			}
			if err := read(r, &in); err != nil {
				return err
			}
			return s.Services.Answer(w.Person.ID, r.PathValue("id"), in.Content, in.Accept)
		})},

		// Memory
		{Method: "GET", Path: "/memories", Summary: "List what is remembered, and suggestions", run: func(s *Server, r req, w who) (any, error) { return s.Store.Memories(r.Context(), w.Person.ID) }},
		{Method: "POST", Path: "/memories", Summary: "Remember a fact", run: saveMemory},
		{Method: "PATCH", Path: "/memories/{id}", Summary: "Change or accept a fact", run: saveMemory},
		{Method: "DELETE", Path: "/memories/{id}", Summary: "Forget a fact and the text it came from", run: ok(func(s *Server, r req, w who) error {
			defer s.Live.Publish(w.Person.ID, "memory.changed", nil)
			return s.Store.Forget(r.Context(), w.Person.ID, r.PathValue("id"))
		})},

		// Jobs
		{Method: "GET", Path: "/jobs", Summary: "List jobs and watches", run: jobList},
		{Method: "POST", Path: "/jobs", Summary: "Add a job", run: saveJob},
		{Method: "PATCH", Path: "/jobs/{id}", Summary: "Change or pause a job", run: saveJob},
		{Method: "POST", Path: "/jobs/when", Summary: "Say a time rule in words, with the next times", run: func(s *Server, r req, w who) (any, error) {
			var in struct{ Rule string }
			if err := read(r, &in); err != nil {
				return nil, err
			}
			cfg := s.settingsOf(w.Person)
			next, err := jobs.Next(in.Rule, s.Jobs.Now(), cfg.Zone())
			if err != nil {
				return nil, fail(422, "job_rule")
			}
			return map[string]any{"words": jobs.Say(in.Rule, cfg.Helper.Language, cfg.Zone()), "next": next.UnixMilli()}, nil
		}},
		{Method: "POST", Path: "/jobs/{id}/run", Summary: "Run a job now", run: ok(func(s *Server, r req, w who) error { return s.Jobs.Run(r.Context(), w.Person.ID, r.PathValue("id")) })},
		{Method: "GET", Path: "/jobs/{id}/tasks", Summary: "The history of a job", run: func(s *Server, r req, w who) (any, error) {
			return s.Store.Related(r.Context(), w.Person.ID, "job", r.PathValue("id"), limit(r))
		}},
		{Method: "DELETE", Path: "/jobs/{id}", Summary: "Remove a job", run: ok(func(s *Server, r req, w who) error {
			defer s.Live.Publish(w.Person.ID, "jobs.changed", nil)
			return s.Store.RemoveJob(r.Context(), w.Person.ID, r.PathValue("id"))
		})},

		// Connected services
		{Method: "GET", Path: "/connections", Summary: "List connected services and their abilities", run: connectionList},
		{Method: "POST", Path: "/connections", Summary: "Add a service by address or program", run: addConnection},
		{Method: "PATCH", Path: "/connections/{id}", Summary: "Switch a service on or off, or give it a new key", run: changeConnection},
		{Method: "DELETE", Path: "/connections/{id}", Summary: "Remove a service and its keys", run: ok(removeConnection)},
		{Method: "POST", Path: "/connections/{id}/test", Summary: "Connect now and look at what is offered", run: func(s *Server, r req, w who) (any, error) {
			c, err := s.Store.Connection(r.Context(), w.Person.ID, r.PathValue("id"))
			if err != nil {
				return nil, err
			}
			ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
			defer cancel()
			if err := s.Services.Refresh(ctx, c); err != nil {
				if errors.Is(err, hands.ErrSignIn) {
					return nil, err
				}
				return nil, &failure{status: 502, code: "service_unreachable", details: clip(err.Error(), 300)}
			}
			return connectionView(s, r, w, c.ID)
		}},
		{Method: "POST", Path: "/connections/{id}/sign-in", Summary: "Start signing in to a service. Returns the address to open", run: func(s *Server, r req, w who) (any, error) {
			c, err := s.Store.Connection(r.Context(), w.Person.ID, r.PathValue("id"))
			if err != nil {
				return nil, err
			}
			ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
			defer cancel()
			address, err := s.Services.SignIn(ctx, c)
			if err != nil {
				return nil, &failure{status: 502, code: "service_unreachable", details: clip(err.Error(), 300)}
			}
			if address != "" && !strings.HasPrefix(address, "https://") && !strings.HasPrefix(address, "http://127.0.0.1") && !strings.HasPrefix(address, "http://localhost") {
				return nil, fail(502, "service_unreachable")
			}
			return map[string]string{"address": address}, nil
		}},
		{Method: "POST", Path: "/connections/{id}/abilities", Summary: "Review abilities: kind of action, on or off, and how to check it", run: ok(review)},
		{Method: "POST", Path: "/connections/paste", Summary: "Read settings from another AI tool. Nothing is saved until you add them", run: paste},
		{Method: "GET", Path: "/connections-known", Summary: "The reviewed list of recommended services", run: func(*Server, req, who) (any, error) { return knownServices, nil }},
		{Method: "GET", Path: "/oauth/return", Summary: "Where a service sends you back after signing in", open: true, raw: oauthReturn},

		// Recipes and plugins
		{Method: "GET", Path: "/recipes", Summary: "List ready-made requests", run: func(s *Server, r req, w who) (any, error) {
			list, err := s.Store.Recipes(r.Context(), w.Person.ID)
			lang := s.speaks(w.Person)
			for i := 1; text.All(lang)[fmt.Sprintf("recipe.%d", i)] != ""; i++ {
				k := fmt.Sprintf("recipe.%d", i)
				list = append(list, store.Recipe{ID: k, Name: text.Get(lang, k, nil), Ask: text.Get(lang, k+".ask", nil), Source: "cairn"})
			}
			return list, err
		}},
		{Method: "POST", Path: "/recipes", Summary: "Save a ready-made request", run: func(s *Server, r req, w who) (any, error) {
			var in store.Recipe
			if err := read(r, &in); err != nil {
				return nil, err
			}
			in.ID, in.Source, in.Name, in.Ask = "", "", strings.TrimSpace(in.Name), strings.TrimSpace(in.Ask)
			if in.Name == "" || in.Ask == "" || len(in.Name) > 200 || len(in.Ask) > 20_000 {
				return nil, fail(400, "needs_name")
			}
			return in, s.Store.SaveRecipe(r.Context(), w.Person.ID, &in)
		}},
		{Method: "DELETE", Path: "/recipes/{id}", Summary: "Remove a ready-made request", run: ok(func(s *Server, r req, w who) error {
			return s.Store.RemoveRecipe(r.Context(), w.Person.ID, r.PathValue("id"))
		})},
		{Method: "GET", Path: "/plugins", Summary: "List plugins with everything they bring", need: "owner", run: func(s *Server, r req, w who) (any, error) {
			list, err := s.Store.Plugins(r.Context())
			out := []pluginView{}
			for _, p := range list {
				m, _, err := plugins.Read([]byte(p.Manifest))
				if err == nil {
					out = append(out, pluginView{p, m})
				}
			}
			return out, err
		}},
		{Method: "POST", Path: "/plugins", Summary: "Install a plugin from a plugin.yaml or zip file. It stays off until reviewed", need: "owner", most: 8 << 20, run: func(s *Server, r req, w who) (any, error) {
			b, err := io.ReadAll(r.Body)
			if err != nil {
				return nil, err
			}
			p, m, err := s.Plugins.Install(r.Context(), w.Person.ID, b)
			if err != nil {
				return nil, &failure{status: 422, code: "plugin_bad", details: err.Error()}
			}
			return pluginView{p, m}, nil
		}},
		{Method: "PATCH", Path: "/plugins/{id}", Summary: "Switch a plugin on or off", need: "owner", run: ok(func(s *Server, r req, w who) error {
			var in struct {
				Hash string
				On   bool
			}
			if err := read(r, &in); err != nil {
				return err
			}
			defer s.Live.Publish("", "agents.changed", nil)
			err := s.Plugins.Enable(r.Context(), w.Person.ID, r.PathValue("id"), in.Hash, in.On)
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				return &failure{status: 409, code: "plugin_conflict", details: err.Error()}
			}
			return err
		})},
		{Method: "DELETE", Path: "/plugins/{id}", Summary: "Remove a plugin and what it added", need: "owner", run: ok(func(s *Server, r req, w who) error {
			defer s.Live.Publish("", "agents.changed", nil)
			return s.Plugins.Remove(r.Context(), w.Person.ID, r.PathValue("id"))
		})},
	}
}

type pluginView struct {
	store.Plugin
	Brings plugins.Manifest `json:"brings"`
}

func voiceError(err error) error {
	if err == nil || errors.Is(err, engine.ErrNoVoice) {
		return err
	}
	return &failure{status: 502, code: "voice_failed", details: clip(err.Error(), 200)}
}

// ---- Files ----

func upload(s *Server, r req, w who) (any, error) {
	name, err := url.PathUnescape(r.Header.Get("X-File-Name"))
	if err != nil {
		return nil, fail(400, "bad_request")
	}
	name = path.Base(strings.ReplaceAll(name, "\\", "/"))
	if name == "." || name == "/" {
		name = "file"
	}
	b, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	if len(b) == 0 {
		return nil, fail(400, "empty_file")
	}
	return s.Store.SaveFile(r.Context(), w.Person.ID, clip(name, 200), engine.TypeOf(name, b), "owner", b, s.Config.Current().Keep.TextDays)
}

func download(s *Server, w http.ResponseWriter, r *http.Request, who store.Session) {
	b, name, kind, _, err := s.Store.Content(r.Context(), who.Person.ID, r.PathValue("id"))
	if err != nil {
		s.answerError(w, err)
		return
	}
	h := w.Header()
	// Only pictures are shown. Everything else is saved, so that no file can
	// act as a page of Cairn.
	if slices.Contains([]string{"image/png", "image/jpeg", "image/gif", "image/webp"}, kind) {
		h.Set("Content-Type", kind)
	} else {
		h.Set("Content-Type", "application/octet-stream")
		h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	}
	_, _ = w.Write(b)
}

// ---- Tasks ----

func why(s *Server, r req, w who) (any, error) {
	ctx := r.Context()
	p, err := s.Store.Step(ctx, w.Person.ID, r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	steps, err := s.Store.Steps(ctx, p.TaskID)
	if err != nil {
		return nil, err
	}
	type seen struct {
		Position int    `json:"position"`
		Name     string `json:"name"`
		Place    string `json:"place,omitempty"`
		Outside  bool   `json:"outside"`
	}
	before := []seen{}
	for _, x := range steps {
		if x.Position < p.Position && x.Kind == "action" && x.State == "done" {
			_, _, _, origin, _ := s.Store.Content(ctx, w.Person.ID, x.OutputID)
			before = append(before, seen{x.Position, x.Name, x.Destination, origin == "outside"})
		}
	}
	list, err := s.Store.StepApprovals(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	approvals := []approvalView{}
	for _, a := range list {
		approvals = append(approvals, viewApproval(a))
	}
	out := map[string]any{"step": p, "rule": p.Rule, "read_before": before, "approvals": approvals}
	if id, found := strings.CutPrefix(p.Rule, "standing:"); found {
		out["rule"] = "standing"
		if all, err := s.Store.Permissions(ctx, w.Person.ID); err == nil {
			for _, x := range all {
				if x.ID == id {
					out["permission"] = x
				}
			}
		}
	}
	return out, nil
}

// handover writes a note from saved facts only. No model is asked.
func handover(s *Server, r req, w who) (any, error) {
	ctx := r.Context()
	t, err := s.Store.Task(ctx, w.Person.ID, r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	steps, err := s.Store.Steps(ctx, t.ID)
	if err != nil {
		return nil, err
	}
	messages, err := s.Store.TaskMessages(ctx, w.Person.ID, t.ID)
	if err != nil {
		return nil, err
	}
	lang := s.speaks(w.Person)
	say := func(key string, args map[string]any) string { return text.Get(lang, key, args) }
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", t.Title)
	for _, m := range messages {
		if m.Sender == "owner" {
			fmt.Fprintf(&b, "## %s\n\n%s\n\n", say("ui.you_asked", nil), m.Text)
			break
		}
	}
	var done, open, links []string
	for _, p := range steps {
		if p.Kind != "action" {
			continue
		}
		words := say("ability."+p.Name, nil)
		if strings.HasPrefix(words, "ability.") {
			words = p.Name
		}
		in, _, _, _, _ := s.Store.Content(ctx, w.Person.ID, p.InputID)
		detail := detailOf(in)
		if detail != "" {
			words += ": " + detail
		}
		if strings.HasPrefix(detail, "https://") && p.State == "done" {
			links = append(links, detail)
		}
		line := "- " + words
		switch {
		case p.State == "done" && p.Proof == "":
			done = append(done, line)
		case p.State == "done":
			done = append(done, line+" ("+say("proof."+p.Proof, nil)+")")
		case p.State != "proposed":
			reason := p.State
			if p.Reason != "" {
				reason = say("reason."+p.Reason, nil)
			}
			open = append(open, line+" ("+reason+")")
		}
	}
	part := func(title string, list []string, none string) {
		fmt.Fprintf(&b, "## %s\n\n", title)
		if len(list) == 0 {
			b.WriteString(none + "\n\n")
			return
		}
		b.WriteString(strings.Join(list, "\n") + "\n\n")
	}
	part(say("handover.done", nil), done, say("handover.nothing", nil))
	left := open
	if t.Outcome != "done" {
		reason := say("handover.not_finished", nil)
		if t.Reason != "" {
			reason = say("reason."+t.Reason, nil)
		}
		left = append([]string{"- " + reason}, left...)
	}
	part(say("handover.left", nil), left, say("handover.nothing_left", nil))
	if len(links) > 0 {
		slices.Sort(links)
		part(say("handover.links", nil), slices.Compact(links), "")
	}
	fmt.Fprintf(&b, "http://%s/task/%s\n", s.Addr, t.ID)
	return map[string]string{"text": b.String()}, nil
}

// detailOf picks the one value that says most about an action.
func detailOf(in []byte) string {
	var m map[string]any
	if json.Unmarshal(in, &m) != nil {
		return ""
	}
	for _, k := range []string{"address", "url", "path", "to", "paths", "name", "fact", "words", "command", "subject"} {
		switch v := m[k].(type) {
		case string:
			if v != "" {
				return clip(v, 200)
			}
		case []any:
			var parts []string
			for _, x := range v {
				parts = append(parts, fmt.Sprint(x))
			}
			return clip(strings.Join(parts, ", "), 200)
		}
	}
	return ""
}

func search(s *Server, r req, w who) (any, error) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		return map[string]any{"found": []any{}}, nil
	}
	hits, err := s.Store.Search(r.Context(), w.Person.ID, "", q, true, 40)
	if err != nil {
		return nil, err
	}
	type found struct {
		store.Hit
		Task string `json:"task_id,omitempty"`
		Chat string `json:"chat_id,omitempty"`
	}
	out := []found{}
	for _, h := range hits {
		f := found{Hit: h}
		f.Text = around(h.Text, q)
		switch h.Kind {
		case "message":
			if m, err := s.Store.Message(r.Context(), w.Person.ID, h.Ref); err == nil {
				f.Task, f.Chat = m.TaskID, m.ChatID
			}
		case "task":
			f.Task = h.Ref
		}
		out = append(out, f)
	}
	// Files in shared folders are looked up by name, on the disk itself.
	folders, err := s.Store.Folders(r.Context(), w.Person.ID)
	if err != nil {
		return nil, err
	}
	files := findFiles(r.Context(), folders, q, 20)
	return map[string]any{"found": out, "files": files}, nil
}

func around(s, q string) string {
	words := strings.Fields(strings.ToLower(q))
	at := -1
	if len(words) > 0 {
		at = strings.Index(strings.ToLower(s), words[0])
	}
	if at < 80 || at > len(s) {
		return clip(s, 240)
	}
	return "…" + clip(strings.ToValidUTF8(s[at-60:], ""), 240)
}

func findFiles(ctx context.Context, folders []store.Folder, q string, most int) []string {
	out := []string{}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	q = strings.ToLower(q)
	for _, f := range folders {
		_ = filepath.WalkDir(f.Path, func(p string, d os.DirEntry, err error) error {
			if ctx.Err() != nil || len(out) >= most {
				return filepath.SkipAll
			}
			if err == nil && strings.Contains(strings.ToLower(d.Name()), q) {
				out = append(out, p)
			}
			return nil
		})
	}
	return out
}

// ---- Approvals ----

type approvalView struct {
	store.Approval
	Card json.RawMessage `json:"card,omitempty"`
}

func viewApproval(a store.Approval) approvalView {
	v := approvalView{Approval: a}
	if json.Valid(a.Card) {
		v.Card = a.Card
	}
	return v
}

func approvalList(s *Server, r req, w who) ([]approvalView, error) {
	list, err := s.Store.OpenApprovals(r.Context(), w.Person.ID)
	out := []approvalView{}
	for _, a := range list {
		out = append(out, viewApproval(a))
	}
	return out, err
}

// ---- Memory ----

func saveMemory(s *Server, r req, w who) (any, error) {
	var in struct{ Fact, Agent *string }
	if err := read(r, &in); err != nil {
		return nil, err
	}
	m := store.Memory{State: "accepted", Origin: "owner"}
	if id := r.PathValue("id"); id != "" {
		list, err := s.Store.Memories(r.Context(), w.Person.ID)
		if err != nil {
			return nil, err
		}
		i := slices.IndexFunc(list, func(x store.Memory) bool { return x.ID == id })
		if i < 0 {
			return nil, store.ErrNotFound
		}
		m = list[i]
		m.State = "accepted"
	}
	if in.Fact != nil {
		m.Fact = strings.TrimSpace(*in.Fact)
	}
	if in.Agent != nil {
		m.Agent = *in.Agent
		if m.Agent != "" {
			if _, err := s.Store.Agent(r.Context(), w.Person.ID, m.Agent); err != nil {
				return nil, err
			}
		}
	}
	if m.Fact == "" || len(m.Fact) > 2000 {
		return nil, fail(400, "fact_length")
	}
	defer s.Live.Publish(w.Person.ID, "memory.changed", nil)
	return m, s.Store.SaveMemory(r.Context(), w.Person.ID, &m, 0, 0)
}

// ---- Jobs ----

type jobView struct {
	store.Job
	When string `json:"when"`
}

func jobList(s *Server, r req, w who) (any, error) {
	list, err := s.Store.Jobs(r.Context(), w.Person.ID)
	cfg := s.settingsOf(w.Person)
	out := []jobView{}
	for _, j := range list {
		out = append(out, jobView{j, jobs.Say(j.Rule, cfg.Helper.Language, cfg.Zone())})
	}
	return out, err
}

func saveJob(s *Server, r req, w who) (any, error) {
	if w.Person.Role == "viewer" {
		return nil, fail(403, "not_allowed")
	}
	j := store.Job{Person: w.Person.ID}
	if id := r.PathValue("id"); id != "" {
		var err error
		if j, err = s.Store.Job(r.Context(), w.Person.ID, id); err != nil {
			return nil, err
		}
	}
	watched := j.Watch + "\x00" + j.WatchPart
	in := struct {
		Agent     *string `json:"agent_id"`
		Name      *string
		Ask       *string
		Rule      *string
		Watch     *string
		WatchPart *string  `json:"watch_part"`
		IfMissed  *string  `json:"if_missed"`
		CostLimit *float64 `json:"cost_limit"`
		Paused    *bool
	}{}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	for _, x := range []struct{ from, to *string }{{in.Agent, &j.Agent}, {in.Name, &j.Name}, {in.Ask, &j.Ask}, {in.Rule, &j.Rule}, {in.Watch, &j.Watch}, {in.WatchPart, &j.WatchPart}, {in.IfMissed, &j.IfMissed}} {
		if x.from != nil {
			*x.to = *x.from
		}
	}
	if in.CostLimit != nil {
		j.CostLimit = config.Micros(*in.CostLimit)
	}
	if in.Paused != nil {
		j.Paused = *in.Paused
	}
	if j.Watch+"\x00"+j.WatchPart != watched {
		j.LastHash = ""
	}
	a, err := s.Store.Agent(r.Context(), w.Person.ID, j.Agent)
	if err != nil {
		return nil, err
	}
	j.Agent = a.ID
	folders, err := s.Store.Folders(r.Context(), w.Person.ID)
	if err != nil {
		return nil, err
	}
	cfg := s.settingsOf(w.Person)
	if code := jobs.Prepare(&j, &hands.Env{Folders: folders, Settings: cfg, Web: s.Web}, s.Jobs.Now()); code != "" {
		return nil, fail(422, code)
	}
	if err := s.Store.SaveJob(r.Context(), &j); err != nil {
		return nil, err
	}
	s.Jobs.Changed()
	s.Live.Publish(w.Person.ID, "jobs.changed", nil)
	return jobView{j, jobs.Say(j.Rule, cfg.Helper.Language, cfg.Zone())}, nil
}

// ---- Connected services ----

type abilityView struct {
	store.Ability
	Hash string `json:"hash"`
}

type serviceView struct {
	store.Connection
	HasKey    bool          `json:"has_key"`
	Abilities []abilityView `json:"abilities"`
}

func connectionList(s *Server, r req, w who) (any, error) {
	list, err := s.Store.Connections(r.Context(), w.Person.ID)
	if err != nil {
		return nil, err
	}
	out := []serviceView{}
	for _, c := range list {
		v := serviceView{Connection: c, Abilities: []abilityView{}}
		if c.Key != "" {
			_, err := s.Keys.Get(c.Key)
			v.HasKey = err == nil
		}
		abilities, err := s.Store.Abilities(r.Context(), c.ID)
		if err != nil {
			return nil, err
		}
		for _, a := range abilities {
			v.Abilities = append(v.Abilities, abilityView{a, a.Hash})
		}
		for name := range v.Variables { // the names of keys are nobody's business
			v.Variables[name] = ""
		}
		out = append(out, v)
	}
	return out, nil
}

func connectionView(s *Server, r req, w who, id string) (any, error) {
	list, err := connectionList(s, r, w)
	if err != nil {
		return nil, err
	}
	for _, v := range list.([]serviceView) {
		if v.ID == id {
			return v, nil
		}
	}
	return nil, store.ErrNotFound
}

func addConnection(s *Server, r req, w who) (any, error) {
	var in struct {
		Name, Address, Key string
		Program            []string
		SignIn             string `json:"sign_in"`
		Variables          map[string]string
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	c := store.Connection{Person: w.Person.ID, Name: strings.TrimSpace(in.Name), Kind: "address", Address: strings.TrimSpace(in.Address), Program: in.Program, SignIn: in.SignIn, Variables: map[string]string{}, Enabled: true}
	if len(in.Program) > 0 {
		c.Kind, c.Address = "program", ""
	}
	if w.Person.Role == "viewer" || (c.Kind == "program" && w.Person.Role != "owner") {
		return nil, fail(403, "not_allowed") // a program runs on the owner's computer
	}
	if c.SignIn == "" {
		c.SignIn = "none"
	}
	if !slices.Contains([]string{"none", "key", "oauth"}, c.SignIn) || (c.SignIn == "key" && in.Key == "") {
		return nil, fail(422, "needs_key")
	}
	if code := hands.CheckConnection(c); code != "" {
		return nil, fail(422, code)
	}
	if c.Kind == "address" && w.Person.Role != "owner" {
		// Other people's connections must not look into the owner's home network.
		if u, err := url.Parse(c.Address); err != nil || config.PrivateHost(u.Hostname()) {
			return nil, fail(403, "not_allowed")
		}
	}
	had, err := s.Store.Connections(r.Context(), w.Person.ID)
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(had, func(x store.Connection) bool { return x.Name == c.Name }) {
		return nil, fail(409, "name_taken")
	}
	if len(in.Variables) > 50 {
		return nil, fail(400, "bad_request")
	}
	keys := map[string]string{}
	if c.SignIn != "none" {
		c.Key = plugins.KeyName()
		if c.SignIn == "key" {
			keys[c.Key] = in.Key
		}
	}
	for name, value := range in.Variables {
		k := plugins.KeyName()
		c.Variables[name], keys[k] = k, value
	}
	for k, v := range keys {
		if err := s.Keys.Set(k, v); err != nil {
			return nil, &failure{status: 500, code: "key_store", details: err.Error()}
		}
	}
	if err := s.Store.SaveConnection(r.Context(), &c); err != nil {
		for k := range keys {
			_ = s.Keys.Delete(k)
		}
		return nil, err
	}
	return connectionView(s, r, w, c.ID)
}

func changeConnection(s *Server, r req, w who) (any, error) {
	var in struct {
		Enabled   *bool
		Key       string
		Variables map[string]string
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	c, err := s.Store.Connection(r.Context(), w.Person.ID, r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	if in.Enabled != nil {
		c.Enabled = *in.Enabled
	}
	if in.Key != "" && c.SignIn == "key" {
		if err := s.Keys.Set(c.Key, in.Key); err != nil {
			return nil, &failure{status: 500, code: "key_store", details: err.Error()}
		}
	}
	for name, value := range in.Variables {
		k, known := c.Variables[name]
		if !known {
			return nil, fail(400, "bad_request")
		}
		if err := s.Keys.Set(k, value); err != nil {
			return nil, &failure{status: 500, code: "key_store", details: err.Error()}
		}
	}
	s.Services.Close(c.ID)
	if err := s.Store.SaveConnection(r.Context(), &c); err != nil {
		return nil, err
	}
	return connectionView(s, r, w, c.ID)
}

func removeConnection(s *Server, r req, w who) error {
	c, err := s.Store.Connection(r.Context(), w.Person.ID, r.PathValue("id"))
	if err != nil {
		return err
	}
	s.Services.Close(c.ID)
	if err := s.Store.RemoveConnection(r.Context(), w.Person.ID, c.ID); err != nil {
		return err
	}
	s.dropKeys(c)
	return nil
}

func (s *Server) dropKeys(c store.Connection) {
	if c.Key != "" {
		_ = s.Keys.Delete(c.Key)
	}
	for _, k := range c.Variables {
		_ = s.Keys.Delete(k)
	}
}

func review(s *Server, r req, w who) error {
	var in []struct {
		Name, Hash, Kind string
		CheckWith        string `json:"check_with"`
		Enabled          bool
	}
	if err := read(r, &in); err != nil {
		return err
	}
	c, err := s.Store.Connection(r.Context(), w.Person.ID, r.PathValue("id"))
	if err != nil {
		return err
	}
	for _, x := range in {
		if !slices.Contains([]string{"look", "undoable", "careful", "never"}, x.Kind) {
			return fail(400, "bad_request")
		}
		// Cairn cannot undo what a service did, so such an action needs a yes.
		if x.Kind == "undoable" {
			x.Kind = "careful"
		}
		// The hash makes sure that what was seen is what is switched on.
		if err := s.Store.ReviewAbility(r.Context(), w.Person.ID, store.Ability{Connection: c.ID, Name: x.Name, Hash: x.Hash, Kind: x.Kind, CheckWith: x.CheckWith, Enabled: x.Enabled}); err != nil {
			return err
		}
	}
	return nil
}

type offered struct {
	Name      string            `json:"name"`
	Address   string            `json:"address,omitempty"`
	Program   []string          `json:"program,omitempty"`
	Variables map[string]string `json:"variables,omitempty"`
	SignIn    string            `json:"sign_in"`
	Problem   string            `json:"problem,omitempty"`
}

var plainName = strings.NewReplacer("_", "-", " ", "-", ".", "-", "/", "-", "@", "")

// paste reads the "mcpServers" part that other AI tools use.
func paste(s *Server, r req, w who) (any, error) {
	var in struct{ Text string }
	if err := read(r, &in); err != nil {
		return nil, err
	}
	type server struct {
		Command, URL string
		ServerURL    string `json:"serverUrl"`
		Args         []string
		Env, Headers map[string]string
	}
	var file struct {
		A map[string]server `json:"mcpServers"`
		B map[string]server `json:"servers"`
	}
	if err := json.Unmarshal([]byte(in.Text), &file); err != nil || len(file.A)+len(file.B) == 0 {
		return nil, fail(422, "paste_unknown")
	}
	out := []offered{}
	for _, list := range []map[string]server{file.A, file.B} {
		for name, x := range list {
			o := offered{Name: strings.Trim(plainName.Replace(strings.ToLower(name)), "-"), Address: x.URL, SignIn: "none", Variables: x.Env}
			if o.Address == "" {
				o.Address = x.ServerURL
			}
			if x.Command != "" {
				o.Program = append([]string{x.Command}, x.Args...)
			}
			for k, v := range x.Headers {
				if strings.EqualFold(k, "Authorization") {
					if key, isBearer := strings.CutPrefix(v, "Bearer "); isBearer {
						o.SignIn, o.Variables = "key", map[string]string{"key": key}
						continue
					}
				}
				o.Problem = "headers"
			}
			c := store.Connection{Name: o.Name, Kind: "address", Address: o.Address, Program: o.Program}
			if len(o.Program) > 0 {
				c.Kind = "program"
			}
			if code := hands.CheckConnection(c); code != "" {
				o.Problem = code
			}
			out = append(out, o)
		}
	}
	slices.SortFunc(out, func(a, b offered) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func oauthReturn(s *Server, w http.ResponseWriter, r *http.Request, _ store.Session) {
	q := r.URL.Query()
	key := "ui.signed_in_service"
	if !s.Services.Returned(q.Get("state"), q.Get("code"), q.Get("iss")) || q.Get("code") == "" {
		key = "ui.signed_in_service_failed"
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!doctype html><html lang="%s"><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>Cairn</title><body style="font:18px system-ui;max-width:32rem;margin:4rem auto;padding:0 1rem"><p>%s</p></body></html>`, s.lang(), text.Get(s.lang(), key, nil))
}

// knownServices is reviewed with every release. Nothing here is switched on by itself.
var knownServices = []struct {
	Name      string   `json:"name"`
	Title     string   `json:"title"`
	About     string   `json:"about"` // key of the words that describe it
	Address   string   `json:"address,omitempty"`
	Program   []string `json:"program,omitempty"`
	SignIn    string   `json:"sign_in"`
	Variables []string `json:"variables,omitempty"`
	Website   string   `json:"website"`
}{
	{Name: "github", Title: "GitHub", About: "known.github", Address: "https://api.githubcopilot.com/mcp/", SignIn: "key", Website: "https://github.com/github/github-mcp-server"},
	{Name: "notion", Title: "Notion", About: "known.notion", Address: "https://mcp.notion.com/mcp", SignIn: "oauth", Website: "https://developers.notion.com/docs/mcp"},
	{Name: "linear", Title: "Linear", About: "known.linear", Address: "https://mcp.linear.app/mcp", SignIn: "oauth", Website: "https://linear.app/docs/mcp"},
	{Name: "sentry", Title: "Sentry", About: "known.sentry", Address: "https://mcp.sentry.dev/mcp", SignIn: "oauth", Website: "https://docs.sentry.io/product/sentry-mcp/"},
	{Name: "browser", Title: "Playwright", About: "known.browser", Program: []string{"npx", "-y", "@playwright/mcp", "--isolated"}, SignIn: "none", Website: "https://github.com/microsoft/playwright-mcp"},
}
