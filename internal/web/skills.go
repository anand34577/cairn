package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	"cairn/internal/config"
	"cairn/internal/engine"
	"cairn/internal/gate"
	"cairn/internal/skills"
	"cairn/internal/store"
)

func skillRoutes() []route {
	return []route{
		// Skills
		{Method: "GET", Path: "/skills", Summary: "List skills: your own and shared ones, without their text", run: func(s *Server, r req, w who) (any, error) {
			list, err := s.Store.Skills(r.Context(), w.Person.ID)
			out := []skillView{}
			for _, k := range list {
				v := skillView{Skill: k, Mine: k.Person == w.Person.ID, Size: len(k.Body), FileCount: len(k.Files)}
				v.Body, v.Files = "", nil
				out = append(out, v)
			}
			return out, err
		}},
		{Method: "GET", Path: "/skills/ready", Summary: "Ready-made skills that come with Cairn", run: func(*Server, req, who) (any, error) { return skills.Ready(), nil }},
		{Method: "POST", Path: "/skills/look", Summary: "Read skills from a file, a web address or a pasted text, without adding them", most: mostFile, run: lookForSkills},
		{Method: "POST", Path: "/skills", Summary: "Add a skill", run: saveSkill},
		{Method: "GET", Path: "/skills/{id}", Summary: "Read one skill", run: func(s *Server, r req, w who) (any, error) {
			k, err := s.Store.Skill(r.Context(), w.Person.ID, r.PathValue("id"))
			return skillView{Skill: k, Mine: k.Person == w.Person.ID, Size: len(k.Body), FileCount: len(k.Files)}, err
		}},
		{Method: "PATCH", Path: "/skills/{id}", Summary: "Change a skill, switch it on or off, or accept a suggested one", run: saveSkill},
		{Method: "POST", Path: "/skills/{id}/choose", Summary: "Give a skill to an agent or take it away, for yourself. An empty agent means all of them, null returns to the usual", run: ok(func(s *Server, r req, w who) error {
			var in struct {
				Agent   string
				Allowed *bool
			}
			if err := read(r, &in); err != nil {
				return err
			}
			if _, err := s.Store.Skill(r.Context(), w.Person.ID, r.PathValue("id")); err != nil {
				return err
			}
			if in.Agent != "" {
				if _, err := s.Store.Agent(r.Context(), w.Person.ID, in.Agent); err != nil {
					return err
				}
			}
			defer s.Live.Publish(w.Person.ID, "skills.changed", nil)
			return s.Store.ChooseSkill(r.Context(), w.Person.ID, r.PathValue("id"), in.Agent, in.Allowed)
		})},
		{Method: "POST", Path: "/skills/{id}/undo", Summary: "Return a skill to its earlier version", run: ok(func(s *Server, r req, w who) error {
			k, err := s.ownSkill(r, w)
			if err != nil {
				return err
			}
			defer s.Live.Publish("", "skills.changed", nil)
			err = s.Store.UndoSkill(r.Context(), w.Person.ID, k)
			if errors.Is(err, store.ErrNotFound) {
				return fail(409, "no_earlier")
			}
			return err
		})},
		{Method: "GET", Path: "/skills/{id}/file", Summary: "Download a skill as a SKILL.md or zip that other programs can read", raw: func(s *Server, w http.ResponseWriter, r *http.Request, who store.Session) {
			k, err := s.Store.Skill(r.Context(), who.Person.ID, r.PathValue("id"))
			var name string
			var b []byte
			if err == nil {
				name, b, err = skills.Write(k)
			}
			if err != nil {
				s.answerError(w, err)
				return
			}
			give(w, name, b)
		}},
		{Method: "DELETE", Path: "/skills/{id}", Summary: "Remove a skill", run: ok(func(s *Server, r req, w who) error {
			if _, err := s.ownSkill(r, w); err != nil {
				return err
			}
			defer s.Live.Publish("", "skills.changed", nil)
			return s.Store.RemoveSkill(r.Context(), w.Person.ID, r.PathValue("id"))
		})},

		// What agents have
		{Method: "GET", Path: "/agents/{id}/sees", Summary: "Everything an agent is told and can do, in one chat with ?chat=", run: func(s *Server, r req, w who) (any, error) {
			a, err := s.Store.Agent(r.Context(), w.Person.ID, r.PathValue("id"))
			if err != nil {
				return nil, err
			}
			c := store.Chat{}
			if id := r.URL.Query().Get("chat"); id != "" {
				if c, err = s.Store.Chat(r.Context(), w.Person.ID, id); err != nil {
					return nil, err
				}
			}
			v, err := s.Engine.Sees(r.Context(), w.Person, a.ID, c)
			return v, plainError(err)
		}},
		{Method: "GET", Path: "/tools", Summary: "Every ability, and which of your agents has it", run: toolList},
		{Method: "POST", Path: "/tools/{name}/block", Summary: "Switch an ability off for everyone, or on again", need: "owner", run: ok(blockTool)},

		// One chat
		{Method: "PATCH", Path: "/chats/{id}", Summary: "Rename or pin a chat, or choose its model, thinking and abilities", run: ok(func(s *Server, r req, w who) error {
			var in store.ChatChange
			if err := read(r, &in); err != nil {
				return err
			}
			if in.Title != nil {
				if *in.Title = store.Title(*in.Title); *in.Title == "" {
					return fail(422, "needs_name")
				}
			}
			if in.Options != nil {
				if err := s.checkOptions(*in.Options); err != nil {
					return err
				}
			}
			defer s.Live.Publish(w.Person.ID, "chat.updated", map[string]string{"chat_id": r.PathValue("id")})
			return s.Store.ChangeChat(r.Context(), w.Person.ID, r.PathValue("id"), in)
		})},
		{Method: "DELETE", Path: "/chats/{id}", Summary: "Delete every word of a chat. What was done and what it cost stays in the history", run: ok(func(s *Server, r req, w who) error {
			why, err := s.Store.RemoveChat(r.Context(), w.Person.ID, r.PathValue("id"))
			switch {
			case err != nil:
				return err
			case why == "busy":
				return fail(409, "chat_busy")
			case why == "job":
				return fail(409, "chat_job")
			}
			s.Live.Publish(w.Person.ID, "chat.updated", map[string]string{"chat_id": r.PathValue("id")})
			return nil
		})},
		{Method: "GET", Path: "/chats/{id}/state", Summary: "How full a chat is, its summary, and what was chosen for it", run: func(s *Server, r req, w who) (any, error) {
			return s.Engine.ChatState(r.Context(), w.Person, r.PathValue("id"))
		}},
		{Method: "POST", Path: "/chats/{id}/tidy", Summary: "Sum up the chat so far, so that it takes less space", run: ok(func(s *Server, r req, w who) error {
			var in struct{ Focus string }
			if err := read(r, &in); err != nil {
				return err
			}
			return plainError(s.Engine.Tidy(r.Context(), w.Person, r.PathValue("id"), in.Focus))
		})},
		{Method: "PUT", Path: "/chats/{id}/summary", Summary: "Correct the summary of a chat. An empty one sends the whole chat again", run: ok(func(s *Server, r req, w who) error {
			var in struct{ Text string }
			if err := read(r, &in); err != nil {
				return err
			}
			c, err := s.Store.Chat(r.Context(), w.Person.ID, r.PathValue("id"))
			if err != nil {
				return err
			}
			words := strings.TrimSpace(in.Text)
			if words == "" {
				defer s.Live.Publish(w.Person.ID, "chat.updated", map[string]string{"chat_id": c.ID})
				return s.Store.DropSummary(r.Context(), w.Person.ID, c.ID)
			}
			if c.Upto == "" {
				return fail(409, "nothing_to_tidy")
			}
			if len(words) > 20_000 {
				return fail(413, "too_large")
			}
			return s.Engine.KeepSummary(r.Context(), c, words, c.Upto)
		})},
		{Method: "GET", Path: "/chats/{id}/file", Summary: "Download a chat as text", raw: func(s *Server, w http.ResponseWriter, r *http.Request, who store.Session) {
			name, b, err := chatFile(s, r, who)
			if err != nil {
				s.answerError(w, err)
				return
			}
			give(w, name, b)
		}},

		// Commands
		{Method: "GET", Path: "/commands", Summary: "The commands that begin with a slash, and the skills of an agent with ?agent=", run: func(s *Server, r req, w who) (any, error) {
			agent := r.URL.Query().Get("agent")
			a, err := s.Store.Agent(r.Context(), w.Person.ID, agent)
			if err != nil {
				return nil, err
			}
			list, err := s.Store.SkillsFor(r.Context(), w.Person.ID, a.ID)
			had := []engine.Command{}
			for _, k := range list {
				had = append(had, engine.Command{Name: k.Name, About: k.About, Args: true})
			}
			return map[string]any{"commands": engine.Commands(s.settingsOf(w.Person).Helper.Language), "skills": had}, err
		}},
		{Method: "POST", Path: "/commands", Summary: "Carry out a command such as /status", run: func(s *Server, r req, w who) (any, error) {
			var in struct{ Chat, Agent, Text string }
			if err := read(r, &in); err != nil {
				return nil, err
			}
			at := engine.Place{Channel: "web"}
			if in.Chat != "" {
				var err error
				if at.Chat, err = s.Store.Chat(r.Context(), w.Person.ID, in.Chat); err != nil {
					return nil, err
				}
			} else if in.Agent != "" {
				a, err := s.Store.Agent(r.Context(), w.Person.ID, in.Agent)
				if err != nil {
					return nil, err
				}
				at.Chat.Agent = a.ID
			}
			said, known, err := s.Engine.Do(r.Context(), w.Person, at, in.Text)
			if err == nil && said.Later != nil {
				said = said.Later(r.Context())
			}
			return map[string]any{"known": known, "text": said.Text, "choices": said.Choices, "chat": said.Chat}, err
		}},
	}
}

