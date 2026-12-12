package diag

import (
	"testing"

	"koncierge/internal/source"
)

// grp builds a classic group: each member holds the partitions of "t" it is given.
func grp(parts ...[]int32) *source.Group {
	g := &source.Group{Name: "g", State: "Stable", ProtocolType: "consumer"}
	for i, ps := range parts {
		g.Members = append(g.Members, source.Member{ID: string(rune('a' + i)), Assigned: map[string][]int32{"t": ps}})
	}
	return g
}

func balRates(m map[int32]float64) func(string, int32) (float64, bool) {
	return func(_ string, p int32) (float64, bool) { r, ok := m[p]; return r, ok }
}

func balNear(a *float64, want float64) bool { return a != nil && *a > want-1e-9 && *a < want+1e-9 }

// 3 members for 4 partitions of equal rates: the busiest holds two, 1.5 times the fair share, which the partitions do not allow
// to better; 6 partitions, or 2 or 4 members, would.
func TestThreeMembersForFourEqualPartitions(t *testing.T) {
	b := MemberBalance(grp([]int32{0, 1}, []int32{2}, []int32{3}), balRates(map[int32]float64{0: 10, 1: 10, 2: 10, 3: 10}))
	if b.State != BalanceUnbalanced || b.Cause != CausePartitions || !balNear(b.WorstX, 1.5) || !balNear(b.BestX, 1.5) || b.BestApprox {
		t.Fatalf("%+v", b)
	}
	if b.Even == nil || b.Even.Partitions != 6 || len(b.Even.Members) != 2 || b.Even.Members[0] != 2 || b.Even.Members[1] != 4 {
		t.Errorf("even: %+v", b.Even)
	}
}

// 3 members for 6 partitions, one hot: a better split exists (the assignment is to blame).
func TestAHotPartitionThatTheAssignmentCouldSpread(t *testing.T) {
	b := MemberBalance(grp([]int32{0, 1}, []int32{2, 3}, []int32{4, 5}), balRates(map[int32]float64{0: 100, 1: 10, 2: 10, 3: 10, 4: 10, 5: 10}))
	if b.State != BalanceUnbalanced || b.Cause != CauseAssignment || b.Even != nil || !b.BestApprox {
		t.Fatalf("%+v", b)
	}
	// the hot partition alone is the best split: 100 over a fair 50
	if !balNear(b.BestX, 2.0) || !balNear(b.WorstX, 2.2) {
		t.Errorf("best %v worst %v", *b.BestX, *b.WorstX)
	}
}

func TestMoreMembersThanPartitionsLeavesSomeIdle(t *testing.T) {
	b := MemberBalance(grp([]int32{0}, []int32{1}, []int32{2}, nil, nil, nil), balRates(map[int32]float64{0: 10, 1: 10, 2: 10}))
	if b.Idle != 3 || b.State != BalanceUnbalanced || b.Cause != CausePartitions || !balNear(b.WorstX, 2) {
		t.Errorf("%+v", b)
	}
	// four members for three partitions: not unbalanced (1.33), but one member has nothing
	b = MemberBalance(grp([]int32{0}, []int32{1}, []int32{2}, nil), balRates(map[int32]float64{0: 10, 1: 10, 2: 10}))
	if b.State != BalanceIdle || b.Idle != 1 || !balNear(b.WorstX, 4.0/3) {
		t.Errorf("%+v", b)
	}
}

func TestABalancedGroupAndTheGroupsThatAreLeftOut(t *testing.T) {
	r := balRates(map[int32]float64{0: 10, 1: 10})
	if b := MemberBalance(grp([]int32{0}, []int32{1}), r); b.State != BalanceBalanced || !balNear(b.WorstX, 1) {
		t.Errorf("balanced: %+v", b)
	}
	if b := MemberBalance(grp([]int32{0, 1}), r); b.State != BalanceBalanced { // one member: nothing to share
		t.Errorf("one member: %+v", b)
	}
	if b := MemberBalance(&source.Group{Type: "share", Members: []source.Member{{ID: "x"}}}, r); b.State != BalanceNotApplicable {
		t.Errorf("share: %+v", b)
	}
	if b := MemberBalance(&source.Group{State: "Empty"}, r); b.State != BalanceNotApplicable { // manual
		t.Errorf("manual: %+v", b)
	}
	if b := MemberBalance(&source.Group{State: "Empty", ProtocolType: "consumer"}, r); b.State != BalanceNoMember {
		t.Errorf("no member: %+v", b)
	}
	if b := MemberBalance(nil, r); b.State != BalanceNotApplicable {
		t.Errorf("nil: %+v", b)
	}
}

