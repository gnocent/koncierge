package store

import (
	"testing"
	"time"
)

// Only the rebalances that stopped a running group are counted: not a baseline, not a generation without member, not a
// start from empty; each group has its own count.
func TestRebalanceCountsLeaveOutBaselinesEmptiesAndStartsFromEmpty(t *testing.T) {
	e, first := exactEnv(t)
	second := next(first, 30*time.Second)
	at := first.At + 1000
	rb := func(group string, n int, r Rebalance) Rebalance {
		r.At, r.Group, r.Generation, r.Previous = at+int64(n), group, int32(n), int32(n-1)
		return r
	}
	e.ingestWith(second, &Exact{Rebalances: []Rebalance{
		rb("range", 1, Rebalance{Baseline: true, Joined: []string{"a", "b"}, Members: 2}),
		rb("range", 2, Rebalance{Joined: []string{"a", "b"}, Members: 2}), // start from empty
		rb("range", 3, Rebalance{Joined: []string{"c"}, Left: []string{"b"}, Members: 2}),
		rb("range", 4, Rebalance{Left: []string{"a", "c"}, Members: 0}), // no member
		rb("range", 5, Rebalance{Joined: []string{"d"}, Members: 2}),
		rb("other", 6, Rebalance{Left: []string{"x"}, Members: 1}),
	}})
	got, cut, err := e.h.RebalanceCounts(e.ctx, first.At, second.At)
	if err != nil || cut {
		t.Fatalf("%v cut=%v", err, cut)
	}
	if len(got) != 2 || got["range"] != 2 || got["other"] != 1 {
		t.Errorf("counts %v", got)
	}
	if got, _, _ := e.h.RebalanceCounts(e.ctx, second.At+1, second.At+10); len(got) != 0 {
		t.Errorf("outside the window: %v", got)
	}
}
