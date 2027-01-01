// Package gate decides whether a model call or an action may happen, and keeps
// the budget. It is the only package that can create a Pass.
package gate

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"time"

	"cairn/internal/brain/prices"
	"cairn/internal/config"
	"cairn/internal/store"
)

// Refusal codes for model calls.
const (
	MonthLimit  = "month_limit"
	DayLimit    = "day_limit"
	PersonLimit = "person_limit"
	ModelLimit  = "model_limit"
	TaskLimit   = "task_limit"
	StepLimit   = "step_limit"
	TimeLimit   = "time_limit"
	Stopped     = "stopped"
	Company     = "company"
)

const (
	// MostOutput is the longest reply asked for in one call, thinking included.
	MostOutput = 16_000
	// LeastOutput is the shortest reply worth paying for.
	LeastOutput = 1_024
)

// ErrPass means a pass was missing, already used, or meant for something else.
var ErrPass = errors.New("this action has no valid pass")

type ticket struct {
	fingerprint string
	maxOutput   int64
	used        atomic.Bool
}

// Pass allows one exact action, once. Its zero value allows nothing.
type Pass struct{ t *ticket }

// Use spends the pass on the action with this fingerprint and returns the
// longest reply it allows.
func (p Pass) Use(fingerprint string) (maxOutput int64, err error) {
	if p.t == nil || p.t.fingerprint != fingerprint || !p.t.used.CompareAndSwap(false, true) {
		return 0, ErrPass
	}
	return p.t.maxOutput, nil
}

// Gate issues passes.
type Gate struct {
	Store    *store.Store
	Settings func() *config.Settings
}

// Call describes a model call that wants to start.
type Call struct {
	Person      store.Person
	Task        *store.Task // nil for a model test
	Limits      *config.Settings
	Name        string // the model's name in the settings
	Model       string // the model id, as shown to the owner
	Destination string
	Local       bool
	Price       prices.Price
	PriceKnown  bool
	Extra       int64 // fixed costs of the call, such as a web search
	Fingerprint string
	Purpose     string // empty for the task's own thinking
	MostInput   int64  // the most tokens the model could have to read
	MostOutput  int64  // 0 means the usual maximum
}

// Allowed is a call that may start.
type Allowed struct {
	Pass     Pass
	Reserved store.Reserved
	TimeLeft time.Duration
}

// wrapping is the most tokens a service adds around the text itself.
const wrapping = 1_500

// ModelCall reserves the most this call could cost, or refuses it.
func (g *Gate) ModelCall(ctx context.Context, c Call) (Allowed, string, error) {
	current := g.Settings()
	most := c.MostOutput
	if most <= 0 || most > MostOutput {
		most = MostOutput
	}
	input := c.MostInput + wrapping
	var out Allowed
	q := store.Reservation{Person: c.Person.ID, Month: current.Month(), Day: current.Day(), Model: c.Model, Destination: c.Destination, PriceKnown: c.PriceKnown, Purpose: c.Purpose}
	if c.Task != nil {
		q.Task = c.Task.ID
	}
	q.Decide = func(t store.Totals) (int64, string) {
		if t.TaskStopped {
			return 0, Stopped
		}
		if !c.Local {
			if current.Safety.LocalOnly {
				return 0, LocalOnly
			}
			if len(current.Use.Companies) > 0 && !slices.Contains(current.Use.Companies, c.Destination) {
				return 0, Company
			}
		}
		if c.Task != nil {
			// A running task keeps its settings, but a lower limit counts at once.
			if t.TaskSteps >= min(c.Limits.Limits.Steps, current.Limits.Steps) {
				return 0, StepLimit
			}
			out.TimeLeft = time.Duration(min(c.Limits.Limits.Minutes, current.Limits.Minutes))*time.Minute - time.Duration(t.TaskWorked)*time.Millisecond
			if out.TimeLeft <= 0 {
				return 0, TimeLimit
			}
		}
		if c.PriceKnown && c.Price.IsFree() && c.Extra == 0 {
			return 0, ""
		}
		left, code := config.Micros(current.Limits.Month)-t.Month, MonthLimit
		limit := func(most, used int64, name string) {
			if most-used < left {
				left, code = most-used, name
			}
		}
		if current.Limits.Day > 0 {
			limit(config.Micros(current.Limits.Day), t.Day, DayLimit)
		}
		if c.Person.MonthLimit != nil {
			limit(*c.Person.MonthLimit, t.Person, PersonLimit)
		}
		if own := current.Models[c.Name].Month; own > 0 {
			limit(config.Micros(own), t.Model, ModelLimit)
		}
		if c.Task != nil {
			limit(t.TaskLimit, t.Task, TaskLimit)
			if current.Limits.Task < c.Limits.Limits.Task { // lowered while it runs
				limit(config.Micros(current.Limits.Task), t.Task, TaskLimit)
			}
		}
		if !c.PriceKnown {
			// The step limit is the only brake when nobody knows the price.
			if left <= 0 {
				return 0, code
			}
			return 0, ""
		}
		// Ask for a shorter reply rather than cross a limit.
		for c.Price.Most(input, most)+c.Extra > left {
			if most <= LeastOutput {
				return 0, code
			}
			most = max(most*3/4, LeastOutput)
		}
		return c.Price.Most(input, most) + c.Extra, ""
	}
	reserved, refusal, err := g.Store.Reserve(ctx, q)
	if err != nil || refusal != "" {
		return Allowed{}, refusal, err
	}
	out.Reserved = reserved
	out.Pass = Pass{&ticket{fingerprint: c.Fingerprint, maxOutput: most}}
	return out, "", nil
}