func TestMembersWithoutAssignmentAreUnmeasuredNotWithoutMember(t *testing.T) {
	b := MemberBalance(&source.Group{State: "PreparingRebalance", ProtocolType: "consumer", Members: []source.Member{{ID: "a"}, {ID: "b"}}}, balRates(nil))
	if b.State != BalanceUnmeasured || len(b.Members) != 2 || b.Idle != 2 {
		t.Errorf("%+v", b)
	}
}

func TestUnmeasuredRatesAreNeverBalanced(t *testing.T) {
	b := MemberBalance(grp([]int32{0, 1}, []int32{2}), balRates(map[int32]float64{0: 10, 1: 10})) // 2 unknown
	if b.State != BalanceUnmeasured || b.WorstX != nil || b.Members[0].Partitions != 2 || b.Members[0].Rate != nil {
		t.Errorf("%+v", b)
	}
}

func TestBelowOneMessagePerSecondNothingIsJudged(t *testing.T) {
	b := MemberBalance(grp([]int32{0, 1}, []int32{2}), balRates(map[int32]float64{0: 0.3, 1: 0.3, 2: 0.3}))
	if b.State != BalanceUnmeasured || !balNear(b.WorstX, 4.0/3) { // too little traffic to say it is even
		t.Errorf("%+v", b)
	}
	at := MemberBalance(grp([]int32{0, 1}, []int32{2}), balRates(map[int32]float64{0: 1, 1: 0, 2: 0}))
	if at.State != BalanceUnbalanced { // exactly 1 msg/s, all on one member
		t.Errorf("at the threshold: %+v", at)
	}
	zero := MemberBalance(grp([]int32{0}, []int32{1}), balRates(map[int32]float64{0: 0, 1: 0}))
	if zero.State != BalanceUnmeasured || zero.WorstX != nil {
		t.Errorf("no traffic: %+v", zero)
	}
}

func TestTheThresholdsAreExact(t *testing.T) {
	// worst 1.5 is unbalanced, below is not: 2 members, loads 30 and 10 (fair 20, x 1.5); 29 and 11 (1.45)
	if b := MemberBalance(grp([]int32{0}, []int32{1}), balRates(map[int32]float64{0: 30, 1: 10})); b.State != BalanceUnbalanced {
		t.Errorf("1.5: %+v", b)
	}
	if b := MemberBalance(grp([]int32{0}, []int32{1}), balRates(map[int32]float64{0: 29, 1: 11})); b.State != BalanceBalanced {
		t.Errorf("1.45: %+v", b)
	}
	// the noise of the measure: 1.48 (29.6 and 10.4) is 1.5 to within two per cent
	if b := MemberBalance(grp([]int32{0}, []int32{1}), balRates(map[int32]float64{0: 29.6, 1: 10.4})); b.State != BalanceUnbalanced {
		t.Errorf("1.48: %+v", b)
	}
	if j := JudgeTimeouts(60_000, 600_000); j.SessionHigh || j.RebalanceHigh {
		t.Errorf("at the limits: %+v", j)
	}
	if j := JudgeTimeouts(60_001, 600_001); !j.SessionHigh || !j.RebalanceHigh {
		t.Errorf("beyond: %+v", j)
	}
	if j := JudgeTimeouts(0, 0); j.SessionHigh || j.RebalanceHigh {
		t.Errorf("unknown: %+v", j)
	}
	if AssignSlow(10_000) || !AssignSlow(10_001) {
		t.Error("assign threshold")
	}
}

func TestEvenOptions(t *testing.T) {
	if e := evenOptions(6, 4); e == nil || e.Partitions != 8 || len(e.Members) != 3 || e.Members[0] != 2 || e.Members[1] != 3 || e.Members[2] != 6 {
		t.Errorf("%+v", e)
	}
	if evenOptions(6, 3) != nil {
		t.Error("already even")
	}
	if e := evenOptions(12, 5); e == nil || e.Partitions != 15 || len(e.Members) != 3 || e.Members[0] != 3 || e.Members[1] != 4 || e.Members[2] != 6 {
		t.Errorf("%+v", e)
	}
}
