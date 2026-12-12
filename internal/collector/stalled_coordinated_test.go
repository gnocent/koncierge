package collector

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/offsetstream"
	"koncierge/internal/source"
)

// coordSource adds to the simulator "app", a coordinated group with one member that is assigned the
// partitions 0 and 1 of clickstream (and the partition 0 of orders when ordersToo), and commits
// the offsets the test gives, on the partitions 0 to 2 of clickstream: the partition 2 is not assigned.
type coordSource struct {
	source.Source
	commit    map[int32]int64
	caughtUp  map[int32]bool // the group has read up to the end of these partitions
	ordersToo bool
	// frozenOrders: the partition 0 of orders is committed at an offset that never moves, and one of
	// payments too, which nobody is assigned.
	frozenOrders bool
}

func (s *coordSource) Topology(ctx context.Context) (*source.Topology, error) {
	topo, err := s.Source.Topology(ctx)
	if err != nil {
		return nil, err
	}
	assigned := map[string][]int32{"clickstream": {0, 1}}
	if s.ordersToo {
		assigned["orders"] = []int32{0}
	}
	topo.Groups = append(topo.Groups, source.Group{Name: "app", State: "Stable", Type: "classic", ProtocolType: "consumer", Protocol: "range",
		Members: []source.Member{{ID: "m1", ClientID: "app-1", ClientHost: "10.0.0.1", Assigned: assigned}}})
	slices.SortFunc(topo.Groups, func(a, b source.Group) int { return strings.Compare(a.Name, b.Name) })
	return topo, nil
}

func (s *coordSource) Offsets(ctx context.Context, topics, groups []string) (*source.OffsetsSample, error) {
	o, err := s.Source.Offsets(ctx, topics, groups)
	if err != nil {
		return nil, err
	}
	c := map[string]map[int32]int64{"clickstream": {}}
	for p, off := range s.commit {
		if s.caughtUp[p] {
			off = o.End["clickstream"][p]
		}
		c["clickstream"][p] = off
	}
	if s.frozenOrders {
		c["orders"] = map[int32]int64{0: 50}
		c["payments"] = map[int32]int64{0: 10}
	}
	o.Commits["app"] = c
	return o, nil
}

// advStream is a stream that tells the advance of each partition.
type advStream struct {
	*fakeStream
	advances map[string][]offsetstream.PartitionAdvance
}

func (a *advStream) Advances(group string) ([]offsetstream.PartitionAdvance, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	adv, ok := a.advances[group]
	return slices.Clone(adv), ok || a.groups[group].Name != ""
}

type coordRig struct {
	*rig
	src *coordSource
	fs  *advStream
}

func newCoordRig(t *testing.T, withStream bool) *coordRig {
	r := newRig(t)
	c := &coordRig{rig: r, src: &coordSource{Source: r.sim, commit: map[int32]int64{0: 100, 1: 100, 2: 100}}}
	opts := Options{Clock: r.clk}
	if withStream {
		c.fs = &advStream{fakeStream: newFakeStream(offsetstream.Live), advances: map[string][]offsetstream.PartitionAdvance{}}
		opts.OffsetStream = c.fs
	}
	r.coll = New(r.cfg, c.src, r.hist, opts)
	r.coll.CollectTopology(r.ctx)
	return c
}

// capture takes one offsets capture, then lets d pass.
func (c *coordRig) capture(d time.Duration) {
	c.t.Helper()
	c.coll.CollectOffsets(c.ctx)
	c.clk.Advance(d)
}

// run takes captures every 15 s for d, the commit of the partition 0 moving at each one when move is set.
func (c *coordRig) run(d time.Duration, move bool) {
	for range int(d / (15 * time.Second)) {
		if move {
			c.src.commit[0] += 10
		}
		c.capture(15 * time.Second)
	}
}

func (c *coordRig) group(last, prev time.Time, adv ...offsetstream.PartitionAdvance) {
	c.fs.mu.Lock()
	defer c.fs.mu.Unlock()
	c.fs.groups["app"] = offsetstream.GroupInfo{Name: "app", Partitions: 3, CommitsTotal: 100, LastAdvance: last, PrevAdvance: prev}
	c.fs.advances["app"] = adv
}

func advOf(p int32, at time.Time) offsetstream.PartitionAdvance {
	return offsetstream.PartitionAdvance{Topic: "clickstream", Partition: p, At: at}
}

func stalledParts(a diag.Activity) []int32 {
	var out []int32
	for _, s := range a.Stalled {
		if s.Partition == nil {
			out = append(out, -1)
		} else {
			out = append(out, *s.Partition)
		}
	}
	return out
}

