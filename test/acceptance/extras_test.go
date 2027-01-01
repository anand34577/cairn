package acceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"cairn/internal/app"
	"cairn/internal/brain"
	"cairn/internal/store"
)

// The phone can talk to any agent of its owner, and to no other.
func TestAT37_AgentsOnThePhone(t *testing.T) {
	t.Parallel()
	g := newTelegram(t)
	k := newKit(t, priced, func(o *app.Options) { o.Telegram = g.URL })
	gardener := k.agentNamed("Gardener", "You love soil.")
	other := store.Person{Name: "Ravi", Role: "member"}
	k.must(k.db.SavePerson(t.Context(), k.owner.ID, &other))
	hidden := store.Agent{Person: other.ID, Name: "Secretary", Soul: "Private to Ravi.", Abilities: []string{"*"}}
	k.must(k.db.SaveAgent(t.Context(), other.ID, &hidden))
	b := k.browser()
	k.script(func(_ context.Context, r brain.Request) (brain.Reply, error) {
		if strings.Contains(r.System, "You love soil.") {
			return says("soil answer"), nil
		}
		return says("plain answer"), nil
	})
	k.phone(g, b, 77)

	g.write(77, "hello")
	g.wait(t, "plain answer")
	g.write(77, "/agent")
	menu, _ := json.Marshal(g.wait(t, "Who do you want to talk to?"))
	if !strings.Contains(string(menu), "x:/agent "+gardener.ID) || strings.Contains(string(menu), "Secretary") {
		t.Errorf("the choice is %s", menu)
	}
	press := func(from int64, id string) {
		g.push(m{"callback_query": m{"id": "q", "from": m{"id": from}, "data": "x:/agent " + id}})
	}
	press(66, gardener.ID) // a stranger
	press(77, hidden.ID)   // somebody else's agent
	press(77, gardener.ID)
	g.wait(t, "You are now talking to Gardener")
	if g.count("You are now talking to") != 1 {
		t.Error("an agent was chosen that should not be")
	}
	g.write(77, "and now")
	g.wait(t, "soil answer")
	// A new chat keeps the agent.
	g.write(77, "/new")
	g.wait(t, "This is a new chat.")
	c, err := k.db.LatestChat(t.Context(), k.owner.ID, "telegram", "77")
	if err != nil || c.Agent != gardener.ID {
		t.Errorf("%+v %v", c, err)
	}
	g.write(77, "/agent secretary")
	g.wait(t, "There is no agent called secretary")
	// Once it is removed, the main one answers.
	k.must(k.db.RemoveAgent(t.Context(), gardener.ID, k.owner.ID))
	g.write(77, "/new")
	for range 200 {
		if c, _ = k.db.LatestChat(t.Context(), k.owner.ID, "telegram", "77"); c.Agent == k.agent() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("the removed agent is still used")
}

// An agent saved as a plugin arrives unchanged in another Cairn, without
// anything that is private.
func TestAT33_AgentAsAPlugin(t *testing.T) {
	t.Parallel()
	k := newKit(t, priced)
	for i, name := range []string{"Garden: Helper #1", "माली", "x", strings.Repeat("long name ", 6)} {
		soul := "Calm.\n\n  - keeps: \"odd\" # signs\n" + name
		a := k.agentNamed(strings.TrimSpace(name), soul, func(a *store.Agent) {
			a.Work, a.Model, a.Abilities = "Ask for the town.", "main", []string{"web.*", "memory.find"}
		})
		b := k.browser()
		code, body := b.call("GET", "/agents/"+a.ID+"/plugin", nil)
		if code != 200 || strings.Contains(string(body), k.owner.ID) || strings.Contains(string(body), "model") {
			t.Fatalf("%d %s", code, body)
		}
		far := newKit(t, priced)
		p, m, err := far.app.Plugins.Install(t.Context(), far.owner.ID, body)
		k.must(err)
		k.must(far.app.Plugins.Enable(t.Context(), far.owner.ID, p.ID, p.Hash, true))
		list, err := far.db.Agents(t.Context(), far.owner.ID)
		k.must(err)
		got := list[len(list)-1]
		if got.Name != a.Name || got.Soul != a.Soul || got.Work != a.Work || fmt.Sprint(got.Abilities) != fmt.Sprint(a.Abilities) {
			t.Errorf("%d: %s\n%+v\n%+v", i, m.Name, got, a)
		}
	}
}
