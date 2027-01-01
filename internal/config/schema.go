// Package config loads, checks, saves and explains settings.
package config

import (
	"fmt"
	"strings"

	"cairn/internal/text"
)

// Field is the one definition of a setting. The form, the help, the checks and
// the file schema are all made from this list.
type Field struct {
	Path    string   `json:"path"` // a * stands for a name the owner chose
	Kind    string   `json:"kind"` // text, whole, money, choice, switch, list, clock, zone, address, url, key, model, file
	Default any      `json:"default,omitempty"`
	Choices []string `json:"choices,omitempty"`
	Min     float64  `json:"min,omitempty"`
	Max     float64  `json:"max,omitempty"`
	Group   string   `json:"group"`
	Empty   bool     `json:"empty,omitempty"` // may be left empty
}

// Fields lists every setting. Things that belong to one person, such as
// folders, agents, jobs and connections, are kept with that person instead.
var Fields = []Field{
	{Path: "version", Kind: "whole", Default: 1, Min: 1, Max: 1, Group: "file"},

	{Path: "helper.name", Kind: "text", Default: "Cairn", Max: 40, Group: "general"},
	{Path: "helper.language", Kind: "choice", Default: "en", Choices: []string{"en", "hi"}, Group: "general"},
	{Path: "helper.time_zone", Kind: "zone", Default: "", Empty: true, Group: "general"},
	{Path: "helper.currency", Kind: "choice", Default: "USD", Choices: []string{"USD"}, Group: "file"},
	{Path: "helper.instructions", Kind: "file", Default: "./helper.md", Group: "file"},

	{Path: "limits.month", Kind: "money", Default: 10.0, Min: 0, Max: 100000, Group: "limits"},
	{Path: "limits.day", Kind: "money", Default: 0.0, Min: 0, Max: 100000, Group: "limits"},
	{Path: "limits.task", Kind: "money", Default: 0.5, Min: 0, Max: 10000, Group: "limits"},
	{Path: "limits.steps", Kind: "whole", Default: 40, Min: 1, Max: 500, Group: "limits"},
	{Path: "limits.minutes", Kind: "whole", Default: 30, Min: 1, Max: 1440, Group: "limits"},
	{Path: "limits.messages", Kind: "whole", Default: 5, Min: 0, Max: 100, Group: "limits"},
	{Path: "limits.approval_minutes", Kind: "whole", Default: 60, Min: 1, Max: 10080, Group: "limits"},

	{Path: "use.tasks", Kind: "model", Default: "", Empty: true, Group: "models"},
	{Path: "use.jobs", Kind: "model", Default: "", Empty: true, Group: "models"},
	{Path: "use.short", Kind: "model", Default: "", Empty: true, Group: "models"},
	{Path: "use.fallback", Kind: "model", Default: "", Empty: true, Group: "models"},
	{Path: "use.companies", Kind: "list", Default: []string{}, Empty: true, Group: "models"},

	{Path: "chat.tidy", Kind: "switch", Default: true, Group: "chats"},
	{Path: "chat.tidy_at", Kind: "whole", Default: 70, Min: 20, Max: 95, Group: "chats"},

	{Path: "quiet.from", Kind: "clock", Default: "22:00", Empty: true, Group: "quiet"},
	{Path: "quiet.to", Kind: "clock", Default: "07:00", Empty: true, Group: "quiet"},
	{Path: "quiet.messages_per_day", Kind: "whole", Default: 10, Min: 0, Max: 1000, Group: "quiet"},

	{Path: "block.sites", Kind: "list", Default: []string{}, Empty: true, Group: "safety"},
	{Path: "block.abilities", Kind: "list", Default: []string{}, Empty: true, Group: "safety"},
	{Path: "safety.local_only", Kind: "switch", Default: false, Group: "safety"},
	{Path: "safety.careful_reader", Kind: "switch", Default: false, Group: "safety"},
	{Path: "safety.shell", Kind: "choice", Default: "off", Choices: []string{"off", "container", "computer"}, Group: "safety"},
	{Path: "safety.shell_image", Kind: "text", Default: "alpine:3", Max: 200, Group: "safety"},

	{Path: "search.source", Kind: "choice", Default: "auto", Choices: []string{"auto", "claude", "brave", "searxng", "off"}, Group: "search"},
	{Path: "search.url", Kind: "url", Default: "", Empty: true, Group: "search"},
	{Path: "search.key", Kind: "key", Default: "", Empty: true, Group: "search"},

	{Path: "telegram.key", Kind: "key", Default: "", Empty: true, Group: "telegram"},

	{Path: "email.address", Kind: "text", Default: "", Max: 200, Empty: true, Group: "email"},
	{Path: "email.read_server", Kind: "text", Default: "", Max: 200, Empty: true, Group: "email"},
	{Path: "email.send_server", Kind: "text", Default: "", Max: 200, Empty: true, Group: "email"},
	{Path: "email.key", Kind: "key", Default: "", Empty: true, Group: "email"},

	{Path: "voice.url", Kind: "url", Default: "", Empty: true, Group: "voice"},
	{Path: "voice.key", Kind: "key", Default: "", Empty: true, Group: "voice"},
	{Path: "voice.listen_model", Kind: "text", Default: "whisper-1", Max: 100, Group: "voice"},
	{Path: "voice.speak_model", Kind: "text", Default: "", Max: 100, Empty: true, Group: "voice"},
	{Path: "voice.voice", Kind: "text", Default: "alloy", Max: 100, Group: "voice"},

	{Path: "keep.text_days", Kind: "whole", Default: 30, Min: 1, Max: 3650, Group: "privacy"},
	{Path: "keep.backups", Kind: "whole", Default: 7, Min: 1, Max: 365, Group: "privacy"},
	{Path: "keep.disk_gb", Kind: "whole", Default: 5, Min: 1, Max: 10000, Group: "privacy"},

	{Path: "traces.url", Kind: "url", Default: "", Empty: true, Group: "traces"},
	{Path: "traces.content", Kind: "switch", Default: false, Group: "traces"},

	{Path: "updates.url", Kind: "url", Default: "", Empty: true, Group: "file"},
	{Path: "updates.public_key", Kind: "text", Default: "", Max: 100, Empty: true, Group: "file"},
	{Path: "database.key", Kind: "key", Default: "", Empty: true, Group: "file"},
	{Path: "channels.web.listen", Kind: "address", Default: "127.0.0.1:8787", Group: "file"},

	{Path: "models.*.type", Kind: "choice", Choices: []string{"claude", "openai-style", "practice"}, Group: "model"},
	{Path: "models.*.model", Kind: "text", Max: 200, Group: "model"},
	{Path: "models.*.url", Kind: "url", Empty: true, Group: "model"},
	{Path: "models.*.key", Kind: "text", Max: 64, Empty: true, Group: "model"},
	{Path: "models.*.month", Kind: "money", Max: 100000, Group: "model"},
	{Path: "models.*.thinking", Kind: "choice", Choices: []string{"usual", "off", "low", "medium", "high", "max"}, Group: "model"},
	{Path: "models.*.price.input", Kind: "money", Max: 10000, Group: "model"},
	{Path: "models.*.price.reused", Kind: "money", Max: 10000, Group: "model"},
	{Path: "models.*.price.output", Kind: "money", Max: 10000, Group: "model"},
}

