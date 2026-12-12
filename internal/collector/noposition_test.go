package collector

import (
	"slices"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/diag"
	"koncierge/internal/sim"
	"koncierge/internal/source"
)

// noPositionRig adds the group "stranded" to the simulator of the rig: members assigned clickstream (written to, 60 msg/s)
// and never a position, and "audit-reader" on audit-log, which nobody writes to.
func noPositionRig(t *testing.T) *rig {
	t.Helper()
	r := newRig(t)
	for _, gs := range []sim.GroupSpec{
		{Name: "stranded", Topics: []string{"clickstream"}, Members: 2, Behaviour: sim.NoPosition},
		{Name: "audit-reader", Topics: []string{"audit-log"}, Members: 1, Behaviour: sim.NoPosition},
	} {
		if err := r.sim.CreateGroup(gs); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

// told lists the groups that group_no_position names, from what the collector says now, as the diagnosis reads it.
func (r *rig) told() []string {
	a := r.coll.Live()
	var out []string
	for _, iss := range diag.Issues(diag.Input{Topology: r.coll.Latest().Topology, Lags: a.Lags, Manual: a.Manual, Activity: a.Activity, NoPosition: a.NoPosition}) {
		if iss.Kind == diag.KindGroupNoPosition {
			for _, it := range iss.Items {
				out = append(out, it.Name)
			}
		}
	}
	return out
}

// Members assigned a topic that is written to and no position on it: nothing is told for the 5 minutes of the grace, the
// problem comes after, with the topic and the date of the first reading that saw it; the group that is silent on a topic
// nobody writes to, and the groups that commit, are not told.
func TestNoPositionIsToldAfterTheGraceOnly(t *testing.T) {
	r := noPositionRig(t)
	r.run(1)
	first := r.clk.Now().Add(-15 * time.Second).UnixMilli() // the first reading was taken before the clock moved
	r.run(18)                                               // 4 min 45 s since the first reading
	if got := r.told(); got != nil {
		t.Fatalf("before the grace: %v", got)
	}
	r.run(2) // 5 min 15 s
	if got := r.told(); !slices.Equal(got, []string{"stranded"}) {
		t.Fatalf("after the grace: %v", got)
	}
	var item diag.Item
	a := r.coll.Live()
	for _, iss := range diag.Issues(diag.Input{Topology: r.coll.Latest().Topology, Lags: a.Lags, NoPosition: a.NoPosition}) {
		if iss.Kind == diag.KindGroupNoPosition {
			item = iss.Items[0]
		}
	}
	if item.Topics == nil || !slices.Equal(*item.Topics, []string{"clickstream"}) || item.Since != first {
		t.Errorf("item: %+v since %d, first reading %d", item, item.Since, first)
	}
	// The silent topic is followed, and never said.
	if p := r.coll.noPos.pairs["audit-reader"]["audit-log"]; p == nil || p.written {
		t.Errorf("the pair of the silent topic: %+v", p)
	}
	r.run(60)
	if got := r.told(); !slices.Equal(got, []string{"stranded"}) {
		t.Errorf("an hour later: %v", got)
	}
}

// A position that appears before the grace ends clears the pair; the group is never told. One that joins late is counted from
// its first reading, not from the start of the cluster, and one that joins and commits is never followed.
func TestNoPositionAPositionBeforeTheGraceClearsTheGroup(t *testing.T) {
	r := noPositionRig(t)
	r.run(12) // three minutes
	if len(r.coll.noPos.pairs["stranded"]) != 1 {
		t.Fatalf("not followed: %+v", r.coll.noPos.pairs)
	}
	if err := r.sim.SetGroupBehaviour("stranded", sim.CaughtUp); err != nil { // its first commit
		t.Fatal(err)
	}
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "newcomer", Topics: []string{"clickstream"}, Members: 2}); err != nil { // joins and commits
		t.Fatal(err)
	}
	r.run(2)
	if len(r.coll.noPos.pairs["stranded"]) != 0 || len(r.coll.noPos.pairs["newcomer"]) != 0 {
		t.Errorf("followed after a commit: %+v", r.coll.noPos.pairs)
	}
	r.run(30)
	if got := r.told(); got != nil {
		t.Errorf("told: %v", got)
	}
	for _, np := range r.coll.Live().NoPosition { // the silent topic of audit-reader is followed, and not said
		if np.Group != "audit-reader" {
			t.Errorf("collector: %+v", np)
		}
	}
}

func TestNoPositionALateGroupIsCountedFromItsFirstReading(t *testing.T) {
	r := newRig(t)
	r.run(24) // six minutes without the group
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "late", Topics: []string{"clickstream"}, Members: 2, Behaviour: sim.NoPosition}); err != nil {
		t.Fatal(err)
	}
	r.run(19)
	if got := r.told(); got != nil {
		t.Fatalf("4 min 45 s after it joined: %v", got)
	}
	r.run(2)
	if got := r.told(); !slices.Equal(got, []string{"late"}) {
		t.Fatalf("after the grace: %v", got)
	}
}

