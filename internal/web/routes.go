package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"cairn/internal/brain"
	"cairn/internal/config"
	"cairn/internal/engine"
	"cairn/internal/secrets"
	"cairn/internal/store"
)

func routes() []route {
	list := []route{
		{Method: "GET", Path: "/health", Summary: "State of every part", open: true, run: health},
		{Method: "GET", Path: "/openapi.json", Summary: "This description", open: true, run: openAPI},
		{Method: "POST", Path: "/session", Summary: "Sign in with a one-time link", open: true, raw: signIn},
		{Method: "GET", Path: "/session", Summary: "Who is signed in, and the change token", raw: session},
		{Method: "DELETE", Path: "/session", Summary: "Sign out", raw: signOut},

		{Method: "GET", Path: "/chats", Summary: "List chats", run: func(s *Server, r *http.Request, who store.Session) (any, error) {
			return s.Store.Chats(r.Context(), who.Person.ID, limit(r))
		}},
		{Method: "POST", Path: "/chats", Summary: "Start a chat", run: func(s *Server, r *http.Request, who store.Session) (any, error) {
			var in struct {
				Agent   string
				Options *store.ChatOptions
			}
			if err := read(r, &in); err != nil {
				return nil, err
			}
			if in.Options != nil {
				if err := s.checkOptions(*in.Options); err != nil {
					return nil, err
				}
			}
			a, err := s.Store.Agent(r.Context(), who.Person.ID, in.Agent)
			if err != nil {
				return nil, err
			}
			c, err := s.Store.CreateChat(r.Context(), who.Person.ID, a.ID, "web", "")
			if err == nil && in.Options != nil {
				c.Options = *in.Options
				err = s.Store.ChangeChat(r.Context(), who.Person.ID, c.ID, store.ChatChange{Options: in.Options})
			}
			return c, err
		}},
		{Method: "GET", Path: "/chats/{id}/messages", Summary: "List the messages of a chat", run: func(s *Server, r *http.Request, who store.Session) (any, error) {
			return s.Store.Messages(r.Context(), who.Person.ID, r.PathValue("id"), limit(r))
		}},
		{Method: "POST", Path: "/chats/{id}/messages", Summary: "Send a message. Returns the task", run: send},

		{Method: "GET", Path: "/tasks", Summary: "List tasks, newest first", run: tasks},
		{Method: "GET", Path: "/tasks/{id}", Summary: "Read a task's story", run: story},
		{Method: "POST", Path: "/tasks/{id}/stop", Summary: "Stop one task", run: func(s *Server, r *http.Request, who store.Session) (any, error) {
			return nil, s.Engine.Stop(r.Context(), who.Person.ID, r.PathValue("id"))
		}},
		{Method: "POST", Path: "/tasks/{id}/retry", Summary: "Try again as a new task", run: func(s *Server, r *http.Request, who store.Session) (any, error) {
			return s.Engine.Retry(r.Context(), who.Person.ID, r.PathValue("id"))
		}},
		{Method: "POST", Path: "/stop-all", Summary: "Stop everything", run: func(s *Server, r *http.Request, who store.Session) (any, error) {
			n, err := s.Engine.StopAll(r.Context(), who.Person.ID)
			return map[string]int{"stopped": n}, err
		}},
		{Method: "GET", Path: "/steps/{id}/request", Summary: "The exact text sent to the model", run: stepRequest},
		{Method: "GET", Path: "/spending", Summary: "Cost by day and model", run: spending},

		{Method: "GET", Path: "/models", Summary: "List AI models", run: models},
		{Method: "GET", Path: "/models-found", Summary: "Look for model servers on this computer", run: func(s *Server, r *http.Request, who store.Session) (any, error) {
			return brain.FindLocal(r.Context()), nil
		}},
		{Method: "POST", Path: "/models/{name}", Summary: "Add or change an AI model", need: "admin", run: saveModel},
		{Method: "DELETE", Path: "/models/{name}", Summary: "Remove an AI model and its key", need: "admin", run: removeModel},
		{Method: "POST", Path: "/models/{name}/test", Summary: "Find out what a model can do", need: "admin", run: testModel},

		{Method: "GET", Path: "/settings", Summary: "Read settings", need: "admin", run: settings},
		{Method: "PATCH", Path: "/settings", Summary: "Change settings", need: "admin", run: changeSettings},
		{Method: "POST", Path: "/settings/undo", Summary: "Return to the earlier settings", need: "admin", run: undoSettings},
		{Method: "GET", Path: "/settings/schema", Summary: "JSON Schema for the settings file", run: func(s *Server, r *http.Request, who store.Session) (any, error) {
			return config.JSONSchema(s.lang()), nil
		}},
		{Method: "GET", Path: "/events", Summary: "Live updates (server-sent events)", raw: events},
	}
	return append(append(list, moreRoutes()...), append(peopleRoutes(), skillRoutes()...)...)
}

