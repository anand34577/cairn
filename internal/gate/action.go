package gate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path"
	"strings"
	"time"

	"cairn/internal/config"
	"cairn/internal/store"
)

// Kinds of action.
const (
	Look     = "look"
	Undoable = "undoable"
	Careful  = "careful"
	Never    = "never"
)

// More refusal codes.
const (
	SwitchedOff  = "ability_off"
	Changed      = "ability_changed"
	Blocked      = "blocked"
	PlaceBlocked = "place"
	MessageLimit = "message_limit"
	NotYourRole  = "role"
	LocalOnly    = "local_only"
)

// Action describes one exact action that wants to happen.
type Action struct {
	Person      store.Person
	Task        store.Task
	Name        string
	Input       json.RawMessage
	Kind        string
	Enabled     bool
	Changed     bool
	Place       string // refusal code when the place is not allowed, empty when it is
	Destination string
	Leaves      bool // sends something out of this computer
	ModelWords  bool // the address or search words were written by the model
	Final       bool // money or permanent deletion: never a standing permission
	Message     bool // counts as an outgoing message
	Messages    int  // messages this task already sent
	Job         string
	// Doubt is set when the same action may already have happened.
	Doubt bool
	// Yes is set when the owner approved this exact fingerprint.
	Yes bool
	// YesTask is set when the owner allowed this ability for the whole task.
	YesTask bool
}

// Fingerprint identifies an action's name and exact inputs.
func Fingerprint(name string, input json.RawMessage) string {
	h := sha256.New()
	h.Write([]byte(name + "\n"))
	h.Write(input)
	return hex.EncodeToString(h.Sum(nil))
}

// Decision is the Gate's answer.
type Decision struct {
	Pass    Pass
	Allowed bool
	Ask     bool
	Code    string // why it was refused
	Rule    string // the rule that decided, kept with the step
}

// Matches reports whether a name is on a list. An entry may end in *.
func Matches(list []string, name string) bool {
	for _, p := range list {
		if ok, _ := path.Match(strings.ToLower(p), strings.ToLower(name)); ok || p == "*" {
			return true
		}
	}
	return false
}

// Decide answers: may this exact action happen now? The first refusal ends it.
func (g *Gate) Decide(ctx context.Context, a Action) (Decision, error) {
	s := g.Settings()
	refuse := func(code string) (Decision, error) { return Decision{Code: code, Rule: "refused:" + code}, nil }
	fingerprint := Fingerprint(a.Name, a.Input)
	allow := func(rule string) (Decision, error) {
		return Decision{Allowed: true, Rule: rule, Pass: Pass{&ticket{fingerprint: fingerprint}}}, nil
	}
	ask := func(rule string) (Decision, error) {
		if a.Yes {
			return allow("yes:" + rule)
		}
		return Decision{Ask: true, Rule: rule}, nil
	}

	// 1. Switched on, and unchanged since it was reviewed.
	if a.Changed {
		return refuse(Changed)
	}
	if !a.Enabled {
		return refuse(SwitchedOff)
	}
	// 2. Never, blocked by the owner, or not for this person.
	if a.Kind == Never || Matches(s.Block.Abilities, a.Name) {
		return refuse(Blocked)
	}
	if a.Kind != Look && a.Kind != Undoable && a.Kind != Careful {
		return refuse(Blocked) // an unknown kind is never harmless
	}
	if a.Person.Role == "viewer" && a.Kind != Look {
		return refuse(NotYourRole)
	}
	// 3. The place.
	if a.Place != "" {
		return refuse(a.Place)
	}
	if a.Leaves && s.Safety.LocalOnly {
		return refuse(LocalOnly)
	}
	// 4. Limits. Cost, steps and time are checked before each model call.
	if a.Message && a.Messages >= s.Limits.Messages {
		return refuse(MessageLimit)
	}
	// 5. A marked task has fewer powers.
	if a.Task.Marked && a.Task.ReadPrivate && a.Leaves && a.ModelWords && a.Kind != Careful {
		if a.YesTask {
			return allow("yes_task")
		}
		return ask("marked_private")
	}
	// 6. Careful actions need a yes, given now or standing.
	if a.Kind == Careful {
		if !a.Final && !a.Yes && !a.Doubt {
			p, err := g.standing(ctx, a, s)
			if err != nil {
				return Decision{}, err
			}
			if p != "" {
				return allow("standing:" + p)
			}
		}
		if a.Task.Marked {
			return ask("careful_marked")
		}
		return ask("careful")
	}
	if a.Doubt && a.Kind != Look {
		return ask("doubt")
	}
	return allow(a.Kind)
}

// standing finds a standing permission for this action that is not used up.
func (g *Gate) standing(ctx context.Context, a Action, s *config.Settings) (string, error) {
	list, err := g.Store.Permissions(ctx, a.Person.ID)
	if err != nil {
		return "", err
	}
	n := time.Now().In(s.Zone())
	day := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, n.Location()).UnixMilli()
	for _, p := range list {
		if p.Ability != a.Name || p.Destination != a.Destination || (p.JobID != "" && p.JobID != a.Job) {
			continue
		}
		if a.Task.Marked && (p.JobID == "" || p.JobID != a.Job) {
			continue // outside text must not use up a general permission
		}
		used, err := g.Store.UsedToday(ctx, p.ID, day)
		if err != nil {
			return "", err
		}
		if used < p.PerDay {
			return p.ID, nil
		}
	}
	return "", nil
}
