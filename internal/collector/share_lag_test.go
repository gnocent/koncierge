package collector

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// shareSource adds a share group to the simulator, whose lag the test chooses: the broker counts
// the messages not acknowledged, there is no commit.
type shareSource struct {
	source.Source
	members bool
	lag     map[string]map[int32]source.SharePartition // topic -> partition
	cause   string                                     // the whole group is unreadable
	asked   int
}

func (s *shareSource) Topology(ctx context.Context) (*source.Topology, error) {
	topo, err := s.Source.Topology(ctx)
	if err != nil {
		return nil, err
	}
	g := source.Group{Name: "share-g", State: "Empty", Type: "share", ProtocolType: "share"}
	if s.members {
		g.State = "Stable"
		g.Members = []source.Member{{ID: "m1", ClientID: "c", Assigned: map[string][]int32{"orders": {0}}}}
	}
	topo.Groups = append(topo.Groups, g)
	slices.SortFunc(topo.Groups, func(a, b source.Group) int { return strings.Compare(a.Name, b.Name) })
	return topo, nil
}

func (s *shareSource) Offsets(ctx context.Context, topics, groups []string) (*source.OffsetsSample, error) {
	out, err := s.Source.Offsets(ctx, topics, groups)
	if err != nil {
		return nil, err
	}
	s.asked++
	out.Share = map[string]source.ShareLag{"share-g": {Unreadable: s.cause, Topics: s.lag}}
	return out, nil
}

type shareRig struct {
	*rig
	src *shareSource
}

func newShareRig(t *testing.T) *shareRig {
	r := newRig(t)
	m := &shareRig{rig: r, src: &shareSource{Source: r.sim}}
	r.coll = New(r.cfg, m.src, r.hist, Options{Clock: r.clk})
	r.coll.CollectTopology(r.ctx)
	return m
}

// step takes one capture with the lag of orders/0 and orders/1 that the broker counts.
func (m *shareRig) step(lag0, lag1 int64) {
	m.t.Helper()
	m.src.lag = map[string]map[int32]source.SharePartition{"orders": {0: {Start: 0, Lag: lag0}, 1: {Start: 7, Lag: lag1}}}
	m.coll.CollectOffsets(m.ctx)
	m.clk.Advance(15 * time.Second)
}

func (m *shareRig) rows() []diag.GroupLag {
	var out []diag.GroupLag
	for _, l := range m.coll.Live().Lags {
		if l.Group == "share-g" {
			out = append(out, l)
		}
	}
	return out
}

// The lag of a share group is the sum of the Lag of its partitions: its topic comes from the
// answer, whether it has members or not, its series are told, its delay is dated at the message
// the lag counts back from the end, and the speed of a consumption stays unknown.
func TestTheLagOfAShareGroupIsTheLagOfTheBroker(t *testing.T) {
	for _, members := range []bool{false, true} {
		m := newShareRig(t)
		m.src.members = members
		m.step(500, 9)
		m.step(500, 9)
		rows := m.rows()
		if len(rows) != 1 || rows[0].Topic != "orders" || rows[0].Lag != 509 || rows[0].Unreadable != "" {
			t.Fatalf("members %v: rows %+v", members, rows)
		}
		if b := rows[0].Behind; b == nil || b.Age() <= 0 || !rows[0].RateUnknown {
			t.Errorf("members %v: a delay, and no speed: %+v", members, rows[0])
		}
		if _, v, ok := m.coll.aggGroupTotal.Last("share-g"); !ok || v != 509 {
			t.Errorf("members %v: group_total %d %v", members, v, ok)
		}
		if _, v, ok := m.coll.aggGroupLag.Last("share-g|orders"); !ok || v != 509 {
			t.Errorf("members %v: group_lag %d %v", members, v, ok)
		}
		if _, v, ok := m.coll.aggGroupBehind.Last("share-g"); !ok || v <= 0 {
			t.Errorf("members %v: group_behind %d %v", members, v, ok)
		}
		if _, v, ok := m.coll.aggGroupPairBehind.Last("share-g|orders"); !ok || v <= 0 {
			t.Errorf("members %v: group_pair_behind %d %v", members, v, ok)
		}
		if got := m.coll.Latest().Offsets.Commits["share-g"]; len(got) != 0 {
			t.Errorf("members %v: commits of a share group: %v", members, got)
		}
	}
}

// A lag that grows is seen as growing, from the lags alone.
func TestTheLagOfAShareGroupGrows(t *testing.T) {
	m := newShareRig(t)
	for i := range int64(lagMinSamples + 2) {
		m.step(100+50*i, 0)
	}
	if rows := m.rows(); len(rows) != 1 || !rows[0].Growing || rows[0].Since == 0 {
		t.Errorf("%+v", rows)
	}
}

