// Package hands runs built-in tools and the abilities of connected services.
// Nothing here runs without a pass from the Gate.
package hands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"

	"cairn/internal/brain"
	"cairn/internal/config"
	"cairn/internal/gate"
	"cairn/internal/proof"
	"cairn/internal/secrets"
	"cairn/internal/store"
)

// Env is what a tool may use while it runs for one person.
type Env struct {
	Store     *store.Store
	Settings  *config.Settings
	Keys      secrets.Store
	Person    store.Person
	Task      store.Task
	RepeatKey string // the same for every try of one step
	Folders   []store.Folder
	Undo      Undo
	Web       *Web
	Known     func(address string) bool // copied exactly from the owner, a search or a page
	Search    func(ctx context.Context, words string) ([]brain.Source, error)
}

// Field is one line of an approval card. Name is a code the page translates.
type Field struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Origin string `json:"origin,omitempty"` // owner, memory, outside or helper
}

// Result is what an action brought back.
type Result struct {
	Text      string
	Failed    bool
	Reason    string // error code when it failed
	Reference string // the service's own name for what it made
	Looked    bool   // the real place was looked at afterwards
	Found     proof.Finding
	Undo      string
	Picture   *brain.Picture
	Files     []store.File // files for the owner, sent with the answer
}

func failed(reason, format string, args ...any) (Result, error) {
	return Result{Failed: true, Reason: reason, Text: fmt.Sprintf(format, args...)}, nil
}

// ErrUnsure means nobody can tell whether the action happened.
var ErrUnsure = errors.New("it may or may not have happened")

// Tool is one ability.
type Tool struct {
	Name, About string
	Schema      map[string]any
	Kind        string
	Enabled     bool
	// Now asks again whether it is switched on and unchanged. A service can
	// change in the middle of a task.
	Now        func(ctx context.Context) (enabled, changed bool)
	Changed    bool
	Private    bool // its result is private to the person
	Outside    bool // its result was written by strangers
	Final      bool // money or permanent deletion
	Message    bool // counts as an outgoing message
	Repeatable bool // running it again with the same repeat key acts only once
	// Phrase must be typed by the owner to say yes.
	Phrase string

	Place       func(e *Env, in json.RawMessage) string // a refusal code, or empty
	Destination func(e *Env, in json.RawMessage) string // who receives something, or empty
	ModelWords  func(e *Env, in json.RawMessage) bool
	Card        func(e *Env, in json.RawMessage) []Field
	Run         func(ctx context.Context, e *Env, in json.RawMessage) (Result, error)
	// Check looks at the real place without the first result, after a crash.
	Check func(ctx context.Context, e *Env, in json.RawMessage) proof.Finding
}

// Wire is the name the model uses. Services accept only letters, digits, _ and -.
func (t *Tool) Wire() string { return WireName(t.Name) }

// WireName converts a name for the model.
func WireName(name string) string {
	var b strings.Builder
	for _, r := range strings.ReplaceAll(name, ".", "__") {
		if r == '_' || r == '-' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := b.String()
	if len(out) > 64 {
		out = out[:55] + "_" + gate.Fingerprint(name, nil)[:8]
	}
	return out
}

// Valid checks inputs against the ability's own format.
func (t *Tool) Valid(in json.RawMessage) error {
	var v any
	if err := json.Unmarshal(in, &v); err != nil {
		return errors.New("the input is not complete JSON")
	}
	b, err := json.Marshal(t.Schema)
	if err != nil {
		return err
	}
	var s jsonschema.Schema
	if err := json.Unmarshal(b, &s); err != nil {
		return nil // a service with a format we cannot read checks for itself
	}
	r, err := s.Resolve(nil)
	if err != nil {
		return nil
	}
	return r.Validate(v)
}

// Do runs one exact action. The pass must have been issued for it.
func (t *Tool) Do(ctx context.Context, pass gate.Pass, e *Env, in json.RawMessage) (Result, error) {
	if _, err := pass.Use(gate.Fingerprint(t.Name, in)); err != nil {
		return Result{}, err
	}
	return t.Run(ctx, e, in)
}

// object builds the input format of a built-in tool.
func object(required string, props map[string]any) map[string]any {
	s := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if required != "" {
		s["required"] = strings.Fields(required)
	}
	return s
}

// Object is the same for tools of other packages.
func Object(required string, props map[string]any) map[string]any { return object(required, props) }

// P describes one input.
func P(kind, about string) map[string]any { return map[string]any{"type": kind, "description": about} }

func parse[T any](in json.RawMessage) T {
	var v T
	_ = json.Unmarshal(in, &v)
	return v
}

func short(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
