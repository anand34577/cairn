package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"cairn/internal/app"
	"cairn/internal/autostart"
	"cairn/internal/config"
	"cairn/internal/engine"
	"cairn/internal/plugins"
	"cairn/internal/secrets"
	"cairn/internal/store"
	"cairn/internal/text"
	"cairn/internal/update"
)

func peopleRoutes() []route {
	return []route{
		// Agents
		{Method: "GET", Path: "/agents", Summary: "List agents: your own and shared ones", run: agentList},
		{Method: "POST", Path: "/agents", Summary: "Create an agent", run: saveAgent},
		{Method: "PATCH", Path: "/agents/{id}", Summary: "Change an agent", run: saveAgent},
		{Method: "POST", Path: "/agents/{id}/undo", Summary: "Return an agent to its earlier version", run: ok(func(s *Server, r req, w who) error {
			a, err := s.ownAgent(r, w)
			if err != nil {
				return err
			}
			defer s.Live.Publish("", "agents.changed", nil)
			err = s.Store.UndoAgent(r.Context(), a.ID, w.Person.ID)
			if errors.Is(err, store.ErrNotFound) {
				return fail(409, "no_earlier")
			}
			return err
		})},
		{Method: "GET", Path: "/agents/{id}/plugin", Summary: "Download an agent as a plugin that others can install", raw: func(s *Server, w http.ResponseWriter, r *http.Request, who store.Session) {
			a, err := s.ownAgent(r, who)
			var name string
			var b []byte
			if err == nil {
				own := []store.Skill{}
				list, listErr := s.Store.Skills(r.Context(), who.Person.ID)
				for _, k := range list { // only skills this agent alone was given
					if k.Person == who.Person.ID && k.State == "on" && !k.Everyone && k.Allows(a.ID) && !strings.HasPrefix(k.Source, "plugin:") {
						own = append(own, k)
					}
				}
				if name, b, err = plugins.Write(a, own); err == nil {
					err = listErr
				}
			}
			if err != nil {
				s.answerError(w, err)
				return
			}
			w.Header().Set("Content-Type", "application/yaml")
			w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.yaml"`)
			_, _ = w.Write(b)
		}},
		{Method: "DELETE", Path: "/agents/{id}", Summary: "Remove an agent. Its old tasks stay readable", run: ok(func(s *Server, r req, w who) error {
			a, err := s.ownAgent(r, w)
			if err != nil {
				return err
			}
			if a.Main {
				return fail(409, "main_agent")
			}
			defer s.Live.Publish("", "agents.changed", nil)
			return s.Store.RemoveAgent(r.Context(), a.ID, w.Person.ID)
		})},
		{Method: "GET", Path: "/abilities", Summary: "List every ability an agent can be given", run: func(s *Server, r req, w who) (any, error) { return s.Engine.Offers(r.Context(), w.Person) }},
		{Method: "GET", Path: "/profile", Summary: "How you want to be treated by every agent, or by one with ?agent=", run: func(s *Server, r req, w who) (any, error) {
			return s.Store.Profile(r.Context(), w.Person.ID, r.URL.Query().Get("agent"))
		}},
		{Method: "PUT", Path: "/profile", Summary: "Change how you want to be treated", run: ok(func(s *Server, r req, w who) error {
			var p store.Profile
			if err := read(r, &p); err != nil {
				return err
			}
			if len(p.CallMe) > 100 || len(p.AboutMe) > 4000 || len(p.Wishes) > 4000 || len(p.Tone)+len(p.Length)+len(p.Language) > 200 {
				return fail(413, "too_large")
			}
			if p.Agent != "" {
				if _, err := s.Store.Agent(r.Context(), w.Person.ID, p.Agent); err != nil {
					return err
				}
			}
			return s.Store.SaveProfile(r.Context(), w.Person.ID, p)
		})},

		// You and where you are signed in
		{Method: "PATCH", Path: "/me", Summary: "Change your name, language or time zone", run: ok(func(s *Server, r req, w who) error {
			var in struct {
				Name, Language *string
				TimeZone       *string `json:"time_zone"`
			}
			if err := read(r, &in); err != nil {
				return err
			}
			p := w.Person
			return s.savePerson(r, w, &p, in.Name, in.Language, in.TimeZone)
		})},
		{Method: "GET", Path: "/identities", Summary: "Where you are signed in, and linked phones", run: func(s *Server, r req, w who) (any, error) {
			return s.Store.Identities(r.Context(), w.Person.ID)
		}},
		{Method: "DELETE", Path: "/identities/{id}", Summary: "Sign out a browser, or disconnect a phone", run: ok(func(s *Server, r req, w who) error {
			defer s.Live.Publish(w.Person.ID, "access.ended", nil)
			return s.Store.EndIdentity(r.Context(), w.Person.ID, r.PathValue("id"))
		})},
		{Method: "POST", Path: "/links", Summary: "Get a one-time code that links a phone", run: func(s *Server, r req, w who) (any, error) {
			name, problem := s.Telegram.State()
			if name == "" || problem != "" {
				return nil, fail(409, "no_telegram")
			}
			code, err := s.Store.NewLinkCode(r.Context(), w.Person.ID)
			return map[string]string{"code": code, "bot": name, "address": "https://t.me/" + name + "?start=" + code}, err
		}},
		{Method: "POST", Path: "/links/test", Summary: "Send a real test message to your phone", run: ok(testMessage)},
		{Method: "POST", Path: "/links/email", Summary: "Allow requests by email from an address, with a secret word in the subject", run: ok(func(s *Server, r req, w who) error {
			var in struct{ Address, Word string }
			if err := read(r, &in); err != nil {
				return err
			}
			a, err := mail.ParseAddress(strings.TrimSpace(in.Address))
			word := strings.ToUpper(strings.TrimSpace(in.Word))
			if err != nil || len(word) < 8 || strings.ContainsAny(word, " \t\n") {
				return fail(422, "email_word")
			}
			return s.Store.LinkEmail(r.Context(), w.Person.ID, strings.ToLower(a.Address), word)
		})},
		{Method: "POST", Path: "/access-keys", Summary: "Make a key for another program. It is shown once", run: func(s *Server, r req, w who) (any, error) {
			var in struct{ Name string }
			if err := read(r, &in); err != nil {
				return nil, err
			}
			if in.Name = strings.TrimSpace(in.Name); in.Name == "" || len(in.Name) > 60 {
				return nil, fail(400, "needs_name")
			}
			link, err := s.Store.NewSignInLink(r.Context(), w.Person.ID)
			if err != nil {
				return nil, err
			}
			key, err := s.Store.SignIn(r.Context(), link, in.Name)
			return map[string]string{"key": key}, err
		}},

		// People
		{Method: "GET", Path: "/people", Summary: "List people", need: "admin", run: func(s *Server, r req, w who) (any, error) {
			list, err := s.Store.People(r.Context())
			if err != nil {
				return nil, err
			}
			type view struct {
				store.Person
				Spent  int64 `json:"spent"`
				Joined bool  `json:"joined"`
			}
			out := []view{}
			for _, p := range list {
				spent, err := s.Store.MonthSpent(r.Context(), p.ID, s.Config.Current().Month())
				if err != nil {
					return nil, err
				}
				seen, err := s.Store.Identities(r.Context(), p.ID)
				if err != nil {
					return nil, err
				}
				out = append(out, view{p, spent, len(seen) > 0})
			}
			return out, nil
		}},
		{Method: "POST", Path: "/people", Summary: "Add a person", need: "admin", run: changePerson},
		{Method: "PATCH", Path: "/people/{id}", Summary: "Change a person's role or limit", need: "admin", run: changePerson},
		{Method: "DELETE", Path: "/people/{id}", Summary: "End a person's access at once", need: "admin", run: ok(removePerson)},
		{Method: "POST", Path: "/people/{id}/invite", Summary: "Get a sign-in link for a person. It works once, within a day", need: "admin", run: invite},

		// Folders
		{Method: "GET", Path: "/folders", Summary: "List the folders your agents may use", run: func(s *Server, r req, w who) (any, error) { return s.Store.Folders(r.Context(), w.Person.ID) }},
		{Method: "POST", Path: "/folders", Summary: "Share a folder with your agents, or with another person's", need: "owner", run: ok(addFolder)},
		{Method: "DELETE", Path: "/folders/{id}", Summary: "Stop sharing a folder", run: ok(func(s *Server, r req, w who) error {
			return s.Store.RemoveFolder(r.Context(), w.Person.ID, r.PathValue("id"))
		})},
		{Method: "POST", Path: "/folders/look", Summary: "List the folders inside a folder, to choose one", need: "owner", run: lookFolders},

		// Keys, backups, updates and the computer
		{Method: "POST", Path: "/keys", Summary: "Save the key for a setting in the secure store. An empty key deletes it", need: "owner", run: ok(saveKey)},
		{Method: "GET", Path: "/backups", Summary: "List backups", need: "owner", run: func(s *Server, r req, w who) (any, error) {
			list, err := s.Backups.List()
			return map[string]any{"list": list, "folder": s.Backups.Folder, "used": app.Used(s.Data), "database": map[bool]string{true: "PostgreSQL", false: "SQLite"}[s.Store.OnServer()]}, err
		}},
		{Method: "POST", Path: "/backups", Summary: "Make a backup now, checked by restoring it", need: "owner", run: func(s *Server, r req, w who) (any, error) {
			info, err := s.Backups.Make(r.Context(), w.Person.ID)
			if err != nil {
				return nil, &failure{status: 500, code: "backup_failed", details: err.Error()}
			}
			_ = s.Store.Mark(r.Context(), "backup.problem", "")
			return info, nil
		}},
		{Method: "GET", Path: "/backups/{name}", Summary: "Download a backup", need: "owner", raw: func(s *Server, w http.ResponseWriter, r *http.Request, who store.Session) {
			p, err := s.Backups.Path(r.PathValue("name"))
			if err != nil {
				s.answerError(w, err)
				return
			}
			w.Header().Set("Content-Disposition", `attachment; filename="`+filepath.Base(p)+`"`)
			http.ServeFile(w, r, p)
		}},
		{Method: "POST", Path: "/backups/{name}/restore", Summary: "Return everything to a backup", need: "owner", run: func(s *Server, r req, w who) (any, error) {
			p, err := s.Backups.Path(r.PathValue("name"))
			if err != nil {
				return nil, err
			}
			return s.restore(r.Context(), p)
		}},
		{Method: "POST", Path: "/import", Summary: "Bring in everything from another computer's backup file", need: "owner", most: 4 << 30, run: func(s *Server, r req, w who) (any, error) {
			if err := os.MkdirAll(s.Backups.Folder, 0o700); err != nil {
				return nil, err
			}
			f, err := os.CreateTemp(s.Backups.Folder, "import-*.part")
			if err != nil {
				return nil, err
			}
			defer os.Remove(f.Name())
			_, err = io.Copy(f, r.Body)
			if closeErr := f.Close(); err == nil {
				err = closeErr
			}
			if err != nil {
				return nil, err
			}
			return s.restore(r.Context(), f.Name())
		}},
		{Method: "GET", Path: "/history", Summary: "Download the whole history, one line for each event", need: "owner", raw: history},
		{Method: "GET", Path: "/history/check", Summary: "Check that no line of the history was changed", need: "owner", run: func(s *Server, r req, w who) (any, error) {
			n, err := s.Store.VerifyHistory(r.Context())
			return map[string]any{"ok": n == 0, "line": n}, err
		}},
		{Method: "GET", Path: "/updates", Summary: "Look for a new version", need: "owner", run: func(s *Server, r req, w who) (any, error) {
			x, err := s.Updater().Look(r.Context())
			if errors.Is(err, update.ErrNone) || errors.Is(err, update.ErrOff) {
				return map[string]any{"current": s.Version, "state": err.Error()}, nil
			}
			if err != nil {
				return nil, &failure{status: 502, code: "update_failed", details: err.Error()}
			}
			return map[string]any{"current": s.Version, "version": x.Version, "notes": x.Notes, "state": "update_ready"}, nil
		}},
		{Method: "POST", Path: "/updates", Summary: "Install the new version", need: "owner", run: func(s *Server, r req, w who) (any, error) {
			u := s.Updater()
			x, err := u.Look(r.Context())
			if err == nil {
				err = u.Install(r.Context(), x)
			}
			if err != nil {
				return nil, &failure{status: 502, code: "update_failed", details: err.Error()}
			}
			_ = s.Store.Record(r.Context(), store.Event{Person: w.Person.ID, Name: "update.installed", Facts: map[string]any{"version": x.Version}})
			if s.Restart != nil {
				time.AfterFunc(500*time.Millisecond, s.Restart)
			}
			return map[string]string{"version": x.Version}, nil
		}},
		{Method: "GET", Path: "/computer", Summary: "Whether Cairn starts with the computer", need: "owner", run: func(s *Server, r req, w who) (any, error) {
			return map[string]any{"start": autostart.On(update.Self()), "system": runtime.GOOS}, nil
		}},
		{Method: "POST", Path: "/computer", Summary: "Start Cairn with the computer, or not", need: "owner", run: ok(func(s *Server, r req, w who) error {
			var in struct{ Start bool }
			if err := read(r, &in); err != nil {
				return err
			}
			return autostart.Set(update.Self(), in.Start)
		})},

		// The form that many chat programs use
		{Method: "POST", Path: "/chat/completions", Summary: "Ask in the form that OpenAI-style programs use. Needs an access key", raw: completions},
	}
}

