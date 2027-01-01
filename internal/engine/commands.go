package engine

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"cairn/internal/brain"
	"cairn/internal/gate"
	"cairn/internal/jobs"
	"cairn/internal/store"
	"cairn/internal/text"
)

// Commands are short orders that Cairn itself carries out. No AI is asked.
// They are the same on the page and in a chat app.

// Command describes one for the menus. Its words are command.<name>.
type Command struct {
	Name  string `json:"name"`
	About string `json:"about"`
	// Args is true when something useful can follow the name.
	Args bool `json:"args"`
}

var commandNames = []struct {
	name  string
	args  bool
	other []string
}{
	{"help", false, []string{"start", "commands"}}, {"new", false, []string{"reset", "clear"}}, {"agent", true, []string{"agents"}}, {"model", true, []string{"models"}}, {"think", true, []string{"thinking"}},
	{"skills", false, []string{"skill"}}, {"tools", false, []string{"abilities"}}, {"look", true, nil}, {"context", false, nil}, {"tidy", true, []string{"compact", "summarize"}},
	{"stop", false, nil}, {"stopall", false, nil}, {"status", false, nil}, {"again", false, []string{"retry"}}, {"undo", false, nil},
	{"spent", false, []string{"cost", "usage"}}, {"memory", false, nil}, {"remember", true, nil}, {"jobs", false, nil}, {"language", true, []string{"lang"}}, {"me", false, []string{"whoami"}},
}

// Commands lists them in one language.
func Commands(lang string) []Command {
	out := []Command{}
	for _, c := range commandNames {
		out = append(out, Command{c.name, text.Get(lang, "command."+c.name, nil), c.args})
	}
	return out
}

// Choice is an answer that is itself a command.
type Choice struct {
	Text    string `json:"text"`
	Command string `json:"command"`
}

// Said is what a command answers.
type Said struct {
	Text    string   `json:"text"`
	Choices []Choice `json:"choices,omitempty"`
	Chat    string   `json:"chat,omitempty"` // the chat to go on in, when it is a new one
	// Later takes longer, because it asks the AI.
	Later func(context.Context) Said `json:"-"`
}

// Place is where a command was written.
type Place struct {
	Chat              store.Chat // empty before the first message
	Channel, External string
}

var oneWord = regexp.MustCompile(`^/[a-zA-Z][a-zA-Z0-9_-]*(@\w+)?$`)