func give(w http.ResponseWriter, name string, b []byte) {
	kind := "text/markdown; charset=utf-8"
	if strings.HasSuffix(name, ".zip") {
		kind = "application/zip"
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	_, _ = w.Write(b)
}

// plainError turns a code of the engine into an answer for the page.
func plainError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, engine.ErrBusy):
		return fail(409, "chat_busy")
	case errors.Is(err, engine.ErrNothing):
		return fail(409, "nothing_to_tidy")
	case errors.Is(err, store.ErrNotFound), errors.Is(err, context.Canceled):
		return err
	case err.Error() == "no_model":
		return fail(409, "no_model")
	}
	return &failure{status: 502, code: "ai_problem", details: err.Error()}
}

type skillView struct {
	store.Skill
	Mine      bool `json:"mine"`
	Size      int  `json:"size"`
	FileCount int  `json:"file_count"`
}

func (s *Server) ownSkill(r req, w who) (store.Skill, error) {
	k, err := s.Store.Skill(r.Context(), w.Person.ID, r.PathValue("id"))
	if err == nil && (k.Person != w.Person.ID || strings.HasPrefix(k.Source, "plugin:")) {
		err = fail(403, "not_your_skill")
	}
	return k, err
}

func saveSkill(s *Server, r req, w who) (any, error) {
	if w.Person.Role == "viewer" {
		return nil, fail(403, "not_allowed")
	}
	f := skills.Found{Skill: store.Skill{Person: w.Person.ID, Use: "auto", Everyone: true, State: "on", Origin: "owner", Needs: []string{}}}
	if r.PathValue("id") != "" {
		var err error
		if f.Skill, err = s.ownSkill(r, w); err != nil {
			return nil, err
		}
	}
	var in struct {
		Name, About, Body, Use, State, Source *string
		Files                                 *[]store.SkillFile
		Needs, Agents                         *[]string
		Everyone, Shared                      *bool
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}
	for _, x := range []struct{ from, to *string }{{in.Name, &f.Name}, {in.About, &f.About}, {in.Body, &f.Body}, {in.Use, &f.Use}, {in.State, &f.State}} {
		if x.from != nil {
			*x.to = strings.TrimSpace(*x.from)
		}
	}
	if in.Source != nil && f.ID == "" {
		if f.Source = *in.Source; f.Source != "" {
			f.Origin = "outside"
		}
	}
	if in.Files != nil {
		f.Files = *in.Files
	}
	if in.Needs != nil {
		f.Needs = *in.Needs
	}
	if in.Everyone != nil {
		f.Everyone = *in.Everyone
	}
	if in.Shared != nil {
		if *in.Shared && w.Person.Role == "member" {
			return nil, fail(403, "not_allowed") // it would guide other people's agents
		}
		f.Shared = *in.Shared
	}
	f.About = strings.Join(strings.Fields(f.About), " ")
	for i, x := range f.Files {
		f.Files[i].Name = strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(x.Name, "\\", "/")), "/")
	}
	err := skills.Check(&f)
	switch {
	case !skills.NameRule.MatchString(f.Name):
		return nil, fail(422, "skill_name")
	case f.About == "" || errors.Is(err, skills.ErrNone):
		return nil, fail(422, "skill_empty")
	case err != nil || len([]rune(f.About)) > skills.MostAbout || len(f.Needs) > 50 || len(f.Source) > 500:
		return nil, fail(413, "skill_large")
	case f.Use != "auto" && f.Use != "asked", f.State != "on" && f.State != "off", strings.HasPrefix(f.Source, "plugin:"):
		return nil, fail(400, "bad_request")
	}
	if in.Agents != nil {
		for _, id := range *in.Agents {
			if _, err := s.Store.Agent(r.Context(), w.Person.ID, id); err != nil {
				return nil, err
			}
		}
	}
	if err := s.Store.SaveSkill(r.Context(), w.Person.ID, &f.Skill, 0, 0); err != nil {
		return nil, err
	}
	if in.Agents != nil {
		yes := true
		for _, id := range *in.Agents {
			if err := s.Store.ChooseSkill(r.Context(), w.Person.ID, f.ID, id, &yes); err != nil {
				return nil, err
			}
		}
	}
	s.Live.Publish("", "skills.changed", nil)
	return skillView{Skill: f.Skill, Mine: true, Size: len(f.Body), FileCount: len(f.Files)}, nil
}

