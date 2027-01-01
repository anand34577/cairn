// Package proof decides what may be said about an action, from evidence only.
package proof

// Results.
const (
	Checked    = "checked"      // Cairn looked at the real place and found the change
	Confirmed  = "confirmed"    // the service answered with success and a reference
	NotChecked = "not_checked"  // it ran, but there is no reliable evidence
	DidNotWork = "did_not_work" // the service refused, or the change is not there
	Unknown    = "unknown"      // it may or may not have happened
)

// Finding is what a look at the real place showed.
type Finding int

// Findings.
const (
	CannotTell Finding = iota
	Happened
	DidNotHappen
)

// Decide sets the result of an action that ran without an error.
func Decide(f Finding, looked bool, reference string) string {
	switch {
	case looked && f == Happened:
		return Checked
	case looked && f == DidNotHappen:
		return DidNotWork
	case reference != "":
		return Confirmed
	}
	return NotChecked
}

// ForModel is what the model is told about an action. Whatever a tool wrote
// about its own failure, the first line cannot be read as success.
func ForModel(result, reason, text string) string {
	switch result {
	case DidNotWork:
		return "RESULT: THIS DID NOT HAPPEN. " + reason + detail(text)
	case Unknown:
		return "RESULT: UNKNOWN. It may or may not have happened. Say so. " + reason + detail(text)
	case NotChecked:
		return "RESULT: it ran, but nothing proves that it worked. Say so." + detail(text)
	case Checked:
		return "RESULT: done and checked." + detail(text)
	case Confirmed:
		return "RESULT: the service confirmed it." + detail(text)
	}
	return text
}

func detail(s string) string {
	if s == "" {
		return ""
	}
	return "\n" + s
}

// Outcome of a whole task.
func Outcome(actions []Action) string {
	good, bad, unsure := 0, 0, false
	for i, a := range actions {
		if a.Result == Checked || a.Result == Confirmed {
			good++
			continue
		}
		later := false
		for _, b := range actions[i+1:] {
			later = later || (b.Name == a.Name && (b.Result == Checked || b.Result == Confirmed))
		}
		// A failure that a later try repaired does not count. Neither does an
		// action that ran without evidence: that is shown beside the outcome.
		switch {
		case later:
		case a.Result == Unknown:
			unsure = true
		case a.Result == DidNotWork || a.Result == "":
			bad++
		}
	}
	switch {
	case unsure:
		return "partly_done"
	case bad == 0:
		return "done"
	case good == 0 && len(actions) == bad:
		return "failed"
	}
	return "partly_done"
}

// Action is one effect a task tried to have.
type Action struct{ Name, Result string }
