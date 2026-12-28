package clusters

import (
	"slices"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

func lagOf(n int64) *int64 { return &n }

func partsWithLag(lags ...int64) []positionOut {
	out := make([]positionOut, len(lags))
	for i, l := range lags {
		out[i] = positionOut{Topic: "orders", Partition: int32(i), Lag: lagOf(l)}
	}
	return out
}

// A partition that lags and does not move is designated, with the date from which it stands still and what the others
// say; the others are marked or not, and what was checked is set aside.
func TestVerdictDesignatesTheBlockedPartition(t *testing.T) {
	positions := partsWithLag(700, 800, 131462, 900)
	p2, p3 := int32(2), int32(3)
	act := diag.Activity{State: diag.ActivityActive, Stalled: []diag.Stall{
		{Topic: "orders", Partition: &p3, Since: 5000}, {Topic: "orders", Partition: &p2, Since: 1000}, {Topic: "other", Partition: &p2, Since: 1}}}
	v := crossingVerdictOf("orders", positions, act, true, true, diag.RebalanceSummary{Source: diag.RebalanceStream}, true)
	if v.Kind != verdictBlocked || v.Partition == nil || *v.Partition != 2 || v.Since != 1000 || v.Blocked != 2 || *v.Lag != 131462 {
		t.Fatalf("verdict: %+v", v)
	}
	if v.Others == nil || v.Others.Min != 700 || v.Others.Max != 900 || v.Others.Partitions != 3 {
		t.Errorf("others: %+v", v.Others)
	}
	if positions[2].StalledSince == nil || *positions[2].StalledSince != 1000 || *positions[3].StalledSince != 5000 || positions[0].StalledSince != nil {
		t.Errorf("marks: %+v", positions)
	}
	for _, r := range v.RuledOut {
		if r.Code == "stalled" {
			t.Errorf("set aside what is the case: %+v", v.RuledOut)
		}
	}
}

// No partition in cause: the verdict says what it checked. What could not be checked is not said to be set aside.
func TestVerdictSaysWhatItSetAside(t *testing.T) {
	positions := partsWithLag(9541, 11348, 13572, 12000)
	v := crossingVerdictOf("orders", positions, diag.Activity{State: diag.ActivityActive}, true, true, diag.RebalanceSummary{Source: diag.RebalanceStream}, true)
	if v.Kind != verdictNone || v.Partition != nil || len(v.RuledOut) != 3 {
		t.Fatalf("verdict: %+v", v)
	}
	if h := v.RuledOut[1]; h.Code != "hot" || *h.Min != 9541 || *h.Max != 13572 || h.Ratio == nil || *h.Ratio < 1.42 || *h.Ratio > 1.43 {
		t.Errorf("hot: %+v", h)
	}
	if r := v.RuledOut[2]; r.Code != "rebalance" || r.WindowMs != diag.RebalanceWindow.Milliseconds() {
		t.Errorf("rebalance: %+v", r)
	}
	// The activity of the group is not known (fewer than two advances), the rebalances neither: nothing is set aside but the lag.
	v = crossingVerdictOf("orders", partsWithLag(1, 2, 3), diag.Activity{State: diag.ActivityUnknown}, true, true, diag.RebalanceSummary{}, false)
	if len(v.RuledOut) != 1 || v.RuledOut[0].Code != "hot" {
		t.Errorf("unknown: %+v", v.RuledOut)
	}
	// Not live, no activity at all: no hypothesis is set aside by what was not watched.
	v = crossingVerdictOf("orders", partsWithLag(1, 2, 3), diag.Activity{}, false, true, diag.RebalanceSummary{}, false)
	if len(v.RuledOut) != 0 {
		t.Errorf("no activity: %+v", v.RuledOut)
	}
	// A hot partition: designated when none stands still.
	hot := diag.Activity{State: diag.ActivityActive, Hot: diag.Hot{Topic: "orders", Partition: 1, Lag: 50000, Total: 60000, Counted: 4}}
	v = crossingVerdictOf("orders", partsWithLag(1000, 50000, 4000, 5000), hot, true, true, diag.RebalanceSummary{}, false)
	if v.Kind != verdictHot || *v.Partition != 1 {
		t.Errorf("hot: %+v", v)
	}
}

// A group that reads nothing (no member, no commit that moves), or of which the advances are not known, gets no verdict: it says why, and
// never that no partition is in cause. The stopped group keeps the oldest partition that lags and stands still, for the jump.
func TestVerdictOfAGroupThatDoesNotReadSaysItCannotTell(t *testing.T) {
	p1 := int32(1)
	stopped := diag.Activity{State: diag.ActivityInactive, Stalled: []diag.Stall{{Topic: "orders", Partition: &p1, Since: 4000}}}
	v := crossingVerdictOf("orders", partsWithLag(500, 9000, 700, 800), stopped, true, false, diag.RebalanceSummary{Source: diag.RebalanceStream}, true)
	if v.Kind != verdictUnknown || v.Reason != reasonStopped || v.Partition == nil || *v.Partition != 1 || v.Since != 4000 {
		t.Fatalf("stopped: %+v", v)
	}
	if len(v.RuledOut) != 0 {
		t.Errorf("a stopped group set something aside: %+v", v.RuledOut)
	}
	// With no stalled partition to keep: no partition, still no verdict.
	v = crossingVerdictOf("orders", partsWithLag(1, 2, 3), diag.Activity{State: diag.ActivityInactive}, true, false, diag.RebalanceSummary{}, false)
	if v.Kind != verdictUnknown || v.Reason != reasonStopped || v.Partition != nil {
		t.Errorf("stopped, nothing stalled: %+v", v)
	}
	// Members, but no advance known: the activity of the partitions is not there to be judged.
	v = crossingVerdictOf("orders", partsWithLag(1, 2), diag.Activity{}, false, true, diag.RebalanceSummary{}, false)
	if v.Kind != verdictUnknown || v.Reason != reasonNoActivity || v.Partition != nil {
		t.Errorf("no activity: %+v", v)
	}
	v = crossingVerdictOf("orders", partsWithLag(1, 2), diag.Activity{State: diag.ActivityUnknown}, true, true, diag.RebalanceSummary{}, false)
	if v.Kind != verdictUnknown || v.Reason != reasonNoActivity {
		t.Errorf("activity unknown: %+v", v)
	}
}

// Three partitions out of twelve hold the lag, none more than half of it: they are named, with what they have in common.
func TestVerdictNamesTheFewPartitionsThatHoldTheLag(t *testing.T) {
	positions := partsWithLag(43376, 1, 1, 1, 44258, 1, 1, 1, 37825, 1, 1, 1)
	members := []source.Member{
		{ID: "a", ClientHost: "/10.152.108.72", Assigned: map[string][]int32{"orders": {0, 1}}},
		{ID: "b", ClientHost: "/10.152.108.72", Assigned: map[string][]int32{"orders": {4, 8}}},
	}
	positions[0].Member, positions[4].Member, positions[8].Member = "a", "b", "b"
	act := diag.Activity{State: diag.ActivityActive}
	v := crossingVerdictOf("orders", positions, act, true, true, diag.RebalanceSummary{}, false, members...)
	if v.Kind != verdictFew || !slices.Equal(v.Partitions, []int32{0, 4, 8}) || v.Partition != nil {
		t.Fatalf("verdict: %+v", v)
	}
	if v.Host != "10.152.108.72" || v.Member != "" || v.Share < 0.99 || v.Share > 1 {
		t.Errorf("common: host %q, member %q, share %v", v.Host, v.Member, v.Share)
	}
	if len(v.RuledOut) != 2 || v.RuledOut[1].Code != "hot" {
		t.Errorf("ruled out: %+v", v.RuledOut)
	}
	// Two machines: no host is said.
	members[1].ClientHost = "/10.152.108.73"
	v = crossingVerdictOf("orders", positions, act, true, true, diag.RebalanceSummary{}, false, members...)
	if v.Kind != verdictFew || v.Host != "" {
		t.Errorf("two machines: %+v", v)
	}
}
