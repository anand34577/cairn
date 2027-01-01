// Package channels connects chat apps and email to the engine.
package channels

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"cairn/internal/config"
	"cairn/internal/engine"
	"cairn/internal/hands"
	"cairn/internal/store"
	"cairn/internal/text"
)

func money(micros int64) string { return fmt.Sprintf("%.2f", float64(micros)/1e6) }

// AbilityName says an ability in words.
func AbilityName(lang, name string) string {
	if _, ok := text.All(lang)["ability."+name]; ok {
		return text.Get(lang, "ability."+name, nil)
	}
	return name
}

// CardText writes an approval as plain text.
func CardText(lang string, raw []byte) (string, engine.Card, error) {
	var c engine.Card
	if err := json.Unmarshal(raw, &c); err != nil {
		return "", c, err
	}
	var b strings.Builder
	b.WriteString(text.Get(lang, "card.title", map[string]any{"ability": AbilityName(lang, c.Ability)}) + "\n")
	for _, f := range c.Fields {
		b.WriteString("\n" + FieldName(lang, f) + ": " + f.Value)
		if f.Origin != "" {
			b.WriteString("  (" + text.Get(lang, "origin."+f.Origin, nil) + ")")
		}
	}
	if c.Destination != "" {
		b.WriteString("\n" + text.Get(lang, "card.destination", nil) + ": " + c.Destination)
	}
	if c.Outside {
		b.WriteString("\n\n" + text.Get(lang, "card.outside", nil))
	}
	if c.Rule == "marked_private" || c.Rule == "doubt" {
		b.WriteString("\n" + text.Get(lang, "card."+c.Rule, nil))
	}
	b.WriteString("\n\n" + text.Get(lang, "card.why", nil) + ": " + c.Why)
	return b.String(), c, nil
}

// FieldName says what a line of a card is.
func FieldName(lang string, f hands.Field) string {
	if n, ok := strings.CutPrefix(f.Name, "="); ok {
		return n
	}
	return text.Get(lang, "field."+f.Name, nil)
}

// ResultLine is the line Cairn puts below an answer, from saved steps only.
func ResultLine(lang string, t store.Task) string {
	var parts []string
	switch {
	case t.Outcome != "done" && t.Outcome != "":
		parts = append(parts, text.Get(lang, "outcome."+t.Outcome, nil))
	case t.Proof != "":
		parts = append(parts, text.Get(lang, "proof."+t.Proof, nil))
	}
	if t.Proof != "" && t.Outcome != "done" && t.Outcome != "" {
		parts = append(parts, text.Get(lang, "proof."+t.Proof, nil))
	}
	switch {
	case !t.PriceKnown:
		parts = append(parts, text.Get(lang, "cost.unknown", nil))
	case t.Cost > 0:
		parts = append(parts, money(t.Cost))
	}
	if len(parts) == 0 {
		return ""
	}
	return "— " + strings.Join(parts, " · ")
}

// split cuts a long message at line ends. The limit counts UTF-16 units.
func split(s string, most int) []string {
	units := func(s string) int {
		n := 0
		for _, r := range s {
			if n++; r > 0xFFFF {
				n++
			}
		}
		return n
	}
	var out []string
	for units(s) > most {
		n, at, line := 0, 0, 0
		for i, r := range s {
			if n++; r > 0xFFFF {
				n++
			}
			if n > most {
				at = i
				break
			}
			if r == '\n' {
				line = i
			}
		}
		if line > at/2 {
			at = line
		}
		out = append(out, s[:at])
		s = strings.TrimLeft(s[at:], "\n")
	}
	return append(out, s)
}

// holds reports when a message that nobody waits for may be sent.
func holds(ctx context.Context, db *store.Store, s *config.Settings, person, channel string) (time.Time, bool) {
	now := time.Now()
	if quiet, end := s.InQuietHours(now); quiet {
		return end, true
	}
	n := now.In(s.Zone())
	day := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, n.Location())
	if sent, err := db.SentToday(ctx, person, channel, day.UnixMilli()); err == nil && sent >= s.Quiet.MessagesPerDay {
		return day.AddDate(0, 0, 1), true
	}
	return now, false
}
