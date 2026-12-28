package clusters

import (
	"math"
	"strconv"

	"koncierge/internal/diag"
	"koncierge/internal/remedy"
)

// What a reader does about a problem (internal/remedy is the catalog; the sentences are the interface's). This file builds, on
// the input of a pass of the diagnosis, the entries of each problem with the gestures that Koncierge prepares: the body of an
// action that the pages already open in their preview (the plans of the assistant take the same path). Nothing here writes.

// maxGestures is how many objects of a problem get their own gesture; the others are counted in More.
const maxGestures = 5

// Why a gesture cannot be prepared (yet).
const (
	reasonNotSeen = "not_seen_yet" // the pass has not seen the problem or the object yet
	reasonSizes   = "sizes_unknown"
	reasonNoRoom  = "no_room"
)

// Prepared is the gesture of one object of a problem: the body of the action, the page that opens it, and the figures its
// text says; or, with Reason, why it cannot be prepared now.
type Prepared struct {
	Item   string         `json:"item,omitempty"`
	Kind   string         `json:"kind,omitempty"`
	Body   *actionBody    `json:"body,omitempty"`
	Page   string         `json:"page,omitempty"` // under the cluster: t/<topic>, g/<group>/t/<topic>, b/<id>, org
	Params map[string]any `json:"params,omitempty"`
	Reason string         `json:"reason,omitempty"`
}

// RemedyEntry is an entry of the catalog built for one problem.
type RemedyEntry struct {
	remedy.Entry
	Params   map[string]any `json:"params,omitempty"`
	Gestures []Prepared     `json:"gestures,omitempty"`
	// More counts the objects past the fifth, which get no gesture.
	More int `json:"more,omitempty"`
}

// Remedy is what the pass says to do about one problem.
type Remedy struct {
	Issue   string        `json:"issue"`
	Kind    string        `json:"kind"`
	Class   string        `json:"class"`
	Total   int           `json:"total"` // the objects of the problem, those past the fifth have no gesture
	Entries []RemedyEntry `json:"entries"`
}

// remedyCtx is what a builder reads: the input of the pass, nothing else.
type remedyCtx struct {
	in  diag.Input
	now int64
	// rates24 is what a topic produced over the last 24 hours, in msg/s, where the series of the ends of its partitions says it.
	rates24 map[string]float64
	// principal is the account Koncierge signs in as ("" when it cannot be told).
	principal string
	// declared are the topics declared internal to a Connect cluster, which no gesture takes for those of a user.
	declared declaredTopics
}

// builder prepares the gestures of an entry for a problem: one per object, or one for all of it.
type builder func(rc *remedyCtx, is FleetIssue) (gestures []Prepared, more int)

// builders is by the code of the entry. An entry with a gesture and no builder is told without a button.
var builders = map[string]builder{}

// perItem builds a gesture for each of the first five objects of a problem; fn says false when the object has none (the
// condition of the gesture does not hold), a Prepared with a Reason when it has none yet.
func perItem(fn func(rc *remedyCtx, is FleetIssue, it diag.Item) (Prepared, bool)) builder {
	return func(rc *remedyCtx, is FleetIssue) ([]Prepared, int) {
		var out []Prepared
		for _, it := range is.Items[:min(len(is.Items), maxGestures)] {
			if p, ok := fn(rc, is, it); ok {
				p.Item = it.Name
				out = append(out, p)
			}
		}
		return out, max(is.Total, len(is.Items)) - maxGestures
	}
}

// buildRemedies gives the remedies of the problems of a pass, in the order of the problems.
func buildRemedies(items []FleetIssue, in diag.Input, now int64, principal string) []Remedy {
	return buildRemediesWith(items, in, now, principal, nil, nil)
}

// buildRemediesWith is buildRemedies with what each topic produced over the last 24 hours (msg/s), for the room that a longer
// retention takes; a topic without it is estimated from the speed of the last readings.
func buildRemediesWith(items []FleetIssue, in diag.Input, now int64, principal string, rates24 map[string]float64, declared declaredTopics) []Remedy {
	rc := &remedyCtx{in: in, now: now, principal: principal, rates24: rates24, declared: declared}
	out := make([]Remedy, 0, len(items))
	for _, is := range items {
		r := Remedy{Issue: is.ID, Kind: is.Kind, Class: is.Class, Total: max(is.Total, len(is.Items))}
		for _, e := range remedy.Order(is.Class, remedy.For(is.Kind)) {
			re := RemedyEntry{Entry: e}
			if b := builders[e.Code]; b != nil && e.Gesture != "" {
				var more int
				re.Gestures, more = b(rc, is)
				if len(re.Gestures) == 0 {
					continue // the condition of the gesture holds for no object: the entry is left out
				}
				re.More = max(more, 0)
			}
			r.Entries = append(r.Entries, re)
		}
		out = append(out, r)
	}
	return out
}

// ceilDay rounds a duration in ms up to a whole day.
func ceilDay(ms int64) int64 {
	const day = 24 * 3_600_000
	return (ms + day - 1) / day * day
}

func msString(ms int64) *string {
	s := strconv.FormatInt(ms, 10)
	return &s
}

// scaled is n × num/den rounded up, for a retention in bytes that follows the one in time.
func scaled(n, num, den int64) int64 {
	if den <= 0 {
		return n
	}
	return int64(math.Ceil(float64(n) * float64(num) / float64(den)))
}
