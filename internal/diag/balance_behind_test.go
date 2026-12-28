package diag

import "testing"

// Equal shares of the production, and one member that does not follow: the load stays balanced, and the member is counted.
func TestABalancedLoadCountsTheMembersBehind(t *testing.T) {
	g := grp([]int32{0, 1}, []int32{2, 3})
	read := func(v float64) *float64 { return &v }
	n := func(v int64) *int64 { return &v }
	parts := map[int32]PartitionRead{
		0: {Read: read(10), Lag: n(0), BehindMs: n(0)},
		1: {Read: read(10), Lag: n(3), BehindMs: n(59_999)},
		2: {Read: read(4), Lag: n(500), BehindMs: n(60_000)},
		3: {Read: read(3), Lag: n(700), BehindMs: n(90_000)},
	}
	at := func(_ string, p int32) PartitionRead { return parts[p] }
	rates := balRates(map[int32]float64{0: 10, 1: 10, 2: 10, 3: 10})
	b := MemberBalance(g, rates)
	AddMemberLags(&b, g, at)
	if b.State != BalanceBalanced || b.Behind == nil || *b.Behind != 1 {
		t.Fatalf("state %s behind %v", b.State, b.Behind)
	}
	for i, want := range []struct {
		read        float64
		lag, behind int64
	}{{20, 3, 59_999}, {7, 1200, 90_000}} {
		m := b.Members[i]
		if m.Read == nil || *m.Read != want.read || m.Lag == nil || *m.Lag != want.lag || m.BehindMs == nil || *m.BehindMs != want.behind {
			t.Errorf("member %d: %+v, want %+v", i, m, want)
		}
	}

	// What is not collected is absent, not 0; a member known late stays counted, and one that may be late leaves the count unknown.
	parts[2] = PartitionRead{}
	b = MemberBalance(g, rates)
	AddMemberLags(&b, g, at)
	if m := b.Members[1]; m.Read != nil || m.Lag != nil || m.BehindMs != nil || b.Behind == nil || *b.Behind != 1 {
		t.Errorf("one partition unread beside a late one: %+v, behind %v", m, b.Behind)
	}
	parts[0] = PartitionRead{}
	b = MemberBalance(g, rates)
	AddMemberLags(&b, g, at)
	if b.Behind != nil {
		t.Errorf("a member that may be late: behind %d, want none", *b.Behind)
	}
}
