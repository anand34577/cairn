package store

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"
)

func TestSkillsBelongToTheRightPeople(t *testing.T) {
	both(t, func(t *testing.T, s *Store) {
		ctx := context.Background()
		owner, err := s.Owner(ctx)
		must(t, err)
		main, err := s.Agent(ctx, owner.ID, "")
		must(t, err)
		ravi := Person{Name: "Ravi", Role: "member"}
		must(t, s.SavePerson(ctx, owner.ID, &ravi))
		add := func(p, name, state string, everyone, shared bool) Skill {
			k := Skill{Person: p, Name: name, About: "a", Body: "b", Use: "auto", State: state, Origin: "owner", Everyone: everyone, Shared: shared}
			must(t, s.SaveSkill(ctx, p, &k, 0, 0))
			return k
		}
		names := func(p, agent string) (out string) {
			list, err := s.SkillsFor(ctx, p, agent)
			must(t, err)
			for _, k := range list {
				out += k.Name + " "
			}
			return
		}
		yes, no := true, false
		all := add(owner.ID, "all", "on", true, false)
		one := add(owner.ID, "one", "on", false, false)
		add(owner.ID, "waits", "suggested", true, true)
		shared := add(owner.ID, "shared", "on", true, true)
		if got := names(owner.ID, main.ID); got != "all shared " {
			t.Errorf("the owner's agent has %q", got)
		}
		if got := names(ravi.ID, main.ID); got != "shared " {
			t.Errorf("Ravi's agent has %q", got)
		}
		must(t, s.ChooseSkill(ctx, owner.ID, one.ID, main.ID, &yes))
		must(t, s.ChooseSkill(ctx, owner.ID, all.ID, main.ID, &no))
		if got := names(owner.ID, main.ID); got != "one shared " {
			t.Errorf("after choosing: %q", got)
		}
		must(t, s.ChooseSkill(ctx, owner.ID, all.ID, main.ID, nil))
		must(t, s.ChooseSkill(ctx, ravi.ID, shared.ID, "", &no)) // only for Ravi
		if a, b := names(owner.ID, main.ID), names(ravi.ID, main.ID); a != "all one shared " || b != "" {
			t.Errorf("%q and %q", a, b)
		}
		if err := s.SaveSkill(ctx, owner.ID, &Skill{Person: owner.ID, Name: "all", About: "a", Use: "auto", State: "on", Origin: "owner"}, 0, 0); err != ErrTaken {
			t.Errorf("two skills have one name: %v", err)
		}
		if s.RemoveSkill(ctx, ravi.ID, shared.ID) != ErrNotFound {
			t.Error("somebody else removed a skill")
		}
		all.Body = "changed"
		must(t, s.SaveSkill(ctx, owner.ID, &all, 0, 0))
		must(t, s.UndoSkill(ctx, owner.ID, all))
		if k, err := s.Skill(ctx, owner.ID, all.ID); err != nil || k.Body != "b" {
			t.Errorf("%+v %v", k, err)
		}
		must(t, s.RemoveSkill(ctx, owner.ID, one.ID))

		// Everything arrives in another database.
		var b bytes.Buffer
		must(t, s.Dump(ctx, &b))
		far, err := Open(filepath.Join(t.TempDir(), "far.db"))
		must(t, err)
		defer far.Close()
		must(t, far.Load(ctx, &b))
		if list, err := far.Skills(ctx, ravi.ID); err != nil || len(list) != 1 || list[0].Choices[""] {
			t.Errorf("%+v %v", list, err)
		}
	})
}

func TestChatsCanBeChangedAndErased(t *testing.T) {
	both(t, func(t *testing.T, s *Store) {
		ctx := context.Background()
		p, c, x := sample(t, s)
		title, pinned := "My name", true
		must(t, s.ChangeChat(ctx, p.ID, c.ID, ChatChange{Title: &title, Pinned: &pinned, Options: &ChatOptions{Thinking: "high", Off: []string{"web.*"}, LookOnly: true}}))
		got, err := s.Chat(ctx, p.ID, c.ID)
		if err != nil || got.Title != title || !got.Pinned || got.Options.Thinking != "high" || !got.Options.LookOnly || len(got.Options.Off) != 1 {
			t.Fatalf("%+v %v", got, err)
		}
		if s.ChangeChat(ctx, "someone", c.ID, ChatChange{Title: &title}) != ErrNotFound {
			t.Error("a stranger changed a chat")
		}
		if why, err := s.RemoveChat(ctx, p.ID, c.ID); why != "busy" || err != nil {
			t.Errorf("an open chat: %q %v", why, err)
		}
		_, err = s.FinishTask(ctx, x.ID, "done", "")
		must(t, err)
		if why, err := s.RemoveChat(ctx, p.ID, c.ID); why != "" || err != nil {
			t.Errorf("%q %v", why, err)
		}
		if _, err := s.Chat(ctx, p.ID, c.ID); err != ErrNotFound {
			t.Error("the chat is still there")
		}
		if list, err := s.Messages(ctx, p.ID, c.ID, 10); err != nil || len(list) == 0 || list[0].Text != "" {
			t.Errorf("its words are still there: %+v %v", list, err)
		}
	})
}

// Data of the first format opens, and keeps what it holds.
func TestUpgradeFromTheFirstFormat(t *testing.T) {
	t.Parallel()
	all, err := scripts()
	must(t, err)
	path := filepath.Join(t.TempDir(), "cairn.db")
	must(t, upgradeWith(path, all[:1]))
	db, err := Open(path)
	must(t, err)
	defer db.Close()
	ctx := context.Background()
	owner, err := db.Owner(ctx)
	must(t, err)
	if a, err := db.Agent(ctx, owner.ID, ""); err != nil || a.Thinking != "" {
		t.Errorf("%+v %v", a, err)
	}
}
