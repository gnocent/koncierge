package collector

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/series"
	"koncierge/internal/source"
)

// shaped is a source whose groups the test shapes: a group in rebalance has no assignment, one that was not described
// has no member known.
type shaped struct {
	source.Source
	rebalancing map[string]bool
	undescribed map[string]bool
	incomplete  bool // the list of the groups is partial
	noConfig    bool // the brokers say nothing of their configuration
}

func (s *shaped) Topology(ctx context.Context) (*source.Topology, error) {
	topo, err := s.Source.Topology(ctx)
	if err != nil {
		return nil, err
	}
	topo.GroupsIncomplete = s.incomplete
	if s.noConfig {
		for i := range topo.Brokers {
			topo.Brokers[i].Config = nil
		}
	}
	for i := range topo.Groups {
		g := &topo.Groups[i]
		if s.rebalancing[g.Name] {
			for m := range g.Members {
				g.Members[m].Assigned = nil
			}
		}
		g.Undescribed = s.undescribed[g.Name]
	}
	return topo, nil
}

func newShapedRig(t *testing.T) (*rig, *shaped) {
	r := newRig(t)
	src := &shaped{Source: r.sim, rebalancing: map[string]bool{}, undescribed: map[string]bool{}}
	r.coll = New(r.cfg, src, r.hist, Options{Clock: r.clk})
	return r, src
}

// lastOf is the last value of a key of a buffer, and whether it has one.
func lastOf(buf *series.Buffer, key string) (int64, bool) {
	_, v, ok := buf.Last(key)
	return v, ok
}

// A partition is sized by its replicas, as a topic is: the partitions of a topic add up to it, as of the same capture.
func TestThePartitionsAddUpToTheirTopic(t *testing.T) {
	r := newRig(t)
	r.run(1)
	topo := r.coll.Latest().Topology
	sized := 0
	for _, tp := range topo.Topics {
		var sum int64
		for _, p := range tp.Partitions {
			v, ok := lastOf(r.coll.aggPartBytes, source.PartitionKey(tp.Name, p.ID))
			if !ok {
				t.Fatalf("%s/%d: no size", tp.Name, p.ID)
			}
			sum += v
		}
		want, ok := lastOf(r.coll.aggTopicBytes, tp.Name)
		if !ok || sum != want {
			t.Errorf("%s: partitions %d, topic %d (%v)", tp.Name, sum, want, ok)
		}
		if want > 0 {
			sized++
		}
	}
	if sized < 4 {
		t.Errorf("only %d topics hold bytes", sized)
	}
}

// A log dir that does not answer leaves the sizes short of a broker: nothing is written, as for topic_bytes.
func TestNoPartitionSizeWhenALogDirDoesNotAnswer(t *testing.T) {
	r := newRig(t)
	topo := func(err string) *source.Topology {
		return &source.Topology{At: start.UnixMilli(),
			Topics:       []source.Topic{{Name: "t", Partitions: []source.Partition{{ID: 0}, {ID: 1}}}},
			LogDirs:      []source.LogDir{{Broker: 1, Dir: "/a", Total: 100, Usable: 50, Err: err}},
			ReplicaSizes: []source.ReplicaSize{{Topic: "t", Partition: 0, Broker: 1, Size: 7}, {Topic: "t", Partition: 0, Broker: 2, Size: 8}},
		}
	}
	r.coll.feedTopology(topo("offline"))
	if v, ok := lastOf(r.coll.aggPartBytes, "t/0"); ok {
		t.Errorf("a size of %d with a log dir in error", v)
	}
	r.coll.feedTopology(topo(""))
	if v, ok := lastOf(r.coll.aggPartBytes, "t/0"); !ok || v != 15 {
		t.Errorf("t/0: %d (%v), want its two replicas, 15", v, ok)
	}
	if v, ok := lastOf(r.coll.aggPartBytes, "t/1"); ok {
		t.Errorf("t/1 has no replica that tells its size, not %d", v)
	}
}