// lookForSkills reads skills and says what stands out in them. Nothing is saved.
func lookForSkills(s *Server, r req, w who) (any, error) {
	if w.Person.Role == "viewer" {
		return nil, fail(403, "not_allowed")
	}
	var b []byte
	name, inside, source := "", "", ""
	if h := r.Header.Get("X-File-Name"); h != "" {
		var err error
		if name, err = url.PathUnescape(h); err != nil {
			return nil, fail(400, "bad_request")
		}
		if b, err = io.ReadAll(r.Body); err != nil {
			return nil, err
		}
		source = name
	} else {
		var in struct{ Address, Text string }
		if err := read(r, &in); err != nil {
			return nil, err
		}
		if b = []byte(in.Text); in.Address != "" {
			cfg := s.settingsOf(w.Person)
			if cfg.Safety.LocalOnly {
				return nil, fail(409, "local_only")
			}
			address := strings.TrimSpace(in.Address)
			if !strings.Contains(address, "://") {
				address = "https://" + address
			}
			source = address
			address, inside = skills.Address(address)
			if code := s.Web.Check(cfg, address); code != "" {
				return nil, fail(422, "skill_address")
			}
			ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
			defer cancel()
			got, err := s.Web.Get(ctx, cfg, address, map[string]string{"Accept": "*/*"}, mostFile)
			if err != nil || got.Status != 200 {
				return nil, fail(502, "skill_unreachable")
			}
			if strings.Contains(got.Kind, "text/html") || bytes.HasPrefix(bytes.ToLower(bytes.TrimSpace(got.Body)), []byte("<!doctype html")) {
				return nil, fail(422, "skill_page")
			}
			b = got.Body
			if u, err := url.Parse(address); err == nil {
				name = u.Path
			}
		}
	}
	found, err := skills.Read(b, name, inside)
	switch {
	case errors.Is(err, skills.ErrLarge):
		return nil, fail(413, "skill_large")
	case errors.Is(err, skills.ErrDamage):
		return nil, fail(422, "skill_damaged")
	case err != nil:
		return nil, fail(422, "skill_none")
	}
	had, err := s.Store.Skills(r.Context(), w.Person.ID)
	if err != nil {
		return nil, err
	}
	for i := range found {
		if slices.ContainsFunc(had, func(k store.Skill) bool { return k.Name == found[i].Name && k.Person == w.Person.ID }) {
			found[i].Warnings = append(found[i].Warnings, skills.Warning{Code: "taken", Detail: found[i].Name})
		}
	}
	return map[string]any{"found": found, "source": source}, nil
}

