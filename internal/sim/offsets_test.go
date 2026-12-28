package sim

import (
	"slices"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/offsetstream"
)

func offsetsRig(t *testing.T) (*Cluster, *clock.Manual, *OffsetStream) {
	t.Helper()
	clk := clock.NewManual(agentStart)
	c, err := New("small", clk)
	if err != nil {
		t.Fatal(err)
	}
	return c, clk, c.OffsetStream()
}

// A change of the members of a group is a rebalance of the stream, at the date it was made, with who
// came and who went.
func TestAChangeOfMembersIsARebalanceOfTheStream(t *testing.T) {
	c, clk, s := offsetsRig(t)
	if got := s.RebalancesSince(0); len(got) != 0 {
		t.Fatalf("rebalances before anything: %+v", got)
	}
	before := slices.Clone(c.byGroup["billing"].memberIDs)
	clk.Advance(90 * time.Second)
	at := clk.Now()
	if err := c.SetGroupMembers("billing", 3); err != nil {
		t.Fatal(err)
	}
	got := s.RebalancesSince(0)
	if len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	r := got[0]
	if r.Group != "billing" || !r.At.Equal(at) || r.Generation != 2 || r.PreviousGeneration != 1 || r.Members != 3 || len(r.Joined) != 3 || len(r.Left) != 2 ||
		r.Duration <= 0 || r.Seq != 1 || r.Baseline {
		t.Errorf("rebalance: %+v", r)
	}
	if !slices.ContainsFunc(r.Left, func(m offsetstream.Member) bool { return m.ID == before[0] }) {
		t.Errorf("left %+v, were %v", r.Left, before)
	}
	if again := s.RebalancesSince(r.Seq); len(again) != 0 {
		t.Errorf("taken twice: %+v", again)
	}
	gi, ok := s.Group("billing")
	if !ok || gi.Generation != 2 || len(gi.Members) != 3 || len(gi.Rebalances) != 1 || !gi.FromStream {
		t.Errorf("group: %+v", gi)
	}
}

// The simulated list of a group keeps the rebalances of an hour, as the real stream does.
func TestTheRebalancesOfAnHourAreAllCounted(t *testing.T) {
	c, clk, s := offsetsRig(t)
	// a member leaves and comes back every 2 minutes: 2 rebalances each time
	if err := c.SetRebalanceLoop("billing", 2*time.Minute); err != nil {
		t.Fatal(err)
	}
	clk.Advance(time.Hour + time.Minute)
	gi, ok := s.Group("billing")
	if !ok {
		t.Fatal("no group")
	}
	cut := clk.Now().Add(-time.Hour)
	n := 0
	for _, r := range gi.Rebalances {
		if !r.At.Before(cut) {
			n++
		}
	}
	if n < 55 {
		t.Errorf("%d rebalances of the last hour in the list of %d, want about 60", n, len(gi.Rebalances))
	}
}

// A group that stops leaves and a group that starts again joins; the stopped one commits no more.
func TestAGroupThatStopsAndStartsRebalances(t *testing.T) {
	c, clk, s := offsetsRig(t)
	if _, ok := s.Group("analytics"); ok {
		t.Error("a stopped group has no record in the stream")
	}
	clk.Advance(10 * time.Minute)
	if err := c.SetGroupBehaviour("analytics", CaughtUp); err != nil {
		t.Fatal(err)
	}
	got := s.RebalancesSince(0)
	if len(got) != 1 || got[0].Group != "analytics" || len(got[0].Joined) == 0 || len(got[0].Left) != 0 {
		t.Fatalf("starting: %+v", got)
	}
	clk.Advance(5 * time.Minute)
	if err := c.SetGroupBehaviour("analytics", Stopped); err != nil {
		t.Fatal(err)
	}
	got = s.RebalancesSince(1)
	if len(got) != 1 || len(got[0].Left) == 0 || len(got[0].Joined) != 0 || got[0].Members != 0 {
		t.Fatalf("stopping: %+v", got)
	}
	stoppedAt := clk.Now()
	clk.Advance(10 * time.Minute)
	gi, _ := s.Group("analytics")
	if !gi.LastCommit.Equal(stoppedAt.Truncate(commitPeriod)) {
		t.Errorf("last commit %v, it stopped at %v", gi.LastCommit, stoppedAt)
	}
}