// What the broker does not say is unknown: no sample in the series, a row that says why, and the
// lag it had is not shown as the one of now. It comes back with the next reading.
func TestAnUnreadableShareLagIsUnknownNotZero(t *testing.T) {
	m := newShareRig(t)
	m.step(500, 9)
	_, before, _ := m.coll.aggGroupTotal.Last("share-g")

	// One partition not read: the topic has no lag, nor has the group.
	m.src.lag = map[string]map[int32]source.SharePartition{"orders": {0: {Start: 0, Lag: 600}, 1: {Start: -1, Lag: -1, Unreadable: "the broker gives no lag for the partition (-1)"}}}
	m.coll.CollectOffsets(m.ctx)
	m.clk.Advance(5 * time.Minute) // another slice of the series
	rows := m.rows()
	if len(rows) != 1 || rows[0].Unreadable == "" || rows[0].Lag != 0 || rows[0].Growing {
		t.Fatalf("a partition not read: %+v", rows)
	}
	if _, v, _ := m.coll.aggGroupTotal.Last("share-g"); v != before {
		t.Errorf("group_total moved to %d on a lag not read (was %d)", v, before)
	}

	// The whole group not read (no right on it): the topics it had are not read either.
	m.src.cause = "GROUP_AUTHORIZATION_FAILED: Group authorization failed."
	m.src.lag = nil
	m.coll.CollectOffsets(m.ctx)
	rows = m.rows()
	if len(rows) != 1 || !strings.Contains(rows[0].Unreadable, "GROUP_AUTHORIZATION_FAILED") {
		t.Fatalf("a group not read: %+v", rows)
	}
	m.clk.Advance(5 * time.Minute)
	m.coll.CollectOffsets(m.ctx)
	if rows := m.rows(); len(rows) != 1 || rows[0].Unreadable == "" {
		t.Errorf("the topic is gone from the rows at the second cycle: %+v", rows)
	}

	// Read again.
	m.src.cause = ""
	m.step(40, 2)
	if rows := m.rows(); len(rows) != 1 || rows[0].Unreadable != "" || rows[0].Lag != 42 {
		t.Errorf("read again: %+v", rows)
	}
}

// A share group has no commit to judge: it has no judgement of activity, the problem of a group
// that does not move (stuck) cannot be raised from its lag.
func TestAShareGroupIsNotJudgedByItsCommits(t *testing.T) {
	m := newShareRig(t)
	for range 12 {
		m.step(500, 9)
	}
	live := m.coll.Live()
	if _, ok := live.Activity["share-g"]; ok {
		t.Errorf("activity: %+v", live.Activity["share-g"])
	}
	if _, ok := live.Manual["share-g"]; ok {
		t.Errorf("manual: %+v", live.Manual["share-g"])
	}
}

// A share group with nothing waiting is up to date: a delay of 0, not an unknown one. A partition
// that is not read leaves no delay, neither on the row nor in the series.
func TestTheDelayOfAShareGroupIsZeroWhenUpToDateAndUnknownWhenNotRead(t *testing.T) {
	m := newShareRig(t)
	m.step(0, 0)
	m.step(0, 0)
	if rows := m.rows(); len(rows) != 1 || rows[0].Behind == nil || rows[0].Behind.Age() != 0 {
		t.Fatalf("up to date: %+v", rows)
	}
	for _, agg := range []struct {
		name, key string
		last      func(string) (int64, int64, bool)
	}{{"group_pair_behind", "share-g|orders", m.coll.aggGroupPairBehind.Last}, {"group_behind", "share-g", m.coll.aggGroupBehind.Last}} {
		if _, v, ok := agg.last(agg.key); !ok || v != 0 {
			t.Errorf("%s up to date: %d %v", agg.name, v, ok)
		}
	}
	at, _, _ := m.coll.aggGroupPairBehind.Last("share-g|orders")
	total, _, _ := m.coll.aggGroupBehind.Last("share-g")

	m.clk.Advance(5 * time.Minute) // another slice of the series
	m.src.lag = map[string]map[int32]source.SharePartition{"orders": {0: {Start: 0, Lag: 600}, 1: {Start: -1, Lag: -1, Unreadable: "not given"}}}
	m.coll.CollectOffsets(m.ctx)
	if rows := m.rows(); len(rows) != 1 || rows[0].Behind != nil {
		t.Errorf("a partition not read: %+v", rows)
	}
	if now, _, _ := m.coll.aggGroupPairBehind.Last("share-g|orders"); now != at {
		t.Errorf("group_pair_behind has a point on a lag not read")
	}
	if now, _, _ := m.coll.aggGroupBehind.Last("share-g"); now != total {
		t.Errorf("group_behind has a point on a lag not read")
	}

	m.src.cause, m.src.lag = "GROUP_AUTHORIZATION_FAILED", nil
	m.coll.CollectOffsets(m.ctx)
	if rows := m.rows(); len(rows) != 1 || rows[0].Behind != nil {
		t.Errorf("a group not read: %+v", rows)
	}
}
