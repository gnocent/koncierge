package store

import (
	"context"
	"math"
)

// rebalanceCountsMax bounds the rebalances read to count a day of them; past it the counts are said cut.
const rebalanceCountsMax = 50000

// RebalanceCounts counts, by group, the rebalances of [from, to] by CountsAsRebalance (the events carry it as `counted`). The second result says the reading was cut at rebalanceCountsMax events, so that the counts of
// the groups that rebalanced least recently may be short.
func (h *History) RebalanceCounts(ctx context.Context, from, to int64) (map[string]int, bool, error) {
	evs, next, err := h.Events(ctx, from, to, []string{EvGroupRebalanced}, rebalanceCountsMax, nil)
	if err != nil {
		return nil, false, err
	}
	out := map[string]int{}
	for _, e := range evs {
		if e.Counted() {
			out[e.Subject]++
		}
	}
	return out, next != nil, nil
}

// RebalanceDates gives, by group, the dates (Unix ms, oldest first) of the rebalances of [from, to) that count (CountsAsRebalance),
// from one read of the journal for the whole cluster. The second result says the reading is not whole: cut at rebalanceCountsMax
// events, so that the groups that rebalanced least recently may lack some, or a stop of the collection (collection_gap) lies in
// the span, where nothing was read to tell a rebalance.
func (h *History) RebalanceDates(ctx context.Context, from, to int64) (map[string][]int64, bool, error) {
	evs, next, err := h.Events(ctx, from, to-1, []string{EvGroupRebalanced}, rebalanceCountsMax, nil)
	if err != nil {
		return nil, false, err
	}
	out := map[string][]int64{}
	for i := len(evs) - 1; i >= 0; i-- { // the list is newest first
		if e := evs[i]; e.Counted() {
			out[e.Subject] = append(out[e.Subject], e.TsHi)
		}
	}
	gaps, _, err := h.Events(ctx, from, math.MaxInt64, []string{EvCollectionGap}, 1<<20, nil)
	if err != nil {
		return nil, false, err
	}
	hole := false
	for _, g := range gaps {
		// A stop starts at TsLo (0: not known, then it lies where it ends) and ends at TsHi, which may be after the span.
		hole = hole || g.TsLo > 0 && g.TsLo < to || g.TsLo == 0 && g.TsHi < to
	}
	return out, next != nil || hole, nil
}