func limit(r *http.Request) int {
	n, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || n < 1 {
		return 50
	}
	return min(n, 200)
}

func openAPI(s *Server, r *http.Request, _ store.Session) (any, error) {
	paths := map[string]map[string]any{}
	for _, x := range routes() {
		if paths[x.Path] == nil {
			paths[x.Path] = map[string]any{}
		}
		op := map[string]any{"summary": x.Summary, "responses": map[string]any{"200": map[string]any{"description": "Success"}, "default": map[string]any{"description": "An error with code, message, next and details"}}}
		if x.open {
			op["security"] = []any{}
		}
		var params []any
		for _, part := range strings.Split(x.Path, "/") {
			if strings.HasPrefix(part, "{") {
				params = append(params, map[string]any{"name": strings.Trim(part, "{}"), "in": "path", "required": true, "schema": map[string]any{"type": "string"}})
			}
		}
		if params != nil {
			op["parameters"] = params
		}
		paths[x.Path][strings.ToLower(x.Method)] = op
	}
	return map[string]any{"openapi": "3.1.0", "info": map[string]any{"title": "Cairn", "version": s.Version}, "servers": []any{map[string]any{"url": "/api/v1"}}, "paths": paths,
		"security":   []any{map[string]any{"session": []any{}}},
		"components": map[string]any{"securitySchemes": map[string]any{"session": map[string]any{"type": "apiKey", "in": "cookie", "name": cookieName}}}}, nil
}

func health(s *Server, r *http.Request, who store.Session) (any, error) {
	out := map[string]any{"app": "cairn", "version": s.Version}
	if who.ID == "" {
		return out, nil // strangers learn only that Cairn is here
	}
	list, err := s.checks(r.Context(), who.Person)
	if err != nil {
		return nil, err
	}
	out["checks"] = list
	out["ok"] = !slices.ContainsFunc(list, func(c check) bool { return c.State == "bad" })
	return out, nil
}

// ---- Signing in ----

func signIn(s *Server, w http.ResponseWriter, r *http.Request, _ store.Session) {
	var in struct{ Link string }
	if err := read(r, &in); err != nil {
		s.answerError(w, err)
		return
	}
	secret, err := s.Store.SignIn(r.Context(), in.Link, browser(r.UserAgent()))
	if errors.Is(err, store.ErrNotFound) {
		err = fail(401, "link_expired")
	}
	if err != nil {
		s.answerError(w, err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: secret, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: 30 * 24 * 3600})
	writeJSON(w, 200, []byte(`{"ok":true}`))
}

// browser names a browser roughly, so that people recognise where they are signed in.
func browser(agent string) string {
	name := ""
	for _, x := range [][2]string{{"Edg/", "Edge"}, {"Firefox/", "Firefox"}, {"Chrome/", "Chrome"}, {"Safari/", "Safari"}} {
		if strings.Contains(agent, x[0]) {
			name = x[1]
			break
		}
	}
	for _, x := range [][2]string{{"Windows", "Windows"}, {"Android", "Android"}, {"iPhone", "iPhone"}, {"iPad", "iPad"}, {"Mac OS", "Mac"}, {"Linux", "Linux"}} {
		if strings.Contains(agent, x[0]) {
			return strings.TrimSpace(name + " · " + x[1])
		}
	}
	return name
}