// A coordinated group that has members and recommits the same offset: its commits are fresh and its
// positions do not move. The group is judged like a manual one (its judgement is carried for every group,
// the manual ones stay apart), and the partitions assigned to its member that lag and did not advance
// for longer than the window are told; the one that nobody holds is not.
func TestACoordinatedGroupThatRecommitsTheSameOffsetIsStalled(t *testing.T) {
	c := newCoordRig(t, true)
	c.run(8*time.Minute, false)
	now := c.clk.Now()
	frozen := now.Add(-7 * time.Minute)
	c.group(frozen, frozen.Add(-5*time.Second), advOf(0, frozen), advOf(1, frozen), advOf(2, frozen))
	agg := c.coll.Live()
	a, ok := agg.Activity["app"]
	if !ok || a.State != diag.ActivityInactive || a.Source != diag.SourceStream {
		t.Fatalf("app: %+v (judged %v)", a, ok)
	}
	if got := stalledParts(a); !slices.Equal(got, []int32{0, 1}) || a.StalledTotal != 2 {
		t.Fatalf("stalled %v (total %d), want the assigned partitions 0 and 1", got, a.StalledTotal)
	}
	if a.Stalled[0].Since != frozen.UnixMilli() || a.Stalled[0].NoCommit {
		t.Errorf("since %d, want the last advance %d", a.Stalled[0].Since, frozen.UnixMilli())
	}
	if _, manual := agg.Manual["app"]; manual {
		t.Error("a coordinated group is not manual")
	}
	// One partition moves, the other does not: the group is active, the frozen one is told alone.
	c.group(now.Add(-time.Minute), now.Add(-2*time.Minute), advOf(0, now.Add(-time.Minute)), advOf(1, frozen), advOf(2, frozen))
	a = c.coll.Live().Activity["app"]
	if got := stalledParts(a); a.State != diag.ActivityActive || !slices.Equal(got, []int32{1}) {
		t.Fatalf("a partial freeze: %+v, stalled %v", a, got)
	}
}

// A group with no member has no partition assigned: nothing of it is stalled, however long it lags.
func TestAGroupWithNoMemberHasNoAssignedPartitionToStall(t *testing.T) {
	c := newCoordRig(t, true)
	c.run(8*time.Minute, false)
	frozen := c.clk.Now().Add(-7 * time.Minute)
	c.group(frozen, frozen.Add(-5*time.Second), advOf(0, frozen), advOf(1, frozen))
	topo := c.coll.Latest().Topology
	for i := range topo.Groups {
		if topo.Groups[i].Name == "app" {
			topo.Groups[i].Members = nil
		}
	}
	a := c.coll.Live().Activity["app"]
	if len(a.Stalled) != 0 {
		t.Fatalf("no member, no assigned partition: %+v", a.Stalled)
	}
}

// A lag on a partition that nobody holds is no freeze: the assigned ones are caught up.
func TestALagOnAPartitionThatIsNotAssignedIsNotStalled(t *testing.T) {
	c := newCoordRig(t, true)
	c.src.caughtUp = map[int32]bool{0: true, 1: true}
	c.run(8*time.Minute, false)
	frozen := c.clk.Now().Add(-7 * time.Minute)
	c.group(frozen, frozen.Add(-5*time.Second), advOf(0, frozen), advOf(1, frozen), advOf(2, frozen))
	a := c.coll.Live().Activity["app"]
	if len(a.Stalled) != 0 || a.StalledTotal != 0 {
		t.Fatalf("the partition 2 lags and is not assigned: %+v", a.Stalled)
	}
}

// S4: a consumer that commits every 10 minutes is never stalled, whatever the moment Koncierge looks.
// Started between two commits it has seen no advance, then one: unknown, and nothing is said; after two
// the window is 20 minutes and every partition advanced a minute ago.
func TestACommitEveryTenMinutesIsNeverStalled(t *testing.T) {
	c := newCoordRig(t, true)
	c.run(8*time.Minute, false) // Koncierge started between two commits; the stream began 8 minutes ago
	now := c.clk.Now()
	// The first commits of the partitions are no advance, and neither is the group's.
	c.group(time.Time{}, time.Time{})
	if a := c.coll.Live().Activity["app"]; a.State != diag.ActivityUnknown || len(a.Stalled) != 0 {
		t.Fatalf("no advance seen: %+v", a)
	}
	// One advance, 2 minutes ago, 7 minutes after the start of the stream: still unknown.
	c.group(now.Add(-2*time.Minute), time.Time{}, advOf(0, now.Add(-2*time.Minute)), advOf(1, now.Add(-2*time.Minute)))
	if a := c.coll.Live().Activity["app"]; a.State != diag.ActivityUnknown || len(a.Stalled) != 0 {
		t.Fatalf("one advance seen: %+v", a)
	}
	// Ten minutes later a second one: active, window of 20 minutes, partitions moved a minute ago.
	c.run(8*time.Minute, false)
	now = c.clk.Now()
	c.group(now.Add(-time.Minute), now.Add(-11*time.Minute), advOf(0, now.Add(-time.Minute)), advOf(1, now.Add(-time.Minute)))
	a := c.coll.Live().Activity["app"]
	if a.State != diag.ActivityActive || a.Window != (20*time.Minute).Milliseconds() || len(a.Stalled) != 0 {
		t.Fatalf("every 10 minutes: %+v", a)
	}
	// Nine minutes after the last commit, still inside the window.
	c.run(8*time.Minute, false)
	if a := c.coll.Live().Activity["app"]; a.State != diag.ActivityActive || len(a.Stalled) != 0 {
		t.Fatalf("between two commits: %+v", a)
	}
}

