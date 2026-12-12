package clusters

import "strings"

// partialResult is the result of a gesture that Kafka took in part, or of which it did not answer: neither done nor failed.
// The journal keeps the entry as action.partial.<kind> with the whole result and the state, the answer carries the
// warning so that no one reads a success, and a request for approval ends failed (it did not do what it was approved
// for) with the summary and the error.
type partialResult interface {
	// Partial says how the gesture ended, nil when it went through whole.
	Partial() *partialEnd
}

// partialEnd is what a partial result says of its end.
type partialEnd struct {
	// State is "partial" (some of it went through, some was refused) or "unknown" (an answer was lost: it may have been applied).
	State   string
	Warning *note
	// Error is the text of the failure that cut the gesture short, empty when none did.
	Error string
}

// partialOf is the end of a result that is a gesture taken in part, nil for any other.
func partialOf(result any) *partialEnd {
	if r, ok := result.(partialResult); ok {
		return r.Partial()
	}
	return nil
}

// partialWarning is the warning that the answer to an execution carries for such a result, nil for any other.
func partialWarning(result any) *note {
	if e := partialOf(result); e != nil {
		return e.Warning
	}
	return nil
}

// kept is what a request for approval keeps of it: the summary, then the error when there is one.
func (e *partialEnd) kept() string {
	var parts []string
	if e.Warning != nil {
		parts = append(parts, e.Warning.Detail)
	}
	if e.Error != "" {
		parts = append(parts, e.Error)
	}
	return strings.Join(parts, " | ")
}