func session(s *Server, w http.ResponseWriter, r *http.Request, who store.Session) {
	token := ""
	if c, err := r.Cookie(cookieName); err == nil {
		token = changeToken(c.Value)
	}
	cfg := s.settingsOf(who.Person)
	b, _ := json.Marshal(map[string]any{"token": token, "id": who.ID, "person": who.Person, "language": cfg.Helper.Language, "helper": cfg.Helper.Name, "currency": cfg.Helper.Currency,
		"time_zone": cfg.Helper.TimeZone, "version": s.Version, "ready": cfg.Models[cfg.Use.Tasks].Type != "", "can_listen": cfg.Voice.URL != ""})
	writeJSON(w, 200, b)
}

func signOut(s *Server, w http.ResponseWriter, r *http.Request, who store.Session) {
	if err := s.Store.EndIdentity(r.Context(), who.Person.ID, who.ID); err != nil {
		s.answerError(w, err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: -1})
	writeJSON(w, 200, []byte(`{"ok":true}`))
}

// ---- Tasks ----

func send(s *Server, r *http.Request, who store.Session) (any, error) {
	var in struct {
		Text  string
		Files []string
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Text) == "" && len(in.Files) == 0 {
		return nil, fail(400, "empty_message")
	}
	if len(in.Text) > 100_000 || len(in.Files) > 100 {
		return nil, fail(413, "too_large")
	}
	t, m, err := s.Engine.Ask(r.Context(), engine.Ask{Person: who.Person.ID, Chat: r.PathValue("id"), Text: in.Text, Files: in.Files})
	return map[string]any{"task": t, "message": m}, err
}

func tasks(s *Server, r *http.Request, who store.Session) (any, error) {
	open, err := s.Store.OpenTasks(r.Context())
	if err != nil {
		return nil, err
	}
	mine := []store.Task{}
	for _, t := range open {
		if t.Person == who.Person.ID && t.Parent == "" {
			mine = append(mine, t)
		}
	}
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	recent, err := s.Store.Tasks(r.Context(), who.Person.ID, before, limit(r))
	if err != nil {
		return nil, err
	}
	cfg := s.settingsOf(who.Person)
	whose, limit := who.Person.ID, config.Micros(cfg.Limits.Month)
	if who.Person.Role == "owner" || who.Person.Role == "admin" {
		whose = "" // the limit is for everyone together
	} else if who.Person.MonthLimit != nil {
		limit = min(limit, *who.Person.MonthLimit)
	}
	spent, err := s.Store.MonthSpent(r.Context(), whose, cfg.Month())
	if err != nil {
		return nil, err
	}
	approvals, err := approvalList(s, r, who)
	return map[string]any{"open": mine, "recent": recent, "month_spent": spent, "month_limit": limit, "approvals": approvals}, err
}

// stepView is a step with what a story needs to explain it.
type stepView struct {
	store.Step
	Input  json.RawMessage `json:"input,omitempty"`
	Result string          `json:"result,omitempty"`
	Team   string          `json:"team_task,omitempty"`
	// For a step of the AI: what it showed of its thoughts, and what the step was for.
	Thinking string `json:"thinking,omitempty"`
	Purpose  string `json:"purpose,omitempty"`
}

