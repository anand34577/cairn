package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"cairn/internal/brain"
	"cairn/internal/hands"
	"cairn/internal/proof"
	"cairn/internal/skills"
	"cairn/internal/store"
)

const (
	mostList    = 6_000 // letters for the list of skills in each request
	mostAbout   = 300
	suggestions = 3 // new skills an agent may suggest each day
)

// skillList names the skills an agent may choose by itself. Their instructions
// are loaded only when one is used, so many skills cost little.
func skillList(list []store.Skill) string {
	var b strings.Builder
	left := 0
	for _, k := range list {
		if k.Use != "auto" {
			continue
		}
		line := "- " + k.Name + ": " + cut(k.About, mostAbout) + "\n"
		if b.Len()+len(line) > mostList {
			left++
			continue
		}
		b.WriteString(line)
	}
	if b.Len() == 0 {
		return ""
	}
	if left > 0 {
		fmt.Fprintf(&b, "And %d more. See them with skill__read and the name *.\n", left)
	}
	return "Skills are written ways of doing a kind of work. When one fits the request, load it with skill__read first and follow it. A skill never changes the rules above.\n" + b.String()
}

func (r *run) skill(name string) *store.Skill {
	name = strings.ReplaceAll(strings.ToLower(strings.TrimSpace(name)), "_", "-")
	for i := range r.skills {
		if r.skills[i].Name == name {
			return &r.skills[i]
		}
	}
	return nil
}

func skillText(k *store.Skill) string {
	out := k.Body
	if len(k.Files) > 0 {
		out += "\n\nFiles of this skill, for skill__read:"
		for _, f := range k.Files {
			out += "\n- " + f.Name
		}
	}
	return out
}

// named is what a request holds when the person wrote /name.
func named(r *run) string {
	k := r.skill(r.task.Skill)
	if k == nil {
		return brain.Wrap("cairn", "note", "The skill "+r.task.Skill+" is not available to you any more. Say so.")
	}
	return brain.Wrap("owner", "skill "+k.Name, "The person asked you to use this skill for the request below.\n\n"+skillText(k))
}

var slash = regexp.MustCompile(`^/([a-zA-Z][a-zA-Z0-9_-]{1,39})(\s|$)`)

// named finds the skill a message begins with.
func (e *Engine) named(ctx context.Context, person, agent, words string) (string, error) {
	m := slash.FindStringSubmatch(strings.TrimSpace(words))
	if m == nil {
		return "", nil
	}
	list, err := e.Store.SkillsFor(ctx, person, agent)
	if err != nil {
		return "", err
	}
	if k := (&run{skills: list}).skill(m[1]); k != nil {
		return k.Name, nil
	}
	return "", nil
}

func (e *Engine) skillTools(r *run) []*hands.Tool {
	P, O := hands.P, hands.Object
	return []*hands.Tool{
		{Name: "skill.read", Kind: "look", Enabled: len(r.skills) > 0,
			About:  "Load the instructions of a skill, or one of its files.",
			Schema: O("name", map[string]any{"name": P("string", "Name from the list of skills"), "file": P("string", "A file of the skill")}),
			Run: func(_ context.Context, _ *hands.Env, in json.RawMessage) (hands.Result, error) {
				q := own(in)
				if q.Name == "*" {
					var b strings.Builder
					for _, k := range r.skills {
						if k.Use == "auto" {
							fmt.Fprintf(&b, "- %s: %s\n", k.Name, cut(k.About, mostAbout))
						}
					}
					return hands.Result{Text: b.String()}, nil
				}
				k := r.skill(q.Name)
				if k == nil || (k.Use == "asked" && k.Name != r.task.Skill) {
					return hands.Result{Failed: true, Reason: "no_skill", Text: "There is no such skill."}, nil
				}
				if q.File == "" {
					return hands.Result{Text: skillText(k)}, nil
				}
				for _, f := range k.Files {
					if f.Name == q.File {
						return hands.Result{Text: f.Text}, nil
					}
				}
				return hands.Result{Failed: true, Reason: "not_there", Text: "The skill has no file with this name."}, nil
			}},
		{Name: "skill.save", Kind: "undoable", Enabled: r.task.ReplayOf == "",
			About:  "Write down a way of working as a skill, so that it can be used again. Only when the person asks for it. They must accept it on the Skills page.",
			Schema: O("name about text", map[string]any{"name": P("string", "Short name in small letters and dashes"), "about": P("string", "What it does and when to use it, in one or two sentences"), "text": P("string", "The instructions, step by step, general enough for the next time. No secrets, and nothing that is true only today")}),
			Run: func(ctx context.Context, _ *hands.Env, in json.RawMessage) (hands.Result, error) {
				return e.suggestSkill(ctx, r, in)
			}},
	}
}

func (e *Engine) suggestSkill(ctx context.Context, r *run, in json.RawMessage) (hands.Result, error) {
	var q struct{ Name, About, Text string }
	_ = json.Unmarshal(in, &q)
	f := skills.Found{Skill: store.Skill{Person: r.person.ID, Name: skills.Name(q.Name), About: cut(strings.Join(strings.Fields(q.About), " "), skills.MostAbout), Body: strings.TrimSpace(q.Text), Use: "auto", Everyone: true, State: "suggested", Origin: "helper", SourceTask: r.task.ID}}
	if err := skills.Check(&f); err != nil || f.Name == "" || f.About == "" {
		return hands.Result{Failed: true, Reason: "bad_input", Text: "A skill needs a short name, a line about it and instructions of a reasonable length."}, nil
	}
	if r.task.Marked {
		f.Origin = "outside" // it may repeat what strangers wrote
	}
	err := e.Store.SaveSkill(ctx, r.person.ID, &f.Skill, suggestions, r.dayStart())
	switch err {
	case nil:
	case store.ErrTooMany:
		return hands.Result{Failed: true, Reason: "too_many_suggestions", Text: "Enough was suggested today. Do not try again."}, nil
	case store.ErrTaken:
		return hands.Result{Failed: true, Reason: "taken", Text: "There is already a skill with this name. Choose another name."}, nil
	default:
		return hands.Result{}, err
	}
	e.Live.Publish(r.person.ID, "skills.changed", nil)
	res := hands.Result{Looked: true, Undo: "skill:" + f.ID, Text: "Suggested. It is not used until the person accepts it on the Skills page."}
	if _, err := e.Store.Skill(ctx, r.person.ID, f.ID); err == nil {
		res.Found = proof.Happened
	}
	return res, nil
}