// ---- Agents ----

type agentView struct {
	store.Agent
	Mine bool `json:"mine"`
}

func agentList(s *Server, r req, w who) (any, error) {
	list, err := s.Store.Agents(r.Context(), w.Person.ID)
	out := []agentView{}
	for _, a := range list {
		out = append(out, agentView{a, a.Person == w.Person.ID})
	}
	return out, err
}

func (s *Server) ownAgent(r req, w who) (store.Agent, error) {
	a, err := s.Store.Agent(r.Context(), w.Person.ID, r.PathValue("id"))
	if err == nil && a.Person != w.Person.ID {
		err = fail(403, "not_your_agent")
	}
	return a, err
}

func saveAgent(s *Server, r req, w who) (any, error) {
	if w.Person.Role == "viewer" {
		return nil, fail(403, "not_allowed")
	}
	a := store.Agent{Person: w.Person.ID, Abilities: []string{"*"}, Team: []string{}}
	if r.PathValue("id") != "" {
		var err error
		if a, err = s.ownAgent(r, w); err != nil {
			return nil, err
		}
	}
	var in struct {
		Name, About, Soul, Work, Model, Thinking *string
		Abilities, Team                          *[]string
		Shared                                   *bool
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	for _, x := range []struct{ from, to *string }{{in.Name, &a.Name}, {in.About, &a.About}, {in.Soul, &a.Soul}, {in.Work, &a.Work}, {in.Model, &a.Model}, {in.Thinking, &a.Thinking}} {
		if x.from != nil {
			*x.to = strings.TrimSpace(*x.from)
		}
	}
	if in.Abilities != nil {
		a.Abilities = *in.Abilities
	}
	if in.Team != nil {
		a.Team = *in.Team
	}
	if in.Shared != nil {
		if *in.Shared && w.Person.Role == "member" {
			return nil, fail(403, "not_allowed") // it would speak to other people
		}
		a.Shared = *in.Shared
	}
	switch {
	case a.Name == "" || len([]rune(a.Name)) > 60:
		return nil, fail(422, "needs_name")
	case a.Thinking != "" && !slices.Contains(engine.Levels, a.Thinking):
		return nil, fail(400, "bad_request")
	case len(a.About) > 1000 || len(a.Soul) > 12_000 || len(a.Work) > 12_000 || len(a.Abilities) > 500 || len(a.Team) > 20:
		return nil, fail(413, "too_large")
	}
	if a.Model != "" {
		if _, known := s.Config.Current().Models[a.Model]; !known {
			return nil, fail(422, "bad_request")
		}
	}
	for _, id := range a.Team {
		if id == a.ID {
			return nil, fail(422, "team_self")
		}
		if _, err := s.Store.Agent(r.Context(), w.Person.ID, id); err != nil {
			return nil, err
		}
	}
	if err := s.Store.SaveAgent(r.Context(), w.Person.ID, &a); err != nil {
		return nil, err
	}
	s.Live.Publish("", "agents.changed", nil)
	return agentView{a, true}, nil
}

// ---- People ----

func (s *Server) savePerson(r req, w who, p *store.Person, name, language, zone *string) error {
	if name != nil {
		p.Name = strings.TrimSpace(*name)
	}
	if language != nil {
		p.Language = *language
	}
	if zone != nil {
		p.TimeZone = strings.TrimSpace(*zone)
	}
	if p.Name == "" || len([]rune(p.Name)) > 60 {
		return fail(422, "needs_name")
	}
	if p.Language != "" && p.Language != "en" && p.Language != "hi" {
		return fail(400, "bad_request")
	}
	if p.TimeZone != "" {
		if _, err := time.LoadLocation(p.TimeZone); err != nil {
			return fail(422, "bad_zone")
		}
	}
	return s.Store.SavePerson(r.Context(), w.Person.ID, p)
}

// mayManage stops an admin from changing the owner or another admin.
func (s *Server) mayManage(r req, w who) (store.Person, error) {
	p, err := s.Store.Person(r.Context(), r.PathValue("id"))
	if err == nil && w.Person.Role != "owner" && (p.Role == "owner" || p.Role == "admin") && p.ID != w.Person.ID {
		err = fail(403, "not_allowed")
	}
	return p, err
}

func changePerson(s *Server, r req, w who) (any, error) {
	p := store.Person{Role: "member"}
	if r.PathValue("id") != "" {
		var err error
		if p, err = s.mayManage(r, w); err != nil {
			return nil, err
		}
	}
	var in struct {
		Name, Role, Language *string
		TimeZone             *string  `json:"time_zone"`
		MonthLimit           *float64 `json:"month_limit"` // below zero means no own limit
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	if in.Role != nil && *in.Role != p.Role {
		if !slices.Contains([]string{"admin", "member", "viewer"}, *in.Role) || p.Role == "owner" || (w.Person.Role != "owner" && (*in.Role == "admin" || p.ID == w.Person.ID)) {
			return nil, fail(403, "not_allowed")
		}
		p.Role = *in.Role
	}
	if in.MonthLimit != nil {
		p.MonthLimit = nil
		if *in.MonthLimit >= 0 {
			v := config.Micros(*in.MonthLimit)
			p.MonthLimit = &v
		}
	}
	if err := s.savePerson(r, w, &p, in.Name, in.Language, in.TimeZone); err != nil {
		return nil, err
	}
	s.Live.Publish(p.ID, "access.ended", nil)
	return p, nil
}

func removePerson(s *Server, r req, w who) error {
	p, err := s.mayManage(r, w)
	if err != nil {
		return err
	}
	if p.Role == "owner" || p.ID == w.Person.ID {
		return fail(403, "not_allowed")
	}
	services, err := s.Store.Connections(r.Context(), p.ID)
	if err != nil {
		return err
	}
	if err := s.Store.RemovePerson(r.Context(), w.Person.ID, p.ID); err != nil {
		return err
	}
	// Access has ended. Now stop what is running and delete the keys.
	s.Live.Publish(p.ID, "access.ended", nil)
	for _, c := range services {
		s.Services.Close(c.ID)
		s.dropKeys(c)
	}
	s.Engine.Wake()
	_, err = s.Engine.StopAll(r.Context(), p.ID)
	return err
}

func invite(s *Server, r req, w who) (any, error) {
	p, err := s.mayManage(r, w)
	if err != nil {
		return nil, err
	}
	seen, err := s.Store.Identities(r.Context(), p.ID)
	if err != nil {
		return nil, err
	}
	// Such a link opens the person's chats. Once they have joined, only the
	// owner of the computer may make another one, and it is recorded.
	if len(seen) > 0 && w.Person.Role != "owner" && p.ID != w.Person.ID {
		return nil, fail(403, "not_allowed")
	}
	secret, err := s.Store.NewInvitation(r.Context(), p.ID)
	if err != nil {
		return nil, err
	}
	err = s.Store.Record(r.Context(), store.Event{Person: w.Person.ID, Name: "person.invited", Facts: map[string]any{"person": p.ID}})
	return map[string]string{"link": "http://" + s.Addr + "/#sign-in=" + secret}, err
}

// ---- Phone ----

func testMessage(s *Server, r req, w who) error {
	list, err := s.Store.Identities(r.Context(), w.Person.ID)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(list, func(x store.Identity) bool { return x.Channel == "telegram" })
	if i < 0 {
		return fail(409, "no_phone")
	}
	id := store.NewID()
	words := text.Get(s.speaks(w.Person), "note.test", nil)
	if err := s.Store.Queue(r.Context(), store.Outgoing{ID: id, Person: w.Person.ID, Channel: "telegram", Address: list[i].External, Text: words, Urgent: true}, s.Config.Current().Keep.TextDays); err != nil {
		return err
	}
	s.Live.Publish(w.Person.ID, "message.queued", nil)
	return nil
}

// ---- Folders and keys ----

func within(outer, inner string) bool {
	rel, err := filepath.Rel(outer, inner)
	return err == nil && filepath.IsLocal(rel)
}

func addFolder(s *Server, r req, w who) error {
	var in struct {
		Path      string
		Person    string
		CanChange bool `json:"can_change"`
	}
	if err := read(r, &in); err != nil {
		return err
	}
	full := filepath.Clean(strings.TrimSpace(in.Path))
	real, err := filepath.EvalSymlinks(full)
	if err != nil || !filepath.IsAbs(full) {
		return fail(422, "folder_missing")
	}
	if info, err := os.Stat(real); err != nil || !info.IsDir() {
		return fail(422, "folder_missing")
	}
	if filepath.Dir(real) == real {
		return fail(422, "folder_whole_disk")
	}
	// Cairn's own data and settings must stay out of reach of every agent.
	for _, own := range []string{s.Data, s.Options.Settings} {
		if x, err := filepath.EvalSymlinks(own); err == nil {
			own = x
		}
		if within(real, own) || within(own, real) {
			return fail(422, "folder_private")
		}
	}
	if in.Person == "" {
		in.Person = w.Person.ID
	} else if _, err := s.Store.Person(r.Context(), in.Person); err != nil {
		return err
	}
	return s.Store.AddFolder(r.Context(), in.Person, full, in.CanChange)
}

func lookFolders(s *Server, r req, w who) (any, error) {
	var in struct{ Path string }
	if err := read(r, &in); err != nil {
		return nil, err
	}
	home, _ := os.UserHomeDir()
	if in.Path == "" {
		in.Path = home
	}
	list, err := os.ReadDir(in.Path)
	if err != nil || !filepath.IsAbs(in.Path) {
		return nil, fail(422, "folder_missing")
	}
	inside := []string{}
	for _, d := range list {
		if d.IsDir() && !strings.HasPrefix(d.Name(), ".") && !strings.HasPrefix(d.Name(), "$") {
			inside = append(inside, d.Name())
		}
	}
	return map[string]any{"path": filepath.Clean(in.Path), "parent": filepath.Dir(filepath.Clean(in.Path)), "inside": inside, "separator": string(filepath.Separator)}, nil
}

// saveKey keeps the key of a setting. Its name in the store follows from the setting.
func saveKey(s *Server, r req, w who) error {
	var in struct{ Setting, Key string }
	if err := read(r, &in); err != nil {
		return err
	}
	f, known := config.Find(in.Setting)
	if !known || f.Kind != "key" || f.Group == "file" {
		return fail(400, "bad_request")
	}
	name := strings.ReplaceAll(strings.TrimSuffix(in.Setting, ".key"), ".", "-") + "-key"
	in.Key = strings.TrimSpace(in.Key)
	if in.Key == "" {
		if err := s.Config.Apply(config.Change{Set: map[string]any{in.Setting: ""}}); err != nil {
			return err
		}
		if err := s.Keys.Delete(name); err != nil && !errors.Is(err, secrets.ErrMissing) {
			return err
		}
		return nil
	}
	if err := s.Keys.Set(name, in.Key); err != nil {
		return &failure{status: 500, code: "key_store", details: err.Error()}
	}
	return s.Config.Apply(config.Change{Set: map[string]any{in.Setting: name}})
}

// ---- Backups and history ----

// restore brings back a copy. Everybody must sign in again, so the owner gets a new link.
func (s *Server) restore(ctx context.Context, file string) (any, error) {
	ctx = context.WithoutCancel(ctx)
	if err := s.App.Restore(ctx, file); err != nil {
		var p config.Problems
		if errors.As(err, &p) {
			return nil, err
		}
		return nil, &failure{status: 422, code: "restore_failed", details: err.Error()}
	}
	link, err := s.Store.NewSignInLink(ctx, s.Owner.ID)
	if err != nil {
		return nil, err
	}
	s.Live.Publish("", "reload", nil)
	return map[string]string{"link": "http://" + s.Addr + "/#sign-in=" + link}, nil
}

func history(s *Server, w http.ResponseWriter, r *http.Request, _ store.Session) {
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Content-Disposition", `attachment; filename="cairn-history.jsonl"`)
	e := json.NewEncoder(w)
	if err := s.Store.EachLine(r.Context(), func(l store.Line) error { return e.Encode(l) }); err != nil {
		panic(http.ErrAbortHandler) // a cut download must not look complete
	}
}

// ---- Health ----

type check struct {
	Name  string `json:"name"`
	State string `json:"state"` // ok, off, or bad
	Say   string `json:"say"`
	Fix   string `json:"fix,omitempty"`
	Code  string `json:"code,omitempty"`
	Place string `json:"place,omitempty"` // the page that fixes it
}

// checks looks at every part. Nothing here calls a model.
func (s *Server) checks(ctx context.Context, p store.Person) ([]check, error) {
	cfg := s.settingsOf(p)
	lang := cfg.Helper.Language
	var out []check
	add := func(name, state, code, place string, args map[string]any) {
		c := check{Name: text.Get(lang, "health."+name, nil), State: state, Say: text.Get(lang, "health."+code, args), Place: place}
		if state != "ok" {
			c.Code = code
			c.Fix = text.Get(lang, "health."+code+".fix", args)
		}
		out = append(out, c)
	}
	admin := p.Role == "owner" || p.Role == "admin"
	if m, known := cfg.Models[cfg.Use.Tasks]; !known {
		add("model", "bad", "model_missing", "/connections", nil)
	} else if _, err := s.Keys.Get(m.Key); m.Key != "" && err != nil {
		add("model", "bad", "model_no_key", "/connections", nil)
	} else if a, err := s.Engine.Tested(ctx, m); err != nil {
		return nil, err
	} else if a == nil {
		add("model", "off", "model_untested", "/connections", nil)
	} else if !a.Reply {
		c := check{Name: text.Get(lang, "health.model", nil), State: "bad", Say: text.Get(lang, "reason."+a.Problem, nil), Fix: text.Get(lang, "health.model_failed.fix", nil), Code: a.Problem, Place: "/connections"}
		out = append(out, c)
	} else {
		add("model", "ok", "model_ok", "/connections", map[string]any{"name": m.Model})
	}
	ids, err := s.Store.Identities(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	phone := slices.ContainsFunc(ids, func(x store.Identity) bool { return x.Channel == "telegram" })
	if name, problem := s.Telegram.State(); problem != "" {
		add("phone", "bad", problem, "/connections/phone", nil)
	} else if cfg.Telegram.Key != "" {
		if _, err := s.Keys.Get(cfg.Telegram.Key); err != nil {
			add("phone", "bad", "telegram_no_key", "/connections/phone", nil)
		} else if name == "" {
			add("phone", "off", "phone_starting", "/connections/phone", nil)
		} else if !phone {
			add("phone", "off", "phone_not_linked", "/connections/phone", nil)
		} else {
			add("phone", "ok", "phone_ok", "/connections/phone", map[string]any{"name": name})
		}
	} else {
		add("phone", "off", "phone_off", "/connections/phone", nil)
	}
	services, err := s.Store.Connections(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	for _, c := range services {
		if c.Enabled && c.Problem != "" {
			code := "service_bad"
			if c.Problem == "sign_in" {
				code = "service_sign_in"
			}
			add("service", "bad", code, "/connections/services", map[string]any{"name": c.Name})
		}
		abilities, err := s.Store.Abilities(ctx, c.ID)
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(abilities, func(a store.Ability) bool { return a.Changed }) {
			add("service", "bad", "service_changed", "/connections/services", map[string]any{"name": c.Name})
		}
	}
	if !admin {
		return out, nil
	}
	if err := s.Config.Broken(); err != nil {
		var x config.Problems
		if errors.As(err, &x) {
			out = append(out, check{Name: text.Get(lang, "health.settings", nil), State: "bad", Say: x[0].Say(lang), Fix: text.Get(lang, "health.settings_broken.fix", nil), Code: "settings_broken", Place: "/settings"})
		}
	}
	list, err := s.Backups.List()
	if err != nil {
		return nil, err
	}
	problem, err := s.Store.Marked(ctx, "backup.problem")
	if err != nil {
		return nil, err
	}
	switch {
	case problem != "":
		add("backup", "bad", "backup_failed", "/settings/data", nil)
	case len(list) == 0:
		add("backup", "off", "backup_none", "/settings/data", nil)
	case time.Since(time.UnixMilli(list[0].MadeAt)) > 3*24*time.Hour:
		add("backup", "bad", "backup_old", "/settings/data", nil)
	default:
		add("backup", "ok", "backup_ok", "/settings/data", map[string]any{"time": time.UnixMilli(list[0].MadeAt).In(cfg.Zone()).Format("2006-01-02 15:04")})
	}
	if free, err := FreeSpace(s.Data); err == nil && free < 1<<30 {
		add("disk", "bad", "disk_full", "/settings", map[string]any{"mb": free >> 20})
	} else {
		add("disk", "ok", "disk_ok", "/settings", map[string]any{"mb": app.Used(s.Data) >> 20, "gb": cfg.Keep.DiskGB})
	}
	last, err := s.Store.Marked(ctx, "clock.last")
	if err != nil {
		return nil, err
	}
	var at int64
	_, _ = fmt.Sscan(last, &at)
	if now := time.Now(); now.Year() < 2026 || at > now.Add(10*time.Minute).UnixMilli() {
		add("clock", "bad", "clock_wrong", "/settings", nil)
	} else {
		add("clock", "ok", "clock_ok", "/settings", map[string]any{"time": now.In(cfg.Zone()).Format("15:04"), "zone": now.In(cfg.Zone()).Format("MST")})
	}
	if n, err := s.Store.Marked(ctx, "history.problem"); err != nil {
		return nil, err
	} else if n != "" {
		add("history", "bad", "history_changed", "/settings", map[string]any{"line": n})
	}
	return out, nil
}

// ---- Other programs ----

func completions(s *Server, w http.ResponseWriter, r *http.Request, who store.Session) {
	var in struct {
		Model    string
		Stream   bool
		Messages []struct {
			Role    string
			Content json.RawMessage
		}
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		s.answerError(w, fail(400, "bad_request"))
		return
	}
	var before strings.Builder
	last := ""
	for i, m := range in.Messages {
		var words string
		if json.Unmarshal(m.Content, &words) != nil {
			var parts []struct{ Text string }
			_ = json.Unmarshal(m.Content, &parts)
			for _, p := range parts {
				words += p.Text
			}
		}
		if i == len(in.Messages)-1 {
			last = words
		} else {
			fmt.Fprintf(&before, "%s: %s\n", m.Role, words)
		}
	}
	if strings.TrimSpace(last) == "" {
		s.answerError(w, fail(400, "empty_message"))
		return
	}
	if before.Len() > 0 {
		last = "Earlier in this conversation:\n" + before.String() + "\nNow:\n" + last
	}
	ctx := r.Context()
	agents, err := s.Store.Agents(ctx, who.Person.ID)
	if err != nil {
		s.answerError(w, err)
		return
	}
	agent := ""
	for _, a := range agents { // the model's name may be an agent's name
		if strings.EqualFold(a.Name, in.Model) {
			agent = a.ID
		}
	}
	a, err := s.Store.Agent(ctx, who.Person.ID, agent)
	if err != nil {
		s.answerError(w, err)
		return
	}
	c, err := s.Store.CreateChat(ctx, who.Person.ID, a.ID, "api", "")
	if err != nil {
		s.answerError(w, err)
		return
	}
	t, _, err := s.Engine.Ask(ctx, engine.Ask{Person: who.Person.ID, Chat: c.ID, Text: last})
	if err != nil {
		s.answerError(w, err)
		return
	}
	t, answer, err := s.wait(ctx, who.Person.ID, t.ID)
	if err != nil {
		return
	}
	if answer == "" {
		answer = text.Get(s.speaks(who.Person), "reason."+t.Reason, nil)
	}
	base := map[string]any{"id": t.ID, "created": t.CreatedAt / 1000, "model": a.Name}
	if !in.Stream {
		base["object"], base["choices"] = "chat.completion", []any{map[string]any{"index": 0, "finish_reason": "stop", "message": map[string]string{"role": "assistant", "content": answer}}}
		b, _ := json.Marshal(base)
		writeJSON(w, 200, b)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	base["object"] = "chat.completion.chunk"
	for _, x := range []map[string]any{{"index": 0, "delta": map[string]string{"role": "assistant", "content": answer}, "finish_reason": nil}, {"index": 0, "delta": map[string]string{}, "finish_reason": "stop"}} {
		base["choices"] = []any{x}
		b, _ := json.Marshal(base)
		fmt.Fprintf(w, "data: %s\n\n", b)
	}
	fmt.Fprint(w, "data: [DONE]\n\n")
}

// wait returns when a task is finished, or needs its person.
func (s *Server) wait(ctx context.Context, person, id string) (store.Task, string, error) {
	_, _, c, stop := s.Live.Subscribe(person, "")
	defer stop()
	for {
		t, err := s.Store.Task(ctx, person, id)
		if err != nil {
			return t, "", err
		}
		if t.State == "finished" || (t.State == "waiting" && (t.Reason == engine.WaitApproval || t.Reason == engine.WaitQuestion)) {
			list, err := s.Store.TaskMessages(ctx, person, id)
			return t, store.LastWords(list), err
		}
		select {
		case <-ctx.Done():
			return t, "", ctx.Err()
		case <-c:
		case <-time.After(2 * time.Second):
		}
	}
}