func story(s *Server, r *http.Request, who store.Session) (any, error) {
	ctx := r.Context()
	t, err := s.Store.Task(ctx, who.Person.ID, r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	steps, err := s.Store.Steps(ctx, t.ID)
	if err != nil {
		return nil, err
	}
	team, err := s.Store.Related(ctx, who.Person.ID, "parent", t.ID, 50)
	if err != nil {
		return nil, err
	}
	places := map[string]bool{}
	views := []stepView{}
	add := func(p store.Step) {
		if p.StartedAt > 0 && p.Destination != "" && p.State != "refused" && (p.Kind == "model" || p.Kind == "action") {
			places[p.Destination] = true
		}
	}
	for _, p := range steps {
		add(p)
		v := stepView{Step: p}
		if p.Kind != "model" {
			if b, _, _, _, err := s.Store.Content(ctx, who.Person.ID, p.InputID); err == nil && len(b) <= 20_000 && json.Valid(b) {
				v.Input = b
			}
			if b, _, kind, _, err := s.Store.Content(ctx, who.Person.ID, p.OutputID); err == nil && strings.HasPrefix(kind, "text/") {
				v.Result = clip(string(b), 600)
			}
		}
		if p.Kind == "model" {
			_, v.Purpose, _ = strings.Cut(p.Rule, ":")
			if b, _, _, _, err := s.Store.Content(ctx, who.Person.ID, p.OutputID); err == nil {
				var said struct{ Thinking string }
				_ = json.Unmarshal(b, &said)
				v.Thinking = clip(said.Thinking, 20_000)
			}
		}
		for _, x := range team {
			if x.ParentStep == p.ID {
				v.Team = x.ID
			}
		}
		views = append(views, v)
	}
	for _, x := range team {
		more, err := s.Store.Steps(ctx, x.ID)
		if err != nil {
			return nil, err
		}
		for _, p := range more {
			add(p)
		}
	}
	destinations := []string{}
	for d := range places {
		destinations = append(destinations, d)
	}
	sort.Strings(destinations)
	messages, err := s.Store.TaskMessages(ctx, who.Person.ID, t.ID)
	if err != nil {
		return nil, err
	}
	again, err := s.Store.Related(ctx, who.Person.ID, "replay", t.ID, 20)
	if err != nil {
		return nil, err
	}
	agent, _ := s.Store.AnyAgent(ctx, t.Agent)
	out := map[string]any{"task": t, "steps": views, "team": team, "again": again, "destinations": destinations, "messages": messages, "agent": agent.Name}
	if at, ok := s.Engine.NextTry(t.ID); ok && t.State == "waiting" {
		out["next_try"] = at.UnixMilli()
	}
	return out, nil
}

// clip cuts a text between characters.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "") + "…"
}