// ---- Abilities ----

type toolView struct {
	engine.Offer
	Blocked bool     `json:"blocked"`
	Agents  []string `json:"agents"` // who has it
}

func toolList(s *Server, r req, w who) (any, error) {
	offers, err := s.Engine.Offers(r.Context(), w.Person)
	if err != nil {
		return nil, err
	}
	agents, err := s.Store.Agents(r.Context(), w.Person.ID)
	if err != nil {
		return nil, err
	}
	blocked := s.Config.Current().Block.Abilities
	out := []toolView{}
	for _, o := range offers {
		v := toolView{Offer: o, Blocked: gate.Matches(blocked, o.Name), Agents: []string{}}
		for _, a := range agents {
			if gate.Matches(a.Abilities, o.Name) {
				v.Agents = append(v.Agents, a.ID)
			}
		}
		out = append(out, v)
	}
	return out, nil
}

func blockTool(s *Server, r req, w who) error {
	var in struct{ On bool }
	if err := read(r, &in); err != nil {
		return err
	}
	name := r.PathValue("name")
	list := slices.Clone(s.Config.Current().Block.Abilities)
	if in.On {
		if gate.Matches(list, name) {
			return nil
		}
		list = append(list, name)
	} else {
		list = slices.DeleteFunc(list, func(x string) bool { return strings.EqualFold(x, name) })
		if gate.Matches(list, name) {
			return fail(409, "blocked_by_pattern")
		}
	}
	return s.Config.Apply(config.Change{Set: map[string]any{"block.abilities": list}})
}

