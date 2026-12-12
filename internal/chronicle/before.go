package chronicle

// RelGap is the relation of a hole in what Koncierge read: it says where the chronicle may be missing something.
const RelGap = "gap"

// RelCluster is the relation of what belongs to no object: the quorum, the global level of the registry.
const RelCluster = "cluster"

// Before is "just before": what stands in the window [At-Back, At) around an object, in three steps by distance (on it, next to
// it, elsewhere in the cluster). It says what lies close in time, never what caused what.
type Before struct {
	At   int64  `json:"at"`
	Back int64  `json:"back"` // ms
	Self []Item `json:"self"` // on the object, newest first
	Near []Item `json:"near"` // on a neighbour
	// Late are the changes that began before At and were seen after it: an interval (TsLo, Ts), never an instant. A configuration
	// read every ten minutes, changed at 13:45 and seen at 13:52, is one for an alert of 13:50.
	Late []Item `json:"late,omitempty"`
	// Gaps are the holes of the collection that meet the window (an interval): they belong to no object, so to no step.
	Gaps []Item `json:"gaps,omitempty"`
	// Elsewhere counts by type what happened on the rest of the cluster; the lines are not given.
	Elsewhere map[string]int `json:"elsewhere,omitempty"`
	// Older is the newest change of the object before the window, given when nothing stands on the object in it.
	Older *Item `json:"older,omitempty"`
}

// SplitBefore sorts the items of a chronicle (newest first) into the steps of the window [at-back, at). An item of the
// cluster itself (relation RelCluster) is counted by type in Elsewhere. Annotations and gestures go with the step of their object.
func SplitBefore(items []Item, at, back int64) Before {
	b := Before{At: at, Back: back, Self: []Item{}, Near: []Item{}}
	lo := at - back
	for _, it := range items {
		begin := it.Ts
		if it.TsLo != 0 {
			begin = it.TsLo
		}
		switch {
		case it.Relation == RelGap:
			if it.Ts >= lo && begin < at {
				b.Gaps = append(b.Gaps, it)
			}
		case it.Source == "event" && begin < at && it.Ts >= at:
			b.Late = append(b.Late, it)
		case it.Ts < lo || begin >= at || it.Source == "event" && it.Ts >= at:
		case it.Relation == RelCluster:
			if b.Elsewhere == nil {
				b.Elsewhere = map[string]int{}
			}
			kind := it.Type
			if kind == "" { // an operation has no type: its source says what it is
				kind = it.Source
			}
			b.Elsewhere[kind] += max(it.Count, 1)
		case it.Relation == RelSelf:
			b.Self = append(b.Self, it)
		default:
			b.Near = append(b.Near, it)
		}
	}
	return b
}
