package store

import (
	"encoding/json"
	"sort"
	"time"
)

// EmptyStayMax is how long a group may stay without member before its way back stops being a restart to count: a job run by
// cron leaves its group empty for minutes, a consumer that restarts for a few seconds.
const EmptyStayMax = 60 * time.Second

// CountsAsRebalance says that a rebalance is one to count, the one rule for every number of rebalances. A baseline (the first
// reading of a group) never is, nor one that reaches a group without member (the way back carries the restart); one that leaves
// an empty group counts only after a stay empty that is known and shorter than EmptyStayMax (emptyMs, 0 when nothing dates it).
func CountsAsRebalance(baseline, fromEmpty, toEmpty bool, emptyMs int64) bool {
	if baseline || toEmpty {
		return false
	}
	return !fromEmpty || (emptyMs > 0 && emptyMs < EmptyStayMax.Milliseconds())
}

// rebalanceFacts are the details of a group_rebalanced event that the rule reads.
type rebalanceFacts struct {
	Members  int      `json:"members"`
	Joined   []string `json:"joined"`
	Left     []string `json:"left"`
	Baseline bool     `json:"baseline"`
}

// markCounted sets `counted` in the details of every group_rebalanced event of the list, by CountsAsRebalance. The stay empty
// before a start from empty is the span since the previous event of the same group in the list, when that one left the group
// empty; the oldest event of a group has no previous one in the list, so its stay is not known and a start from empty does not count.
func markCounted(evs []Event) {
	idx := map[string][]int{}
	for i, e := range evs {
		if e.Type == EvGroupRebalanced {
			idx[e.Subject] = append(idx[e.Subject], i)
		}
	}
	for _, list := range idx {
		sort.SliceStable(list, func(a, b int) bool {
			x, y := evs[list[a]], evs[list[b]]
			return x.TsHi < y.TsHi || (x.TsHi == y.TsHi && x.ID < y.ID)
		})
		var prevEmptyAt int64 = -1
		for _, i := range list {
			e := &evs[i]
			var f rebalanceFacts
			var all map[string]json.RawMessage
			if json.Unmarshal(e.Details, &f) != nil || json.Unmarshal(e.Details, &all) != nil {
				prevEmptyAt = -1
				continue
			}
			fromEmpty := !f.Baseline && f.Members-len(f.Joined)+len(f.Left) == 0
			var emptyMs int64
			if fromEmpty && prevEmptyAt >= 0 {
				emptyMs = e.TsHi - prevEmptyAt
			}
			all["counted"], _ = json.Marshal(CountsAsRebalance(f.Baseline, fromEmpty, f.Members == 0, emptyMs))
			if b, err := json.Marshal(all); err == nil {
				e.Details = b
			}
			prevEmptyAt = -1
			if f.Members == 0 {
				prevEmptyAt = e.TsHi
			}
		}
	}
}

// Counted is what an event says of itself: whether a group_rebalanced event counts as a rebalance (false when the field is absent).
func (e Event) Counted() bool {
	var d struct {
		Counted bool `json:"counted"`
	}
	return json.Unmarshal(e.Details, &d) == nil && d.Counted
}
