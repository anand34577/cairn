package brain

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
)

// practice makes up replies. A few words make it use real abilities, so that
// approvals, proof and undo can be tried without an AI.
func practice(ctx context.Context, req Request) (Reply, error) {
	out, err := rehearse(ctx, req)
	if req.Think != "" && req.Think != "off" {
		out.Thinking = "These are practice thoughts. A real AI would weigh here what you asked and what to do first."
	}
	return out, err
}

func rehearse(_ context.Context, req Request) (Reply, error) {
	asked, results := "", []ToolResult(nil)
	if n := len(req.Turns); n > 0 {
		asked, results = strings.TrimSpace(req.Turns[n-1].Text), req.Turns[n-1].Results
	}
	can := func(name string) bool {
		return slices.ContainsFunc(req.Tools, func(t Tool) bool { return t.Name == name })
	}
	low := strings.ToLower(asked)
	call := func(name string, in map[string]any) (Reply, error) {
		b, _ := json.Marshal(in)
		return Reply{Text: "I will do this as practice.", Calls: []ToolCall{{Name: name, Input: b}}}, nil
	}
	switch {
	case len(results) > 0:
		return Reply{Text: "This is a **practice reply**. The step above really happened, and this is what came back:\n\n```\n" +
			strings.ReplaceAll(shorten(strings.TrimSpace(results[len(results)-1].Text), 600), "```", "") + "\n```"}, nil
	case strings.Contains(low, "list") && can("file__list"):
		return call("file__list", map[string]any{})
	case strings.Contains(low, "delete") && can("file__delete"):
		name := "practice note.txt"
		if _, rest, found := strings.Cut(asked, `"`); found {
			if quoted, _, found := strings.Cut(rest, `"`); found && quoted != "" {
				name = quoted
			}
		}
		return call("file__delete", map[string]any{"paths": []string{name}})
	case strings.Contains(low, "note") && can("file__write"):
		return call("file__write", map[string]any{"path": "practice note.txt", "text": asked + "\n"})
	case strings.HasPrefix(low, "remember") && can("memory__save"):
		return call("memory__save", map[string]any{"fact": strings.TrimSpace(asked[len("remember"):])})
	}
	return Reply{Text: "This is a **practice reply**. No AI read your message and nothing left this computer.\n\n" +
		"You wrote:\n\n> " + strings.ReplaceAll(shorten(asked, 200), "\n", "\n> ") +
		"\n\nEverything around this reply is real: the saved steps, the time, the cost and the exact request. Open **What happened** below to see it."}, nil
}

func shorten(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