// A reset made by Koncierge is no advance: its advances are forgotten, so is the date of those of the
// partitions, and what is watched begins at the write, not at the start of the stream.
func TestAfterAResetByKonciergeNothingIsStalledBeforeTwoAdvances(t *testing.T) {
	c := newCoordRig(t, true)
	c.run(30*time.Minute, false) // the stream has been live for half an hour
	now := c.clk.Now()
	c.coll.ForgetAdvances([]string{"app"})
	if len(c.fs.cleared) != 1 || c.fs.cleared[0] != "app" {
		t.Fatalf("the stream was not told: %v", c.fs.cleared)
	}
	// The stream forgot: no advance, and watched from the write.
	c.fs.mu.Lock()
	c.fs.groups["app"] = offsetstream.GroupInfo{Name: "app", Partitions: 3, CommitsTotal: 100, AdvancesSince: now}
	c.fs.advances["app"] = nil
	c.fs.mu.Unlock()
	c.run(8*time.Minute, false)
	if a := c.coll.Live().Activity["app"]; a.State != diag.ActivityUnknown || len(a.Stalled) != 0 {
		t.Fatalf("after the reset: %+v", a)
	}
	// Two advances since, on the partition 0 only: the partition 1 did not move for 8 minutes, which is
	// less than the 20 minutes of the window that this consumer's rhythm gives: not stalled, though the
	// stream has not seen it move for half an hour.
	now = c.clk.Now()
	c.fs.mu.Lock()
	c.fs.groups["app"] = offsetstream.GroupInfo{Name: "app", Partitions: 3, CommitsTotal: 100, AdvancesSince: now.Add(-8 * time.Minute),
		LastAdvance: now.Add(-time.Minute), PrevAdvance: now.Add(-11 * time.Minute)}
	c.fs.advances["app"] = []offsetstream.PartitionAdvance{advOf(0, now.Add(-time.Minute))}
	c.fs.mu.Unlock()
	if a := c.coll.Live().Activity["app"]; len(a.Stalled) != 0 {
		t.Fatalf("watched for 8 minutes only: %+v", a.Stalled)
	}
	// Once the window has gone by it is told, since the write and not since the stream began.
	c.run(14*time.Minute, false)
	now = c.clk.Now()
	c.fs.mu.Lock()
	c.fs.groups["app"] = offsetstream.GroupInfo{Name: "app", Partitions: 3, CommitsTotal: 100, AdvancesSince: now.Add(-22 * time.Minute),
		LastAdvance: now.Add(-time.Minute), PrevAdvance: now.Add(-11 * time.Minute)}
	c.fs.advances["app"] = []offsetstream.PartitionAdvance{advOf(0, now.Add(-time.Minute))}
	c.fs.mu.Unlock()
	a := c.coll.Live().Activity["app"]
	if got := stalledParts(a); !slices.Equal(got, []int32{1}) || !a.Stalled[0].NoCommit || a.Stalled[0].Since != now.Add(-22*time.Minute).UnixMilli() {
		t.Fatalf("watched for 22 minutes: %+v", a.Stalled)
	}
}

// Without the stream, a coordinated group is judged on the topic, on the topics that it is assigned.
func TestACoordinatedGroupIsJudgedOnItsAssignedTopicsOnTheCaptures(t *testing.T) {
	c := newCoordRig(t, false)
	c.src.ordersToo, c.src.frozenOrders = true, true
	c.coll.CollectTopology(c.ctx)
	c.run(10*time.Minute, true) // clickstream moves, orders and payments do not
	a, ok := c.coll.Live().Activity["app"]
	if !ok || a.Source != diag.SourceCaptures || a.State != diag.ActivityActive {
		t.Fatalf("app: %+v (%v)", a, ok)
	}
	if len(a.Stalled) != 1 || a.Stalled[0].Topic != "orders" || a.Stalled[0].Partition != nil {
		t.Fatalf("stalled: %+v, want the topic orders alone (payments is not assigned)", a.Stalled)
	}
}