func textKey(path string) string { return "setting." + strings.ReplaceAll(path, "*.", "") }

// Title and Help return the words shown for a setting.
func (f Field) Title(lang string) string { return text.Get(lang, textKey(f.Path), nil) }
func (f Field) Help(lang string) string  { return text.Get(lang, textKey(f.Path)+".help", nil) }

// Find returns the definition of a path such as models.main.url.
func Find(path string) (Field, bool) {
	parts := strings.Split(path, ".")
next:
	for _, f := range Fields {
		want := strings.Split(f.Path, ".")
		if len(want) != len(parts) {
			continue
		}
		for i := range want {
			if want[i] != "*" && want[i] != parts[i] {
				continue next
			}
		}
		return f, true
	}
	return Field{}, false
}

// JSONSchema describes the settings file, so editors can check and complete it.
func JSONSchema(lang string) map[string]any {
	object := func() map[string]any {
		return map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{}}
	}
	root := object()
	root["$schema"] = "https://json-schema.org/draft/2020-12/schema"
	root["title"] = "Cairn settings"
	for _, f := range Fields {
		node := root
		parts := strings.Split(f.Path, ".")
		for _, p := range parts[:len(parts)-1] {
			if p == "*" {
				next, ok := node["additionalProperties"].(map[string]any)
				if !ok {
					next = object()
					node["additionalProperties"] = next
					node["propertyNames"] = map[string]any{"pattern": namePattern}
				}
				node = next
				continue
			}
			props := node["properties"].(map[string]any)
			next, ok := props[p].(map[string]any)
			if !ok {
				next = object()
				props[p] = next
			}
			node = next
		}
		leaf := map[string]any{"title": f.Title(lang), "description": f.Help(lang)}
		switch f.Kind {
		case "whole":
			leaf["type"], leaf["minimum"], leaf["maximum"] = "integer", f.Min, f.Max
		case "money":
			leaf["type"], leaf["minimum"], leaf["maximum"] = "number", f.Min, f.Max
		case "choice":
			leaf["type"], leaf["enum"] = "string", f.Choices
		case "switch":
			leaf["type"] = "boolean"
		case "list":
			leaf["type"], leaf["items"] = []string{"array", "null"}, map[string]any{"type": "string"}
		default:
			leaf["type"] = "string"
			if f.Max > 0 {
				leaf["maxLength"] = f.Max
			}
			if f.Empty {
				leaf["type"] = []string{"string", "null"}
			} else {
				leaf["minLength"] = 1
			}
		}
		if f.Default != nil {
			leaf["default"] = f.Default
		}
		node["properties"].(map[string]any)[parts[len(parts)-1]] = leaf
	}
	one := root["properties"].(map[string]any)["models"].(map[string]any)["additionalProperties"].(map[string]any)
	one["required"] = []string{"type", "model"}
	one["allOf"] = []any{
		map[string]any{"if": hasType("openai-style"), "then": map[string]any{"required": []string{"url"}, "properties": map[string]any{"url": map[string]any{"type": "string", "minLength": 1}}}},
		map[string]any{"if": hasType("claude"), "then": map[string]any{"required": []string{"key"}, "properties": map[string]any{"key": map[string]any{"type": "string", "minLength": 1}}}},
	}
	price := one["properties"].(map[string]any)["price"].(map[string]any)
	price["required"] = []string{"input", "output"}
	return root
}

func hasType(t string) map[string]any {
	return map[string]any{"properties": map[string]any{"type": map[string]any{"const": t}}, "required": []string{"type"}}
}

// Problem is a mistake in the settings, in words the owner can act on.
type Problem struct {
	Path string         `json:"path,omitempty"`
	Line int            `json:"line,omitempty"`
	Code string         `json:"code"`
	Args map[string]any `json:"-"`
}

// Say returns the problem as a sentence.
func (p Problem) Say(lang string) string {
	args := map[string]any{"name": p.Path}
	if f, ok := Find(p.Path); ok {
		args["name"] = f.Title(lang)
	}
	for k, v := range p.Args {
		args[k] = v
	}
	s := text.Get(lang, "config."+p.Code, args)
	if p.Line > 0 {
		s = fmt.Sprintf("%s (%s %d)", s, text.Get(lang, "config.line", nil), p.Line)
	}
	return s
}

// Problems is an error made of one or more mistakes.
type Problems []Problem

func (p Problems) Error() string {
	out := make([]string, len(p))
	for i, x := range p {
		out[i] = x.Say("en")
	}
	return strings.Join(out, "\n")
}