// The commits are counted by minute from when the stream began, a round of commits to each partition
// every few seconds, and the last of each partition is dated at the last round.
func TestTheStreamCountsTheCommitsOfAGroupByMinute(t *testing.T) {
	c, clk, s := offsetsRig(t)
	if gi, _ := s.Group("billing"); gi.CommitsTotal != 0 {
		t.Fatalf("commits at the very start: %+v", gi)
	}
	clk.Advance(3*time.Minute + 12*time.Second)
	gi, ok := s.Group("billing")
	if !ok {
		t.Fatal("no billing")
	}
	partitions := uint32(len(c.byName["orders"].parts))
	perMinute := partitions * uint32(time.Minute/commitPeriod)
	n := len(gi.PerMinute)
	// The three whole minutes since 12:00:00, and the 12 s of the one under way: three rounds, at :00, :05 and :10.
	if n != streamWindow || gi.PerMinute[n-5] != 0 || gi.PerMinute[n-4] != perMinute || gi.PerMinute[n-3] != perMinute || gi.PerMinute[n-2] != perMinute || gi.PerMinute[n-1] != 3*partitions {
		t.Errorf("per minute %v, want %d for the whole ones and %d for the one under way", gi.PerMinute, perMinute, 3*partitions)
	}
	if want := uint64(3*perMinute + 3*partitions); gi.CommitsTotal != want {
		t.Errorf("total %d, want %d", gi.CommitsTotal, want)
	}
	if want := clk.Now().Truncate(commitPeriod); !gi.LastCommit.Equal(want) || gi.Partitions != int(partitions) {
		t.Errorf("last commit %v (want %v), partitions %d", gi.LastCommit, want, gi.Partitions)
	}
	commits, ok := s.Commits("billing")
	if !ok || len(commits) != int(partitions) {
		t.Fatalf("commits: %v %+v", ok, commits)
	}
	for i, pc := range commits {
		if pc.Topic != "orders" || pc.Partition != int32(i) || !pc.At.Equal(gi.LastCommit) || pc.Offset <= 0 {
			t.Errorf("commit %d: %+v", i, pc)
		}
	}
	if _, ok := s.Commits("analytics"); ok {
		t.Error("a stopped group commits nothing")
	}
	if st := s.Status(); st.State != offsetstream.Live || st.Groups != 3 || !st.StartedAt.Equal(agentStart) {
		t.Errorf("status: %+v", st)
	}
}

// A group that commits at its own pace is counted at that pace.
func TestAGroupThatCommitsLessOftenIsCountedLess(t *testing.T) {
	clk := clock.NewManual(agentStart)
	c := NewSpec(Spec{Seed: 1, Topics: []TopicSpec{{Name: "t", Partitions: 4, RF: 3, RateMsgsPerSec: 10}},
		Groups: []GroupSpec{{Name: "slow", Topics: []string{"t"}, CommitEvery: time.Minute}}}, clk)
	s := c.OffsetStream()
	clk.Advance(5*time.Minute + time.Second)
	gi, _ := s.Group("slow")
	n := len(gi.PerMinute)
	if gi.PerMinute[n-2] != 4 || gi.CommitsTotal != 6*4 {
		t.Errorf("per minute %v total %d: a round of 4 commits a minute, the first one at the start", gi.PerMinute, gi.CommitsTotal)
	}
}

// The count of commits of the stream grows by the same amount in every slice of 30 s, whatever the date it
// is taken at, a round of commits to each partition every few seconds: the series of the commits of a group
// (counted by slice of 30 s from this total) is the same on a simulated cluster as on a real one. A group that
// is stopped adds nothing, and one that starts again adds from that date.
func TestTheStreamCountsTheSameInEverySliceOf30Seconds(t *testing.T) {
	c, clk, s := offsetsRig(t)
	total := func(name string) uint64 {
		gi, _ := s.Group(name)
		return gi.CommitsTotal
	}
	perSlice := uint64(len(c.byName["orders"].parts)) * uint64(30*time.Second/commitPeriod)
	clk.Advance(7 * time.Second) // not on a round
	for k := range 6 {
		before := total("billing")
		clk.Advance(30 * time.Second)
		if got := total("billing") - before; got != perSlice {
			t.Errorf("slice %d: %d commits, want %d", k, got, perSlice)
		}
	}
	if got := total("analytics"); got != 0 {
		t.Errorf("a group that is stopped from the start committed %d", got)
	}
	if err := c.SetGroupBehaviour("analytics", CaughtUp); err != nil {
		t.Fatal(err)
	}
	before := total("analytics")
	clk.Advance(30 * time.Second)
	if got := total("analytics") - before; got != perSlice {
		t.Errorf("a group that started again: %d commits in a slice, want %d", got, perSlice)
	}
}