func (s *Server) checkOptions(o store.ChatOptions) error {
	if o.Model != "" {
		if _, known := s.Config.Current().Models[o.Model]; !known {
			return fail(422, "bad_request")
		}
	}
	if o.Thinking != "" && !slices.Contains(engine.Levels, o.Thinking) {
		return fail(422, "bad_request")
	}
	if len(o.Off) > 500 || len(strings.Join(o.Off, "")) > 20_000 {
		return fail(413, "too_large")
	}
	return nil
}

func chatFile(s *Server, r req, w who) (string, []byte, error) {
	c, err := s.Store.Chat(r.Context(), w.Person.ID, r.PathValue("id"))
	if err != nil {
		return "", nil, err
	}
	list, err := s.Store.Messages(r.Context(), w.Person.ID, c.ID, 100_000)
	if err != nil {
		return "", nil, err
	}
	agent, err := s.Store.AnyAgent(r.Context(), c.Agent)
	if err != nil {
		return "", nil, err
	}
	zone := s.settingsOf(w.Person).Zone()
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n", c.Title)
	for _, m := range list {
		from := map[string]string{"owner": w.Person.Name, "helper": agent.Name}[m.Sender]
		if from == "" {
			from = "Cairn"
		}
		fmt.Fprintf(&b, "\n**%s** · %s\n\n%s\n", from, time.UnixMilli(m.CreatedAt).In(zone).Format("2 Jan 2006 15:04"), m.Text)
		for _, f := range m.Files {
			fmt.Fprintf(&b, "\n[%s]\n", f.Name)
		}
	}
	name := skills.Name(c.Title)
	if name == "" {
		name = "chat"
	}
	return name + ".md", []byte(b.String()), nil
}
