package brain

import (
	"encoding/json"
	"regexp"
	"strings"

	"cairn/internal/config"
)

// Family names the models that can read each other's raw replies.
func Family(m config.Model) string { return m.Type + " " + Destination(m) + " " + m.Model }

// Part is one labelled piece of a request.
type Part struct {
	Source string `json:"source"` // cairn, owner, helper, memory, outside, tools
	Name   string `json:"name"`   // rules, soul, message, or the name of a tool
	Text   string `json:"text"`
}

var mark = regexp.MustCompile(`(?i)<\s*(/?)\s*from\b`)

// Wrap marks where a text came from. Nothing inside can end the mark early,
// or start one of its own.
func Wrap(source, name, text string) string {
	name = strings.NewReplacer(`"`, "'", "\n", " ", ">", " ", "<", " ").Replace(name)
	text = mark.ReplaceAllString(text, "< ${1}from")
	return `<from source="` + source + `" name="` + name + "\">\n" + text + "\n</from>"
}

// Unwrap splits text into its marked pieces. Text without a mark gets the source given.
func Unwrap(source, name, text string) []Part {
	var out []Part
	plain := func(s string) {
		if strings.TrimSpace(s) != "" {
			out = append(out, Part{source, name, strings.Trim(s, "\n")})
		}
	}
	for {
		start := strings.Index(text, `<from source="`)
		if start < 0 {
			break
		}
		head, rest, ok := strings.Cut(text[start:], "\">\n")
		body, after, closed := strings.Cut(rest, "\n</from>")
		if !ok || !closed {
			break
		}
		plain(text[:start])
		src, label, _ := strings.Cut(strings.TrimPrefix(head, `<from source="`), `" name="`)
		out = append(out, Part{src, label, body})
		text = after
	}
	plain(text)
	return out
}

// Parts labels the pieces of a sent request. It reads the exact saved bytes,
// so it can never show something different from what was sent.
func Parts(body []byte) []Part {
	type call struct {
		ID, Name string
		Function struct{ Name, Arguments string }
	}
	var b struct {
		System   json.RawMessage
		Messages []struct {
			Role       string
			Content    json.RawMessage
			ToolCalls  []call `json:"tool_calls"`
			ToolCallID string `json:"tool_call_id"`
		}
		Tools []json.RawMessage
	}
	if json.Unmarshal(body, &b) != nil {
		return nil
	}
	type block struct {
		Type, Text, ID, Name string
		Input                json.RawMessage
		For                  string `json:"tool_use_id"`
		Content              json.RawMessage
	}
	blocks := func(raw json.RawMessage) []block {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			return []block{{Type: "text", Text: s}}
		}
		var list []block
		_ = json.Unmarshal(raw, &list)
		return list
	}
	plain := func(raw json.RawMessage) string {
		var out []string
		for _, x := range blocks(raw) {
			out = append(out, x.Text)
		}
		return strings.Join(out, "\n")
	}
	var out []Part
	names := map[string]string{}
	if len(b.System) > 0 {
		out = append(out, Unwrap("cairn", "rules", plain(b.System))...)
	}
	for _, m := range b.Messages {
		switch m.Role {
		case "system":
			out = append(out, Unwrap("cairn", "rules", plain(m.Content))...)
		case "tool":
			out = append(out, Unwrap("tools", names[m.ToolCallID], plain(m.Content))...)
		case "assistant":
			for _, x := range blocks(m.Content) {
				switch x.Type {
				case "text":
					if x.Text != "" {
						out = append(out, Part{"helper", "message", x.Text})
					}
				case "tool_use":
					names[x.ID] = x.Name
					out = append(out, Part{"helper", x.Name, string(x.Input)})
				case "thinking", "redacted_thinking":
					out = append(out, Part{"helper", "thinking", "…"})
				}
			}
			for _, c := range m.ToolCalls {
				names[c.ID] = c.Function.Name
				out = append(out, Part{"helper", c.Function.Name, c.Function.Arguments})
			}
		default:
			for _, x := range blocks(m.Content) {
				switch x.Type {
				case "text":
					out = append(out, Unwrap("owner", "message", x.Text)...)
				case "tool_result":
					out = append(out, Unwrap("tools", names[x.For], plain(x.Content))...)
				default:
					out = append(out, Part{"owner", "picture", "…"})
				}
			}
		}
	}
	if len(b.Tools) > 0 {
		t, _ := json.Marshal(b.Tools)
		out = append(out, Part{"cairn", "abilities", string(t)})
	}
	return out
}
