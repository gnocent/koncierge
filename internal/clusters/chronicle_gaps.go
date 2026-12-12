package clusters

import (
	"context"
	"slices"

	"koncierge/internal/chronicle"
	"koncierge/internal/store"
)

// RelGap is the relation of a hole in what Koncierge read: it says where the chronicle may be missing something.
const RelGap = chronicle.RelGap

// chronicleGapTypes are the stretches where nothing, or part, was read: Koncierge stopped, a capture that failed or was cut, a
// stretch of the log of metadata that was lost, a Connect cluster that did not answer.
var chronicleGapTypes = []string{store.EvCollectionGap, store.EvCaptureFailed, store.EvCapturePartial, store.EvMetadataLogGap, store.EvConnectGap}

// chronicleGapReach is how far after the window a hole is looked for: one that began in the window and ended after it still hides
// what happened in it.
const chronicleGapReach = 30 * 24 * 3600 * 1000

// gapReach is the end of the hole that covers `to`, or 0: what was seen at its end began, maybe, inside the window.
func gapReach(gaps ChronicleEvents, to int64) (reach int64) {
	for _, g := range gaps.Items {
		if g.TsLo < to && g.TsHi >= to {
			reach = max(reach, g.TsHi)
		}
	}
	return reach
}

// readChronicleGaps reads the holes of the collection that meet [from, to) (by overlap, not by their end): of the whole cluster,
// since a hole belongs to no object and hides what happened to all of them. There are few; the newest chronicleEventsMax are kept and Partial says when there were more.
func readChronicleGaps(ctx context.Context, h chronicleHistory, from, to int64) (ChronicleEvents, error) {
	var res ChronicleEvents
	evs, _, _, err := h.SearchEventsBudget(ctx, from, to+chronicleGapReach, store.EventFilter{Types: chronicleGapTypes}, chronicleEventsMax+1, nil)
	if err != nil {
		return res, err
	}
	evs = slices.DeleteFunc(evs, func(e store.Event) bool { return min(e.TsLo, e.TsHi) >= to }) // began after the window
	if len(evs) > chronicleEventsMax {
		evs, res.Partial = evs[:chronicleEventsMax], true
	}
	for _, e := range evs {
		res.Items = append(res.Items, ChronicleEvent{Event: e, Object: chronicle.Object{Kind: chronicle.KindCluster}, Relation: RelGap, Count: 1})
	}
	slices.SortStableFunc(res.Items, func(a, b ChronicleEvent) int { return int(b.TsHi - a.TsHi) })
	return res, nil
}
