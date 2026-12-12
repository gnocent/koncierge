package store

import (
	"context"
	"encoding/json"
)

// rebalanceCountsMax bounds the rebalances read to count a day of them; past it the counts are said cut.
const rebalanceCountsMax = 50000

// RebalanceCounts counts, by group, the rebalances of [from, to] that stopped a group that was running: the baselines (the
// first reading of a group), the generations without a member and the starts from empty (every member has just arrived,
// none left) do not count. The second result says the reading was cut at rebalanceCountsMax events, so that the counts of
// the groups that rebalanced least recently may be short.
func (h *History) RebalanceCounts(ctx context.Context, from, to int64) (map[string]int, bool, error) {
	evs, next, err := h.Events(ctx, from, to, []string{EvGroupRebalanced}, rebalanceCountsMax, nil)
	if err != nil {
		return nil, false, err
	}
	out := map[string]int{}
	for _, e := range evs {
		var d struct {
			Members  int      `json:"members"`
			Joined   []string `json:"joined"`
			Left     []string `json:"left"`
			Baseline bool     `json:"baseline"`
		}
		if json.Unmarshal(e.Details, &d) != nil || d.Baseline || d.Members == 0 {
			continue
		}
		if len(d.Left) == 0 && len(d.Joined) >= d.Members {
			continue
		}
		out[e.Subject]++
	}
	return out, next != nil, nil
}