// The readers of a partition are the groups with a member that has it: orders is read by billing (two members) once,
// and analytics, which is stopped, has no member. A rebalance leaves a trough, and the count comes back after it.
func TestThePartitionReadersAreTheGroupsWithAMemberAssigned(t *testing.T) {
	r, src := newShapedRig(t)
	r.run(21)
	for p := range 6 {
		if v, ok := lastOf(r.coll.aggPartReaders, source.PartitionKey("orders", int32(p))); !ok || v != 1 {
			t.Errorf("orders/%d: %d (%v), want billing alone", p, v, ok)
		}
	}
	if v, ok := lastOf(r.coll.aggPartReaders, "audit-log/0"); !ok || v != 0 {
		t.Errorf("a topic nobody reads has 0 readers, not %d (%v)", v, ok)
	}
	src.rebalancing["billing"] = true // its members have no assignment while it rebalances
	r.run(21)
	if v, ok := lastOf(r.coll.aggPartReaders, "orders/3"); !ok || v != 0 {
		t.Errorf("during the rebalance: %d (%v), want the trough, 0", v, ok)
	}
	if v, _ := lastOf(r.coll.aggPartReaders, "clickstream/3"); v != 1 {
		t.Errorf("another group is not in the trough: %d", v)
	}
	src.rebalancing["billing"] = false
	r.run(21)
	if v, _ := lastOf(r.coll.aggPartReaders, "orders/3"); v != 1 {
		t.Errorf("after the rebalance: %d, want 1", v)
	}
}

// A group whose members are not known may read the topic: no count is written for the topics it has positions on, but
// the mark of an unknown count, so that the count before it is not held over the gap.
func TestNoPartitionReadersWhereAnUndescribedGroupHasPositions(t *testing.T) {
	r, src := newShapedRig(t)
	src.undescribed["billing"] = true
	r.coll.CollectTopology(r.ctx) // no position is known yet: the readers of no topic are
	if v, ok := lastOf(r.coll.aggPartReaders, "payments/0"); !ok || v != readersUnknown {
		t.Errorf("payments/0: %d (%v), the readers are not known yet", v, ok)
	}
	r.coll.CollectOffsets(r.ctx)
	r.clk.Advance(5 * time.Minute)
	r.coll.CollectTopology(r.ctx)
	if v, _ := lastOf(r.coll.aggPartReaders, "orders/0"); v != readersUnknown {
		t.Errorf("orders/0: %d while billing, not described, has positions on it", v)
	}
	if v, ok := lastOf(r.coll.aggPartReaders, "payments/0"); !ok || v != 1 {
		t.Errorf("payments/0: %d (%v), the other topics are counted", v, ok)
	}
}

// The list of the groups that is partial leaves the readers unknown, not at 0.
func TestNoPartitionReadersWhenTheListOfTheGroupsIsPartial(t *testing.T) {
	r, src := newShapedRig(t)
	r.run(1)
	src.incomplete = true
	r.clk.Advance(5 * time.Minute)
	r.run(1)
	if v, _ := lastOf(r.coll.aggPartReaders, "orders/0"); v != readersUnknown {
		t.Errorf("orders/0: %d with a partial list of the groups", v)
	}
}

// A manual group has no member: it reads where its position moves forward, in the slice or in the one before (it has
// not committed yet at the start of a slice). A coordinated group that emptied does not count, whatever its commits.
func TestAManualGroupReadsWhereItsPositionAdvances(t *testing.T) {
	m := newManualRig(t, nil)
	m.src.gone = 100
	m.step(100, 15*time.Second)
	m.src.gone = 110 // gone moves too: it is coordinated, which the filter on the manual groups leaves out
	m.step(110, 5*time.Minute)
	m.coll.CollectTopology(m.ctx) // the slice after the one of the advance
	if v, ok := lastOf(m.coll.aggPartReaders, "clickstream/0"); !ok || v != 2 {
		t.Errorf("clickstream/0: %d (%v), want clickstream-agg and assign-app, not gone", v, ok)
	}
	if v, _ := lastOf(m.coll.aggPartReaders, "clickstream/1"); v != 1 {
		t.Errorf("clickstream/1: %d, assign-app does not commit it", v)
	}
	m.step(110, 10*time.Minute) // a later slice, the position does not move
	m.step(110, 0)
	m.coll.CollectTopology(m.ctx)
	if v, _ := lastOf(m.coll.aggPartReaders, "clickstream/0"); v != 1 {
		t.Errorf("after the slices without an advance: %d, want 1", v)
	}
}