// A restart of Koncierge starts the delay again: nothing is told sooner than it was seen.
func TestNoPositionAfterARestartTheDelayStartsAgain(t *testing.T) {
	r := noPositionRig(t)
	r.run(22)
	if got := r.told(); !slices.Equal(got, []string{"stranded"}) {
		t.Fatalf("before the restart: %v", got)
	}
	r.open() // a new collector on the same cluster
	r.run(19)
	if got := r.told(); got != nil {
		t.Fatalf("4 min 45 s after the restart: %v", got)
	}
	r.run(2)
	if got := r.told(); !slices.Equal(got, []string{"stranded"}) {
		t.Fatalf("after the grace: %v", got)
	}
}

// npRig drives the follower by hand with a manual clock: a group of the consumer protocol, which the readings show
// with members, an assignment, and the end of the log of the topic.
type npRig struct {
	t      *testing.T
	clk    *clock.Manual
	w      noPositionWatch
	end    int64
	assign bool
	state  string
	epoch  int32
	commit bool
	gone   bool
	// incomplete: the list of the groups lacks some; failed: the positions were not read.
	incomplete, failed bool
}

func newNPRig(t *testing.T) *npRig {
	return &npRig{t: t, clk: clock.NewManual(start), end: 1000, assign: true, state: "Stable", epoch: 2}
}

// read takes a reading at the date of the clock, then lets d pass.
func (r *npRig) read(d time.Duration) {
	g := source.Group{Name: "g", Type: "consumer", State: r.state, Epoch: r.epoch, Members: []source.Member{{ID: "m"}}}
	if r.assign {
		g.Members[0].Assigned = map[string][]int32{"t": {0, 1}}
	}
	topo := &source.Topology{At: r.clk.Now().UnixMilli(), GroupsIncomplete: r.incomplete}
	if !r.gone {
		topo.Groups = []source.Group{g}
	}
	s := &source.OffsetsSample{At: topo.At, Commits: map[string]map[string]map[int32]int64{}}
	if r.commit {
		s.Commits["g"] = map[string]map[int32]int64{"t": {0: 5}}
	}
	if r.failed {
		s.Errors = []string{"commits: coordinator not available"}
	}
	r.w.observe(topo, s, r.clk.Now().UnixMilli(), func(string) (int64, bool) { return r.end, true })
	r.clk.Advance(d)
}

func (r *npRig) due() []diag.NoPosition { return r.w.due(r.clk.Now().UnixMilli()) }

// A rebalance, which empties the assignment for a while and changes the epoch, does not start the delay again.
func TestNoPositionARebalanceDoesNotStartTheDelayAgain(t *testing.T) {
	r := newNPRig(t)
	r.read(time.Minute)
	r.end += 50
	r.read(time.Minute)
	r.assign, r.state, r.epoch = false, "Reconciling", 3 // the rebalance: nothing assigned for two readings
	r.read(30 * time.Second)
	r.read(30 * time.Second)
	r.assign, r.state, r.epoch = true, "Stable", 4
	r.read(time.Minute)
	if got := r.due(); got != nil { // 4 minutes after the first reading
		t.Fatalf("before the grace: %+v", got)
	}
	r.read(90 * time.Second) // 5 min 30 s after the first reading, the first reading being at the clock of the start
	got := r.due()
	if len(got) != 1 || got[0].Since != start.UnixMilli() || !got[0].Written || got[0].Topic != "t" {
		t.Fatalf("after the grace: %+v", got)
	}
	// While the assignment is empty the pair is still told, for less than the grace.
	r.assign = false
	r.read(time.Minute)
	if len(r.due()) != 1 {
		t.Errorf("an assignment empty for a minute: %+v", r.due())
	}
}

// Nobody assigned the topic for longer than the grace: the pair is forgotten, and a new assignment starts it again.
func TestNoPositionAnAssignmentLostForLongerThanTheGraceForgetsThePair(t *testing.T) {
	r := newNPRig(t)
	r.read(time.Minute)
	r.end++
	r.read(6 * time.Minute)
	if len(r.due()) != 1 {
		t.Fatalf("not told: %+v", r.due())
	}
	r.assign = false
	r.read(4 * time.Minute) // within the grace
	if len(r.due()) != 1 {
		t.Fatalf("lost for 4 minutes: %+v", r.due())
	}
	r.read(2 * time.Minute) // 6 minutes
	r.read(time.Second)
	if got := r.due(); got != nil {
		t.Fatalf("lost for longer than the grace: %+v", got)
	}
	r.assign = true
	r.read(time.Second)
	if got := r.due(); got != nil || len(r.w.pairs["g"]) != 1 || r.w.pairs["g"]["t"].since != r.clk.Now().Add(-time.Second).UnixMilli() {
		t.Errorf("assigned again: %+v %+v", got, r.w.pairs["g"]["t"])
	}
}