func stepRequest(s *Server, r *http.Request, who store.Session) (any, error) {
	p, err := s.Store.Step(r.Context(), who.Person.ID, r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	if p.Kind != "model" {
		return nil, store.ErrNotFound
	}
	b, _, _, _, err := s.Store.Content(r.Context(), who.Person.ID, p.InputID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"body": string(b), "parts": brain.Parts(b)}, nil
}

func spending(s *Server, r *http.Request, who store.Session) (any, error) {
	cfg := s.settingsOf(who.Person)
	month := cfg.Month()
	first, _ := time.ParseInLocation("2006-01", month, cfg.Zone())
	person, limit := who.Person.ID, config.Micros(cfg.Limits.Month)
	if who.Person.MonthLimit != nil {
		limit = min(limit, *who.Person.MonthLimit)
	}
	if who.Person.Role == "owner" || who.Person.Role == "admin" {
		person, limit = "", config.Micros(cfg.Limits.Month) // the limit is for everyone together
	}
	days, err := s.Store.SpentByDay(r.Context(), person, month)
	if err != nil {
		return nil, err
	}
	total, err := s.Store.MonthSpent(r.Context(), person, month)
	return map[string]any{"month": month, "days_in_month": first.AddDate(0, 1, -1).Day(), "days": days, "total": total, "limit": limit}, err
}

// ---- AI models ----

type modelView struct {
	Name string `json:"name"`
	config.Model
	Destination string            `json:"destination"`
	PriceKnown  bool              `json:"price_known"`
	Free        bool              `json:"free"`
	HasKey      bool              `json:"has_key"`
	Used        bool              `json:"used"`
	Fallback    bool              `json:"fallback"`
	Test        *engine.Abilities `json:"test,omitempty"`
}

func models(s *Server, r *http.Request, who store.Session) (any, error) {
	cfg := s.settingsOf(who.Person)
	out := []modelView{}
	for name, m := range cfg.Models {
		price, known := brain.PriceOf(m)
		v := modelView{Name: name, Model: m, Destination: brain.Destination(m), PriceKnown: known, Free: known && price.IsFree(), Used: cfg.Use.Tasks == name, Fallback: cfg.Use.Fallback == name}
		if m.Key != "" {
			_, err := s.Keys.Get(m.Key)
			v.HasKey = err == nil
		}
		var err error
		if v.Test, err = s.Engine.Tested(r.Context(), m); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func saveModel(s *Server, r *http.Request, who store.Session) (any, error) {
	var in struct {
		Type, Model, URL string
		Key              string
		Price            *config.Price
		Month            float64
		Thinking         *string
		Use              bool
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	name := r.PathValue("name")
	in.Key, in.URL, in.Model = strings.TrimSpace(in.Key), strings.TrimSpace(in.URL), strings.TrimSpace(in.Model)
	old, exists := s.Config.Current().Models[name]
	if exists && in.Key == "" && old.Key != "" && hostOf(old.URL) != hostOf(in.URL) {
		return nil, fail(400, "key_again") // never send a saved key to a new address
	}
	prefix := "models." + name + "."
	c := config.Change{Set: map[string]any{prefix + "type": in.Type, prefix + "model": in.Model}}
	optional := func(field, value string) {
		if value != "" {
			c.Set[prefix+field] = value
		} else {
			c.Remove = append(c.Remove, prefix+field)
		}
	}
	optional("url", in.URL)
	keyName := old.Key
	if in.Key != "" {
		keyName = name
	}
	optional("key", keyName)
	if in.Price != nil {
		c.Set[prefix+"price.input"], c.Set[prefix+"price.output"] = in.Price.Input, in.Price.Output
		if in.Price.Reused > 0 {
			c.Set[prefix+"price.reused"] = in.Price.Reused
		}
	}
	if in.Thinking != nil {
		optional("thinking", *in.Thinking)
	}
	if in.Month > 0 {
		c.Set[prefix+"month"] = in.Month
	} else {
		c.Remove = append(c.Remove, prefix+"month")
	}
	if in.Use || s.Config.Current().Use.Tasks == "" {
		c.Set["use.tasks"] = name
	}
	before, beforeErr := "", secrets.ErrMissing
	if in.Key != "" {
		before, beforeErr = s.Keys.Get(name)
		if err := s.Keys.Set(name, in.Key); err != nil {
			return nil, &failure{status: 500, code: "key_store", details: err.Error()}
		}
	}
	if err := s.Config.Apply(c); err != nil {
		if in.Key != "" { // put the key store back as it was
			if beforeErr == nil {
				_ = s.Keys.Set(name, before)
			} else {
				_ = s.Keys.Delete(name)
			}
		}
		return nil, err
	}
	s.Engine.Wake()
	return nil, nil
}

func removeModel(s *Server, r *http.Request, who store.Session) (any, error) {
	name := r.PathValue("name")
	cfg := s.settingsOf(who.Person)
	m, ok := cfg.Models[name]
	if !ok {
		return nil, store.ErrNotFound
	}
	c := config.Change{Remove: []string{"models." + name}, Set: map[string]any{}}
	for path, used := range map[string]string{"use.tasks": cfg.Use.Tasks, "use.fallback": cfg.Use.Fallback, "use.jobs": cfg.Use.Jobs, "use.short": cfg.Use.Short} {
		if used == name {
			c.Set[path] = ""
		}
	}
	if err := s.Config.Apply(c); err != nil {
		return nil, err
	}
	if m.Key != "" {
		return nil, s.Keys.Delete(m.Key)
	}
	return nil, nil
}

func testModel(s *Server, r *http.Request, who store.Session) (any, error) {
	name := r.PathValue("name")
	if _, ok := s.Config.Current().Models[name]; !ok {
		return nil, store.ErrNotFound
	}
	return s.Engine.TestModel(r.Context(), who.Person, name)
}

// ---- Settings ----

// ownerOnly settings reach the owner's computer, accounts or all data.
func ownerOnly(f config.Field) bool {
	switch f.Group {
	case "safety", "email", "voice", "traces", "telegram", "search":
		return true
	}
	return false
}

type fieldView struct {
	config.Field
	Title  string `json:"title"`
	Help   string `json:"help"`
	Value  any    `json:"value"`
	Source string `json:"source"`
}

func settings(s *Server, r *http.Request, who store.Session) (any, error) {
	if err := s.Config.Reload(); err != nil {
		var p config.Problems
		if !errors.As(err, &p) {
			return nil, err
		}
	}
	cfg := s.settingsOf(who.Person)
	fields := []fieldView{}
	for _, f := range config.Fields {
		if f.Group == "file" || f.Group == "model" || (ownerOnly(f) && who.Person.Role != "owner") {
			continue
		}
		v := fieldView{f, f.Title(cfg.Helper.Language), f.Help(cfg.Helper.Language), cfg.Values[f.Path], cfg.Sources[f.Path]}
		if f.Kind == "key" { // only whether there is one
			_, err := s.Keys.Get(fmt.Sprint(cfg.Values[f.Path]))
			v.Value = err == nil
		}
		fields = append(fields, v)
	}
	names := []string{}
	for n := range cfg.Models {
		names = append(names, n)
	}
	sort.Strings(names)
	return map[string]any{"version": cfg.Hash, "fields": fields, "instructions": cfg.Instructions, "models": names, "folder": s.Config.Folder(), "can_undo": s.Config.CanUndo()}, nil
}

func changeSettings(s *Server, r *http.Request, who store.Session) (any, error) {
	var in struct {
		Version      string
		Set          map[string]any
		Instructions *string
	}
	d := json.NewDecoder(r.Body)
	d.UseNumber() // so that 5 stays a whole number
	if err := d.Decode(&in); err != nil {
		return nil, fail(400, "bad_request")
	}
	for k, v := range in.Set {
		if n, ok := v.(json.Number); ok {
			if whole, err := n.Int64(); err == nil {
				in.Set[k] = whole
			} else if f, err := n.Float64(); err == nil {
				in.Set[k] = f
			}
		}
		if f, ok := config.Find(k); !ok || f.Group == "file" || f.Group == "model" {
			return nil, fail(400, "bad_request")
		} else if ownerOnly(f) && who.Person.Role != "owner" {
			return nil, fail(403, "not_allowed")
		} else if f.Kind == "key" {
			return nil, fail(400, "bad_request") // keys have their own way in
		}
	}
	if in.Version == "" {
		return nil, fail(400, "bad_request")
	}
	if err := s.Config.Apply(config.Change{BasedOn: in.Version, Set: in.Set, Instructions: in.Instructions}); err != nil {
		return nil, err
	}
	s.Engine.Wake()
	return nil, nil
}

func undoSettings(s *Server, r *http.Request, _ store.Session) (any, error) {
	return nil, s.Config.Undo()
}

// ---- Live updates ----

func events(s *Server, w http.ResponseWriter, r *http.Request, who store.Session) {
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	flush := http.NewResponseController(w)
	missed, reset, c, stop := s.Live.Subscribe(who.Person.ID, r.Header.Get("Last-Event-ID"))
	defer stop()
	write := func(id, kind string, data any) error {
		b, err := json.Marshal(data)
		if err != nil {
			return err
		}
		if id != "" {
			id = "id: " + id + "\n"
		}
		_ = flush.SetWriteDeadline(time.Now().Add(30 * time.Second))
		if _, err := fmt.Fprintf(w, "%sevent: %s\ndata: %s\n\n", id, kind, b); err != nil {
			return err
		}
		return flush.Flush()
	}
	first := "hello"
	if reset {
		first = "reload"
	}
	if write("", first, map[string]string{"version": s.Version}) != nil {
		return
	}
	for _, e := range missed {
		if write(e.ID, e.Type, e.Data) != nil {
			return
		}
	}
	beat := time.NewTicker(25 * time.Second)
	defer beat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.Quit.Done():
			return
		case <-beat.C:
			// Someone who was signed out or removed hears nothing more.
			if _, err := s.Store.FindSession(r.Context(), sessionSecret(r)); err != nil {
				return
			}
			if write("", "beat", nil) != nil {
				return
			}
		case e, ok := <-c:
			if ok && e.Type == "access.ended" {
				if _, err := s.Store.FindSession(r.Context(), sessionSecret(r)); err != nil {
					return
				}
				continue
			}
			if !ok || write(e.ID, e.Type, e.Data) != nil {
				return
			}
		}
	}
}
