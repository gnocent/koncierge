package remedy

import "slices"

// Classes of a line of the home screen (clusters/fleet.go), as strings: this package does not import clusters.
const (
	ClassProblem   = "problem"
	ClassRisk      = "risk"
	ClassOperation = "operation"
)

// Order puts the entries in the order a reader takes them: what to check first, then, for a risk, the workaround before the
// fix; for a real problem, the fix first when Koncierge prepares it, else the workaround first. Work in progress (an operation)
// keeps only its links: nothing to fix. Entries of one layer keep the order of the catalog.
func Order(class string, entries []Entry) []Entry {
	rank := map[string]int{LayerCheck: 0, LayerWorkaround: 1, LayerFix: 2}
	if class == ClassProblem && slices.ContainsFunc(entries, func(e Entry) bool { return e.Layer == LayerFix && e.Gesture != "" }) {
		rank = map[string]int{LayerCheck: 0, LayerFix: 1, LayerWorkaround: 2}
	}
	out := slices.Clone(entries)
	if class == ClassOperation {
		out = slices.DeleteFunc(out, func(e Entry) bool { return e.Gesture != "" || e.Outside })
	}
	slices.SortStableFunc(out, func(a, b Entry) int { return rank[a.Layer] - rank[b.Layer] })
	return out
}
