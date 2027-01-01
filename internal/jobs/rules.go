// Package jobs starts work at set times and when something changes. It never
// calls a model itself.
package jobs

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/adhocore/gronx"

	"cairn/internal/hands"
	"cairn/internal/store"
	"cairn/internal/text"
)

// Next returns the next time a rule is due after a moment, in the person's time
// zone. A time that clocks skip runs at the next valid minute, and a time that
// comes twice runs once.
func Next(rule string, after time.Time, zone *time.Location) (time.Time, error) {
	if len(strings.Fields(rule)) != 5 || !gronx.IsValid(rule) {
		return time.Time{}, fmt.Errorf("not a time rule: %s", rule)
	}
	// The rule is worked out on a plain wall clock without changes, then placed
	// in the real zone.
	a := after.In(zone)
	wall := time.Date(a.Year(), a.Month(), a.Day(), a.Hour(), a.Minute(), a.Second(), 0, time.UTC)
	for range 10 {
		w, err := gronx.NextTickAfter(rule, wall, false)
		if err != nil {
			return time.Time{}, err
		}
		// Go moves a skipped time by the size of the jump, which is a valid time.
		// For a time that comes twice it uses the first.
		real := time.Date(w.Year(), w.Month(), w.Day(), w.Hour(), w.Minute(), 0, 0, zone)
		if got := real.In(zone); got.Hour() != w.Hour() || got.Minute() != w.Minute() {
			real = firstAfterJump(real, zone)
		}
		if real.After(after) {
			return real, nil
		}
		wall = w
	}
	return time.Time{}, fmt.Errorf("the rule %s has no next time", rule)
}

// firstAfterJump finds the first minute after clocks went forward near a time.
func firstAfterJump(near time.Time, zone *time.Location) time.Time {
	from := near.Add(-3 * time.Hour).Truncate(time.Minute)
	_, before := from.In(zone).Zone()
	for m := from; m.Before(near.Add(3 * time.Hour)); m = m.Add(time.Minute) {
		if _, now := m.In(zone).Zone(); now > before {
			return m
		} else {
			before = now
		}
	}
	return near
}

// Prepare checks a job and works out its next time. It returns a problem code.
func Prepare(j *store.Job, e *hands.Env, now time.Time) string {
	j.Name, j.Ask, j.Rule, j.Watch = strings.TrimSpace(j.Name), strings.TrimSpace(j.Ask), strings.TrimSpace(j.Rule), strings.TrimSpace(j.Watch)
	switch {
	case j.Name == "" || len([]rune(j.Name)) > 80:
		return "job_name"
	case j.Ask == "" || len(j.Ask) > 20_000:
		return "job_ask"
	case j.CostLimit < 0:
		return "bad_input"
	}
	if j.IfMissed != "skip" {
		j.IfMissed = "run_late"
	}
	next, err := Next(j.Rule, now, e.Settings.Zone())
	if err != nil {
		return "job_rule"
	}
	if j.Watch != "" {
		if IsAddress(j.Watch) {
			if code := e.Web.Check(e.Settings, j.Watch); code != "" {
				return "watch_place"
			}
		} else if _, _, bad := e.ReadFile(j.Watch); bad != nil {
			return "watch_place"
		}
	}
	j.NextRun = next.UnixMilli()
	return ""
}

// IsAddress tells a web address from a file.
func IsAddress(s string) bool {
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

// Say puts a time rule into words. Rare rules show their next times instead.
func Say(rule, lang string, zone *time.Location) string {
	f := strings.Fields(rule)
	if len(f) != 5 {
		return rule
	}
	get := func(key string, args map[string]any) string { return text.Get(lang, "when."+key, args) }
	m, errM := strconv.Atoi(f[0])
	h, errH := strconv.Atoi(f[1])
	at := fmt.Sprintf("%02d:%02d", h, m)
	switch {
	case f[2] == "*" && f[3] == "*" && f[4] == "*" && f[1] == "*" && strings.HasPrefix(f[0], "*/"):
		return get("minutes", map[string]any{"n": f[0][2:]})
	case f[2] == "*" && f[3] == "*" && f[4] == "*" && f[1] == "*" && errM == nil:
		return get("hourly", map[string]any{"m": fmt.Sprintf("%02d", m)})
	case errM == nil && errH == nil && f[2] == "*" && f[3] == "*":
		switch f[4] {
		case "*":
			return get("daily", map[string]any{"at": at})
		case "1-5":
			return get("weekdays", map[string]any{"at": at})
		case "0,6", "6,0", "6-7":
			return get("weekend", map[string]any{"at": at})
		}
		var days []string
		for _, d := range strings.Split(f[4], ",") {
			n, err := strconv.Atoi(d)
			if err != nil || n < 0 || n > 7 {
				days = nil
				break
			}
			days = append(days, get("day"+strconv.Itoa(n%7), nil))
		}
		if days != nil {
			return get("days", map[string]any{"days": strings.Join(days, ", "), "at": at})
		}
	case errM == nil && errH == nil && f[3] == "*" && f[4] == "*":
		if d, err := strconv.Atoi(f[2]); err == nil {
			return get("monthly", map[string]any{"d": d, "at": at})
		}
	}
	var times []string
	t := time.Now()
	for range 3 {
		n, err := Next(rule, t, zone)
		if err != nil {
			return rule
		}
		times = append(times, n.Format("2006-01-02 15:04"))
		t = n
	}
	return get("next", map[string]any{"times": strings.Join(times, ", ")})
}