// A position, a group that is gone, and what is not known: the pair goes with the first, the second; the others hold it.
func TestNoPositionForgetsOnAPositionOrAGoneGroupAndHoldsOnWhatIsNotKnown(t *testing.T) {
	r := newNPRig(t)
	r.read(time.Minute)
	r.end++
	r.read(6 * time.Minute)
	if len(r.due()) != 1 {
		t.Fatalf("not told: %+v", r.due())
	}
	r.failed = true // the positions could not be read: nothing is known
	r.commit = true
	r.read(time.Second)
	r.failed, r.commit = false, false
	if len(r.due()) != 1 {
		t.Fatalf("a reading that failed: %+v", r.due())
	}
	r.gone, r.incomplete = true, true // the list of the groups lacks some: it says nothing of this one
	r.read(time.Second)
	if len(r.due()) != 1 {
		t.Fatalf("an incomplete list: %+v", r.due())
	}
	r.gone, r.incomplete = true, false
	r.read(time.Second)
	if len(r.w.pairs) != 0 {
		t.Fatalf("a group that is gone: %+v", r.w.pairs)
	}
	r.gone = false
	r.read(7 * time.Minute)
	r.end++
	r.read(time.Second)
	r.commit = true // its first commit
	r.read(time.Second)
	if len(r.w.pairs) != 0 || r.due() != nil {
		t.Errorf("a position: %+v", r.w.pairs)
	}
}

// A topic whose log does not rise is not said, whatever the time; it is, a grace after the day it rises.
func TestNoPositionAMuteTopicIsNotSaidUntilItRises(t *testing.T) {
	r := newNPRig(t)
	for range 12 {
		r.read(time.Minute)
	}
	got := r.due()
	if len(got) != 1 || got[0].Written {
		t.Fatalf("a topic that is mute: %+v", got)
	}
	r.end += 3
	r.read(time.Second)
	if got = r.due(); got != nil {
		t.Fatalf("a topic that has just risen: %+v", got)
	}
	r.read(noPositionGrace)
	if got = r.due(); len(got) != 1 || !got[0].Written {
		t.Fatalf("a topic that rose, a grace ago: %+v", got)
	}
}

// A consumer that has been on a mute topic for an hour has committed nothing for want of a message: when the first one is
// written the grace starts from the last reading that still saw the log unmoved (the write came after it), not from the
// first one that saw the pair; and a commit before its end clears the pair. What the screen shows as the date of the
// problem stays the first reading.
func TestNoPositionTheGraceStartsAtTheFirstWriteOfAMuteTopic(t *testing.T) {
	// risen brings the follower to the reading that sees the log rise, an hour after the first one; it gives the date
	// of the reading before, the last that saw the log unmoved.
	risen := func() (*npRig, int64) {
		r := newNPRig(t)
		for range 60 {
			r.read(time.Minute)
		}
		if got := r.due(); len(got) != 1 || got[0].Written {
			t.Fatalf("an hour on a mute topic: %+v", got)
		}
		before := r.clk.Now().Add(-time.Minute).UnixMilli()
		r.end++
		r.read(time.Second)
		if p := r.w.pairs["g"]["t"]; p == nil || !p.written || p.writtenAt != before {
			t.Fatalf("the first write: %+v, the last reading before it at %d", p, before)
		}
		return r, before
	}

	r, before := risen()
	if got := r.due(); got != nil {
		t.Fatalf("1 s after the first message: %+v", got)
	}
	r.read(3 * time.Minute) // 4 min 1 s after the last reading that saw the log unmoved, 3 min 1 s after the one that saw it rise
	if got := r.due(); got != nil {
		t.Fatalf("before the grace counted from the first message: %+v", got)
	}
	r.read(time.Minute) // 5 min 1 s
	got := r.due()
	if len(got) != 1 || !got[0].Written || got[0].Topic != "t" || got[0].Since != start.UnixMilli() {
		t.Fatalf("after the grace, no position: %+v (the last reading before the rise was at %d)", got, before)
	}

	r, _ = risen()
	r.read(3 * time.Minute)
	r.commit = true // the first commit, within the grace, and the commits go on
	r.read(time.Second)
	r.read(10 * time.Minute)
	if got := r.due(); got != nil || len(r.w.pairs) != 0 {
		t.Errorf("a commit within the grace: %+v %+v", got, r.w.pairs)
	}
}
