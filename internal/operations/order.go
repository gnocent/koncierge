package operations

import (
	"cmp"
	"slices"

	"koncierge/internal/source"
)

// Order is the order in which to restart the units left, the same for the advice of an operation and for a climb of
// version: the end of the machines already begun, then the rack of the last unit done, then by broker number; the unit
// that holds the leader of the quorum comes last. done is in the order the units were done; q is nil without a quorum.
// The units given are not changed.
func Order(left, done []UnitDef, q *source.Quorum) []UnitDef {
	begun := map[string]bool{}
	rack := ""
	for _, d := range done {
		if d.Machine != "" {
			begun[d.Machine] = true
		}
		if d.Rack != "" {
			rack = d.Rack
		}
	}
	// after says that a unit is not of those that go first.
	after := func(first bool) int {
		if first {
			return 0
		}
		return 1
	}
	leads := func(d UnitDef) bool { return q != nil && slices.Contains(d.Brokers, q.LeaderID) }
	number := func(d UnitDef) int32 {
		if len(d.Brokers) == 0 {
			return 0
		}
		return slices.Min(d.Brokers)
	}
	out := slices.Clone(left)
	slices.SortStableFunc(out, func(a, b UnitDef) int {
		return cmp.Or(
			cmp.Compare(after(!leads(a)), after(!leads(b))),
			cmp.Compare(after(begun[a.Machine]), after(begun[b.Machine])),
			cmp.Compare(after(rack != "" && a.Rack == rack), after(rack != "" && b.Rack == rack)),
			cmp.Compare(number(a), number(b)),
		)
	})
	return out
}
