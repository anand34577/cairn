package brain

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"cairn/internal/brain/prices"
	"cairn/internal/gate"
)

// Scripted answers from a script instead of a real model. Tests use it, and so
// does the practice model. It obeys passes like every other adapter.
type Scripted struct {
	Pause  time.Duration // between words
	Script func(ctx context.Context, req Request) (Reply, error)
}

// Reply runs the script.
func (s *Scripted) Reply(ctx context.Context, pass gate.Pass, req Request, hooks Hooks) (Reply, error) {
	most, err := pass.Use(req.Fingerprint())
	if err != nil {
		return Reply{}, err
	}
	type block struct {
		Type   string          `json:"type"`
		Text   string          `json:"text,omitempty"`
		ID     string          `json:"id,omitempty"`
		Name   string          `json:"name,omitempty"`
		Input  json.RawMessage `json:"input,omitempty"`
		For    string          `json:"tool_use_id,omitempty"`
		Result string          `json:"content,omitempty"`
	}
	type message struct {
		Role    string  `json:"role"`
		Content []block `json:"content"`
	}
	body := struct {
		Model    string    `json:"model"`
		Most     int64     `json:"max_tokens"`
		System   string    `json:"system"`
		Messages []message `json:"messages"`
		Tools    []Tool    `json:"tools,omitempty"`
	}{Model: req.Model, Most: most, System: req.System, Tools: req.Tools}
	for _, t := range req.Turns {
		m := message{Role: "user"}
		if t.Role == "helper" {
			m.Role = "assistant"
		}
		if t.Text != "" {
			m.Content = append(m.Content, block{Type: "text", Text: t.Text})
		}
		for _, c := range t.Calls {
			m.Content = append(m.Content, block{Type: "tool_use", ID: c.ID, Name: c.Name, Input: c.Input})
		}
		for _, r := range t.Results {
			m.Content = append(m.Content, block{Type: "tool_result", For: r.ID, Result: r.Text})
		}
		body.Messages = append(body.Messages, m)
	}
	b, _ := json.Marshal(body)
	if hooks.Sending != nil {
		if err := hooks.Sending(b); err != nil {
			return Reply{}, err
		}
	}
	out, err := s.Script(ctx, req)
	if err != nil {
		return out, err
	}
	out.Thought = out.Thought || out.Thinking != ""
	for _, word := range strings.SplitAfter(out.Thinking, " ") {
		if s.Pause > 0 {
			time.Sleep(s.Pause)
		}
		if hooks.Thinking != nil && word != "" {
			hooks.Thinking(word)
		}
	}
	for _, word := range strings.SplitAfter(out.Text, " ") {
		if s.Pause > 0 {
			select {
			case <-ctx.Done():
				return Reply{}, &Error{Code: Unavailable, Detail: "stopped", Billable: true}
			case <-time.After(s.Pause):
			}
		}
		if hooks.Text != nil {
			hooks.Text(word)
		}
	}
	if out.End == "" {
		if out.End = Ended; len(out.Calls) > 0 {
			out.End = UseTool
		}
	}
	for i := range out.Calls {
		if out.Calls[i].ID == "" {
			out.Calls[i].ID = fmt.Sprintf("call_%d_%d", len(req.Turns), i)
		}
	}
	if !out.UsageKnown {
		out.UsageKnown = true
		out.Usage = prices.Usage{Input: int64(req.Size() / 4), Output: int64(len(out.Text)/4 + 1)}
	}
	return out, nil
}

// Space returns 0: a script has no size.
func (s *Scripted) Space(context.Context) int64 { return 0 }