// A manual group that commits all the time is written when it changes the count and not at each slice, and a commit seen
// after the last capture of a slice counts in the next one.
func TestAManualGroupThatCommitsIsWrittenOnlyWhenTheCountChanges(t *testing.T) {
	m := newManualRig(t, nil)
	for i := range 80 { // 20 min, a capture of the topology every 30 s
		m.step(int64(100+10*i), 15*time.Second)
		if i%2 == 1 {
			m.coll.CollectTopology(m.ctx)
		}
	}
	at := start.Unix()
	got := m.points(KindPartReaders, "clickstream/0", StepAgg, at, at+1800)
	if len(got) != 2 || got[0].V != 1 || got[1].V != 2 || got[1].T != at+300 {
		t.Errorf("points %+v, want 1 then 2 from the second slice, and nothing more", got)
	}
}

// A rebalance that lasts less than a slice leaves its trough: the lowest count of the slice is the one kept.
func TestARebalanceOfLessThanASliceLeavesItsTrough(t *testing.T) {
	r, src := newShapedRig(t)
	r.run(4) // 12:00 to 12:01
	src.rebalancing["billing"] = true
	r.run(2) // one capture in the rebalance
	src.rebalancing["billing"] = false
	r.run(22) // the group is back, to 12:07
	at := start.Unix()
	got := r.points(KindPartReaders, "orders/3", StepAgg, at, at+600)
	if len(got) != 2 || got[0].V != 0 || got[1].V != 1 || got[1].T != at+300 {
		t.Errorf("points %+v, want the trough in the first slice and the return in the second", got)
	}
}

// The size of a group is the partitions where it has a position, all its topics together.
func TestTheSizeOfAGroupIsItsPartitionsWithAPosition(t *testing.T) {
	m := newManualRig(t, nil)
	m.src.second = true
	m.step(100, 15*time.Second)
	for group, want := range map[string]int64{"billing": 6, "clickstream-agg": 12, "payments-svc": 3, "assign-app": 2, "gone": 1} {
		if v, ok := lastOf(m.coll.aggGroupParts, group); !ok || v != want {
			t.Errorf("%s: %d (%v), want %d", group, v, ok, want)
		}
	}
}

// points reads a series of a key over [from, to] (seconds), the buffer and the store together.
func (r *rig) points(kind, key string, step int32, from, to int64) []series.Point {
	r.t.Helper()
	b, err := r.coll.Series(r.ctx, kind, key, step, from, to)
	if err != nil {
		r.t.Fatal(err)
	}
	return b.Points(from, to)
}

// The size of a partition is a point an hour, taken at the first capture of the hour: the captures that follow in the
// same hour write nothing, and the next hour has its own.
func TestThePartitionSizeIsAPointAnHour(t *testing.T) {
	r := newRig(t)
	r.run(21) // 5 min, ten captures of the topology
	hour := start.Unix()
	if got := r.points(KindPartBytes, "orders/0", StepHour, hour, hour+3600); len(got) != 1 {
		t.Fatalf("%d points in the first hour, want 1: %+v", len(got), got)
	}
	_, first, _ := r.coll.aggPartBytes.Last("orders/0")
	r.run(120) // 30 min more, the log of orders grows meanwhile
	if _, v, _ := r.coll.aggPartBytes.Last("orders/0"); v != first {
		t.Errorf("the size changed within the hour: %d then %d", first, v)
	}
	r.run(140) // into the next hour
	got := r.points(KindPartBytes, "orders/0", StepHour, hour, hour+2*3600)
	if len(got) != 2 || got[1].T != hour+3600 || got[1].V < got[0].V {
		t.Errorf("points %+v, want one an hour", got)
	}
	// What is kept, flushed and read again from the store, is at the same step.
	r.coll.flush(r.ctx)
	r.open()
	if again := r.points(KindPartBytes, "orders/0", StepHour, hour, hour+2*3600); len(again) != 2 {
		t.Errorf("after a restart: %+v", again)
	}
}