// Do carries out a command. It answers false when the words are none, so they
// are for the agent. A skill is used by its name in the same way, and is for
// the agent too.
func (e *Engine) Do(ctx context.Context, p store.Person, at Place, words string) (Said, bool, error) {
	words = strings.TrimSpace(words)
	parts := strings.Fields(words)
	if len(parts) == 0 || !oneWord.MatchString(parts[0]) {
		return Said{}, false, nil
	}
	name, _, _ := strings.Cut(strings.ToLower(parts[0][1:]), "@")
	rest := strings.TrimSpace(words[len(parts[0]):])
	s := e.Settings().For(p.Language, p.TimeZone)
	get := func(key string, args map[string]any) string {
		return text.Get(s.Helper.Language, key, args)
	}
	agent := at.Chat.Agent
	if agent == "" {
		if a, err := e.Store.Agent(ctx, p.ID, ""); err == nil {
			agent = a.ID
		}
	}
	// A skill with the name of a command stays reachable by asking for it.
	known := ""
	for _, c := range commandNames {
		if c.name == name || slices.Contains(c.other, name) {
			known = c.name
		}
	}
	if known == "" {
		if k, err := e.named(ctx, p.ID, agent, words); err != nil || k != "" {
			return Said{}, false, err
		}
		if len(parts) > 1 {
			return Said{}, false, nil // ordinary words that begin with a slash
		}
		return Said{Text: get("command.unknown", map[string]any{"name": parts[0]})}, true, nil
	}
	say := func(key string, args map[string]any) (Said, bool, error) {
		return Said{Text: get(key, args)}, true, nil
	}
	fail := func(err error) (Said, bool, error) { return Said{}, true, err }
	option := func(key string, change func(*store.ChatOptions), args map[string]any) (Said, bool, error) {
		if at.Chat.ID == "" {
			c, err := e.Store.CreateChat(ctx, p.ID, agent, at.Channel, at.External)
			if err != nil {
				return fail(err)
			}
			at.Chat = c
		}
		o := at.Chat.Options
		change(&o)
		if err := e.Store.ChangeChat(ctx, p.ID, at.Chat.ID, store.ChatChange{Options: &o}); err != nil {
			return fail(err)
		}
		e.Live.Publish(p.ID, "chat.updated", map[string]string{"chat_id": at.Chat.ID})
		return Said{Text: get(key, args), Chat: at.Chat.ID}, true, nil
	}

	switch known {
	case "help":
		var b strings.Builder
		b.WriteString(get("phone.help", nil) + "\n")
		for _, c := range Commands(s.Helper.Language) {
			if c.Name != "help" {
				fmt.Fprintf(&b, "\n/%s  %s", c.Name, c.About)
			}
		}
		return Said{Text: b.String()}, true, nil

	case "new":
		if _, err := e.Store.Agent(ctx, p.ID, agent); err != nil { // it was removed
			agent = ""
			if a, err := e.Store.Agent(ctx, p.ID, ""); err == nil {
				agent = a.ID
			}
		}
		c, err := e.Store.CreateChat(ctx, p.ID, agent, at.Channel, at.External)
		if err != nil {
			return fail(err)
		}
		return Said{Text: get("phone.new", nil), Chat: c.ID}, true, nil

	case "agent":
		list, err := e.Store.Agents(ctx, p.ID)
		if err != nil {
			return fail(err)
		}
		out := Said{}
		for _, a := range list {
			if rest != "" && (a.ID == rest || strings.EqualFold(a.Name, rest)) {
				c, err := e.Store.CreateChat(ctx, p.ID, a.ID, at.Channel, at.External)
				if err != nil {
					return fail(err)
				}
				return Said{Text: get("phone.agent_now", map[string]any{"name": a.Name}), Chat: c.ID}, true, nil
			}
			out.Choices = append(out.Choices, Choice{a.Name, "/agent " + a.ID})
		}
		now, err := e.Store.AnyAgent(ctx, agent)
		if err != nil {
			return fail(err)
		}
		out.Choices = out.Choices[:min(len(out.Choices), 50)]
		if out.Text = get("phone.agents", map[string]any{"name": now.Name}); rest != "" {
			out.Text = get("phone.agent_unknown", map[string]any{"name": rest}) + "\n\n" + out.Text
		}
		return out, true, nil

	case "model":
		names := []string{}
		for n := range s.Models {
			names = append(names, n)
		}
		slices.Sort(names)
		if rest != "" {
			for _, n := range names {
				if strings.EqualFold(n, rest) || strings.EqualFold(s.Models[n].Model, rest) {
					return option("command.model_now", func(o *store.ChatOptions) { o.Model = n }, map[string]any{"name": s.Models[n].Model})
				}
			}
			if rest == "-" {
				return option("command.model_usual", func(o *store.ChatOptions) { o.Model = "" }, nil)
			}
		}
		out := Said{Text: get("command.model_choose", map[string]any{"name": e.modelNow(ctx, p, agent, at.Chat)}), Choices: []Choice{{get("command.usual", nil), "/model -"}}}
		for _, n := range names[:min(len(names), 30)] {
			out.Choices = append(out.Choices, Choice{s.Models[n].Model, "/model " + n})
		}
		return out, true, nil

	case "think":
		level := strings.ToLower(rest)
		if level == "-" {
			return option("command.think_usual", func(o *store.ChatOptions) { o.Thinking = "" }, nil)
		}
		if slices.Contains(Levels, level) {
			return option("command.think_now", func(o *store.ChatOptions) { o.Thinking = level }, map[string]any{"level": get("think."+level, nil)})
		}
		r, model, err := e.imagine(ctx, p, agent, at.Chat)
		if err != nil {
			return say("reason.no_model", nil)
		}
		now, with := e.thinking(ctx, r, model)
		if with == "" {
			return say("command.think_cannot", map[string]any{"name": s.Models[model].Model})
		}
		if now == "" {
			now = "usual"
		}
		out := Said{Text: get("command.think_choose", map[string]any{"level": get("think."+now, nil)}), Choices: []Choice{{get("command.usual", nil), "/think -"}}}
		for _, x := range Levels {
			out.Choices = append(out.Choices, Choice{get("think."+x, nil), "/think " + x})
		}
		return out, true, nil

	case "look":
		on := !at.Chat.Options.LookOnly
		if rest != "" {
			on = !slices.Contains([]string{"off", "no", "-"}, strings.ToLower(rest))
		}
		key := "command.look_off"
		if on {
			key = "command.look_on"
		}
		return option(key, func(o *store.ChatOptions) { o.LookOnly = on }, nil)

	case "skills":
		list, err := e.Store.SkillsFor(ctx, p.ID, agent)
		if err != nil {
			return fail(err)
		}
		if len(list) == 0 {
			return say("command.skills_none", nil)
		}
		var b strings.Builder
		b.WriteString(get("command.skills_have", nil) + "\n")
		for _, k := range list {
			fmt.Fprintf(&b, "\n/%s\n%s\n", strings.ReplaceAll(k.Name, "-", "_"), cut(k.About, 200))
		}
		return Said{Text: b.String()}, true, nil

	case "tools":
		v, err := e.Sees(ctx, p, agent, at.Chat)
		if err != nil {
			return say("reason.no_model", nil)
		}
		var b strings.Builder
		b.WriteString(get("command.tools_have", map[string]any{"name": v.Agent}) + "\n")
		off := 0
		for _, t := range v.Tools {
			if t.State != "has" {
				off++
				continue
			}
			line := "\n• " + abilityName(s.Helper.Language, t.Name)
			if t.Kind == gate.Careful || t.Kind == gate.Never {
				line += " (" + get("command.asks_first", nil) + ")"
			}
			b.WriteString(line)
		}
		if off > 0 {
			b.WriteString("\n\n" + get("command.tools_not", map[string]any{"n": off}))
		}
		return Said{Text: b.String()}, true, nil

	case "context":
		if at.Chat.ID == "" {
			return say("command.tidy_nothing", nil)
		}
		c, err := e.ChatState(ctx, p, at.Chat.ID)
		if err != nil {
			return fail(err)
		}
		percent := int64(0)
		if c.Most > 0 {
			percent = min(100, c.Used*100/c.Most)
		}
		out := Said{Text: get("command.context_now", map[string]any{"percent": percent, "used": c.Used, "most": c.Most, "model": s.Models[c.Model].Model})}
		if c.Hidden > 0 {
			out.Text += "\n" + get("command.context_summary", map[string]any{"n": c.Hidden})
		}
		out.Choices = []Choice{{get("command.tidy_button", nil), "/tidy"}}
		return out, true, nil

	case "tidy":
		if at.Chat.ID == "" {
			return say("command.tidy_nothing", nil)
		}
		return Said{Text: get("command.tidy_start", nil), Later: func(ctx context.Context) Said {
			err := e.Tidy(ctx, p, at.Chat.ID, rest)
			switch {
			case err == nil:
				return Said{Text: get("command.tidy_done", nil)}
			case errors.Is(err, ErrBusy):
				return Said{Text: get("error.chat_busy", nil)}
			case errors.Is(err, ErrNothing):
				return Said{Text: get("command.tidy_nothing", nil)}
			}
			return Said{Text: e.why(s.Helper.Language, err)}
		}}, true, nil

	case "stop":
		open, err := e.Store.OpenTasks(ctx)
		if err != nil {
			return fail(err)
		}
		for _, x := range open {
			if x.Person == p.ID && x.ChatID == at.Chat.ID && at.Chat.ID != "" {
				if err := e.Stop(ctx, p.ID, x.ID); err != nil {
					return fail(err)
				}
				return say("phone.stopped", map[string]any{"title": x.Title})
			}
		}
		return say("phone.nothing", nil)

	case "stopall":
		n, err := e.StopAll(ctx, p.ID)
		if err == nil {
			err = e.Store.PauseJobs(ctx, p.ID)
		}
		if err != nil {
			return fail(err)
		}
		return say("phone.stopped_all", map[string]any{"n": n})

	case "status":
		open, err := e.Store.OpenTasks(ctx)
		if err != nil {
			return fail(err)
		}
		var b strings.Builder
		for _, x := range open {
			if x.Person == p.ID && x.Parent == "" {
				state := x.State
				if x.State == "waiting" {
					state = "waiting_" + x.Reason
				}
				fmt.Fprintf(&b, "• %s: %s\n", x.Title, get("state."+state, nil))
			}
		}
		if b.Len() == 0 {
			return say("phone.nothing", nil)
		}
		return Said{Text: b.String()}, true, nil

	case "again":
		list, err := e.Store.Messages(ctx, p.ID, at.Chat.ID, 50)
		if err != nil {
			return fail(err)
		}
		for i := len(list) - 1; i >= 0; i-- {
			if list[i].TaskID == "" {
				continue
			}
			t, err := e.Store.Task(ctx, p.ID, list[i].TaskID)
			if err != nil {
				return fail(err)
			}
			if t.State != "finished" {
				return say("error.chat_busy", nil)
			}
			if _, err := e.Retry(ctx, p.ID, t.ID); err != nil {
				return fail(err)
			}
			return say("command.again_now", map[string]any{"title": t.Title})
		}
		return say("phone.nothing", nil)

	case "undo":
		id, what, err := e.Store.LastUndo(ctx, p.ID, at.Chat.ID)
		if errors.Is(err, store.ErrNotFound) {
			return say("command.undo_nothing", nil)
		}
		if err != nil {
			return fail(err)
		}
		if err := e.UndoStep(ctx, p.ID, id); err != nil {
			return say("error.undo_changed", nil)
		}
		return say("command.undone", map[string]any{"name": abilityName(s.Helper.Language, what)})

	case "spent":
		month, err := e.Store.MonthSpent(ctx, p.ID, s.Month())
		if err != nil {
			return fail(err)
		}
		days, err := e.Store.SpentByDay(ctx, p.ID, s.Month())
		if err != nil {
			return fail(err)
		}
		var today int64
		for _, d := range days {
			if d.Day == s.Day() {
				today += d.Amount
			}
		}
		amount := func(n int64) string { return fmt.Sprintf("%.2f", float64(n)/1e6) }
		return say("phone.spent", map[string]any{"today": amount(today), "month": amount(month), "limit": fmt.Sprintf("%.2f", s.Limits.Month)})

	case "memory":
		list, err := e.Store.Memories(ctx, p.ID)
		if err != nil {
			return fail(err)
		}
		var b strings.Builder
		n, waiting := 0, 0
		for _, m := range list {
			if m.State != "accepted" {
				waiting++
			} else if n++; n <= 20 {
				b.WriteString("\n• " + m.Fact)
			}
		}
		if n == 0 {
			b.WriteString("\n" + get("command.memory_none", nil))
		}
		if waiting > 0 {
			b.WriteString("\n\n" + get("command.memory_waiting", map[string]any{"n": waiting}))
		}
		return Said{Text: get("command.memory_have", map[string]any{"n": n}) + b.String()}, true, nil

	case "remember":
		if rest == "" || len(rest) > 1000 {
			return say("command.remember_how", nil)
		}
		if p.Role == "viewer" {
			return say("error.not_allowed", nil)
		}
		m := store.Memory{Fact: rest, State: "accepted", Origin: "owner"}
		if err := e.Store.SaveMemory(ctx, p.ID, &m, 0, 0); err != nil {
			return fail(err)
		}
		e.Live.Publish(p.ID, "memory.changed", nil)
		return say("command.remembered", nil)

	case "jobs":
		list, err := e.Store.Jobs(ctx, p.ID)
		if err != nil {
			return fail(err)
		}
		if len(list) == 0 {
			return say("command.jobs_none", nil)
		}
		var b strings.Builder
		for _, j := range list {
			next := get("command.job_paused", nil)
			if !j.Paused && j.NextRun > 0 {
				next = get("command.job_next", map[string]any{"time": time.UnixMilli(j.NextRun).In(s.Zone()).Format("2 Jan 15:04")})
			}
			fmt.Fprintf(&b, "• %s: %s. %s\n", j.Name, jobs.Say(j.Rule, s.Helper.Language, s.Zone()), next)
		}
		return Said{Text: b.String()}, true, nil

	case "language":
		lang := map[string]string{"en": "en", "english": "en", "hi": "hi", "hindi": "hi", "हिन्दी": "hi", "हिंदी": "hi"}[strings.ToLower(rest)]
		if lang == "" {
			return Said{Text: get("command.language_choose", nil), Choices: []Choice{{"English", "/language en"}, {"हिन्दी", "/language hi"}}}, true, nil
		}
		p.Language = lang
		if err := e.Store.SavePerson(ctx, p.ID, &p); err != nil {
			return fail(err)
		}
		e.Live.Publish(p.ID, "settings.changed", nil)
		return Said{Text: text.Get(lang, "command.language_now", nil)}, true, nil

	case "me":
		a, err := e.Store.AnyAgent(ctx, agent)
		if err != nil {
			return fail(err)
		}
		return say("command.me_now", map[string]any{"name": p.Name, "role": get("role."+p.Role, nil), "agent": a.Name, "model": e.modelNow(ctx, p, agent, at.Chat)})
	}
	return Said{}, false, nil
}

func (e *Engine) modelNow(ctx context.Context, p store.Person, agent string, c store.Chat) string {
	r, name, err := e.imagine(ctx, p, agent, c)
	if err != nil {
		return "–"
	}
	return r.settings.Models[name].Model
}

// why puts a code from a failed call into words.
func (e *Engine) why(lang string, err error) string {
	code := err.Error()
	var b *brain.Error
	if errors.As(err, &b) {
		code = b.Code
	}
	if w, ok := text.All(lang)["reason."+code]; ok {
		return w
	}
	return text.Get(lang, "reason.internal", nil)
}

func abilityName(lang, name string) string {
	if w, ok := text.All(lang)["ability."+name]; ok {
		return w
	}
	return name
}