// The readers of a partition are written when their count changes, and once an hour for those that do not change.
func TestThePartitionReadersAreWrittenWhenTheyChange(t *testing.T) {
	r, src := newShapedRig(t)
	r.run(61) // 15 min, the count of orders/3 is 1 all along
	at := start.Unix()
	if got := r.points(KindPartReaders, "orders/3", StepAgg, at, at+900); len(got) != 1 || got[0].V != 1 {
		t.Fatalf("a count that does not change is written once: %+v", got)
	}
	src.rebalancing["billing"] = true
	r.run(21)
	src.rebalancing["billing"] = false
	r.run(21)
	got := r.points(KindPartReaders, "orders/3", StepAgg, at, at+3600)
	if len(got) != 3 || got[0].V != 1 || got[1].V != 0 || got[2].V != 1 {
		t.Fatalf("the trough and the return are written: %+v", got)
	}
	// Nothing for the other partitions of the group that did not change... but the recall of the hour.
	r.run(160) // past the hour of the first point
	got = r.points(KindPartReaders, "payments/0", StepAgg, at, at+2*3600)
	if len(got) != 2 || got[1].T-got[0].T != 3600 {
		t.Errorf("one point, then the recall an hour after: %+v", got)
	}
}

// The hour is made only when a size was written: a capture with no size (no replica has answered yet) leaves the next
// one the hour.
func TestTheHourOfTheSizesIsNotMadeWithoutASize(t *testing.T) {
	r := newRig(t)
	topo := func(sizes ...source.ReplicaSize) *source.Topology {
		return &source.Topology{At: start.UnixMilli(), Topics: []source.Topic{{Name: "t", Partitions: []source.Partition{{ID: 0}}}}, ReplicaSizes: sizes}
	}
	r.coll.feedTopology(topo())
	if _, _, ok := r.coll.aggPartBytes.Last("t/0"); ok {
		t.Fatal("a size with no replica")
	}
	r.coll.feedTopology(topo(source.ReplicaSize{Topic: "t", Partition: 0, Broker: 1, Size: 9}))
	if v, ok := lastOf(r.coll.aggPartBytes, "t/0"); !ok || v != 9 {
		t.Errorf("t/0: %d (%v), the capture that has a size writes the hour", v, ok)
	}
}

// What a broker sends in replication is the rise of the partitions it leads, once a follower.
func TestTheLeaderServesEachOfItsFollowers(t *testing.T) {
	c := &Cluster{est: map[int32]*brokerEst{1: newBrokerEst(1), 4: newBrokerEst(4)}}
	r := &route{leader: []int32{1, 4}, followers: [][]int32{{2, 3}, nil}, perMsg: []float64{10, 10}}
	c.estimate(r, 0, 100, false)
	c.estimate(r, 1, 7, false)
	c.estimate(r, 0, 50, true) // a reading by a group is not replication
	if got, none := c.est[1].n[estBytesServed], c.est[4].n[estBytesServed]; got != 2000 || none != 0 {
		t.Errorf("served %v and %v, want 2000 and 0", got, none)
	}
	if c.est[1].keys[estBytesServed] != "1|bytes_served" {
		t.Errorf("key %q", c.est[1].keys[estBytesServed])
	}
}

// A partition with no size of its own counts, for its topic, at the mean of the others; the counters of the brokers keep
// saying "at least"; a compacted topic, which has no mean, stays at 0.
func TestAnUnsizedPartitionCountsAtTheMeanOfItsTopic(t *testing.T) {
	c := &Cluster{est: map[int32]*brokerEst{1: newBrokerEst(1), 2: newBrokerEst(2)}}
	r := &route{leader: []int32{1, 2}, followers: [][]int32{nil, nil}, perMsg: []float64{10, 0}, sized: 1000, sizedHeld: 100}
	if got := c.estimate(r, 0, 100, false); got != 1000 {
		t.Errorf("the sized partition counts %v, want 1000", got)
	}
	if got := c.estimate(r, 1, 100, false); got != 1000 {
		t.Errorf("the unsized partition counts %v for the topic, want 1000 (the mean of 10 bytes)", got)
	}
	if b := c.est[2]; b.n[estBytesIn] != 0 || b.n[estUnsizedIn] != 100 {
		t.Errorf("its broker counts %v bytes and %v unsized messages, want 0 and 100", b.n[estBytesIn], b.n[estUnsizedIn])
	}
	compacted := &route{leader: []int32{1}, followers: [][]int32{nil}, perMsg: []float64{0}}
	if got := c.estimate(compacted, 0, 100, false); got != 0 {
		t.Errorf("a compacted topic counts %v, want 0", got)
	}
}
