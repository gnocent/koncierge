package offsetstream

import (
	"testing"
	"time"
)

// What says that a group with no member runs is its position moving forward: a first commit, a
// commit that repeats an offset or goes back, and the partitions of one request are no advance,
// or one instant.
func TestAnAdvanceIsAHeldOffsetMovedForwardAtADistinctInstant(t *testing.T) {
	st, _ := newTestState()
	at := func(d time.Duration) time.Time { return t0.Add(d) }
	advances := func() (last, prev time.Time) {
		g := groupOf(t, st, "assign-app", at(time.Hour))
		return g.LastAdvance, g.PrevAdvance
	}
	st.feed(at(0), commitRecord("assign-app", "t", 0, 100, at(0), 1), commitRecord("assign-app", "t", 1, 100, at(0), 1))
	if l, p := advances(); !l.IsZero() || !p.IsZero() {
		t.Fatalf("first commits, nothing to compare with: %v %v", l, p)
	}
	st.feed(at(time.Minute), commitRecord("assign-app", "t", 0, 100, at(time.Minute), 1))
	if l, _ := advances(); !l.IsZero() {
		t.Fatalf("the same offset again is no advance: %v", l)
	}
	st.feed(at(2*time.Minute), commitRecord("assign-app", "t", 0, 50, at(2*time.Minute), 1))
	if l, _ := advances(); !l.IsZero() {
		t.Fatalf("a rewind is no advance: %v", l)
	}
	// A reset forward of two partitions in one request: one instant.
	st.feed(at(3*time.Minute), commitRecord("assign-app", "t", 0, 500, at(3*time.Minute), 1), commitRecord("assign-app", "t", 1, 500, at(3*time.Minute), 1))
	if l, p := advances(); !l.Equal(at(3*time.Minute)) || !p.IsZero() {
		t.Fatalf("a reset is one instant: %v %v", l, p)
	}
	// The consumer runs: a second instant.
	st.feed(at(13*time.Minute), commitRecord("assign-app", "t", 1, 530, at(13*time.Minute), 1))
	if l, p := advances(); !l.Equal(at(13*time.Minute)) || !p.Equal(at(3*time.Minute)) {
		t.Fatalf("two instants: %v %v", l, p)
	}
}

// Positions written by Koncierge (a reset) say nothing of the consumer: its advances are forgotten,
// and the commit of the write, dated by the broker a little before or after, is no advance.
func TestPositionsWrittenByKonciergeAreNoAdvance(t *testing.T) {
	st, _ := newTestState()
	at := func(d time.Duration) time.Time { return t0.Add(d) }
	advances := func() (last, prev, third time.Time) {
		g := groupOf(t, st, "assign-app", at(3*time.Hour))
		return g.LastAdvance, g.PrevAdvance, g.ThirdAdvance
	}
	for i := range 4 { // a consumer that runs: three advances
		st.feed(at(time.Duration(i)*5*time.Second), commitRecord("assign-app", "t", 0, int64(100+10*i), at(time.Duration(i)*5*time.Second), 1))
	}
	if l, p, th := advances(); !l.Equal(at(15*time.Second)) || !p.Equal(at(10*time.Second)) || !th.Equal(at(5*time.Second)) {
		t.Fatalf("three advances: %v %v %v", l, p, th)
	}
	// An hour after it stopped, Koncierge resets forward; the record comes after the call returns.
	done := at(time.Hour)
	st.clearAdvances("assign-app", done.UnixMilli())
	if l, p, th := advances(); !l.IsZero() || !p.IsZero() || !th.IsZero() {
		t.Fatalf("forgotten: %v %v %v", l, p, th)
	}
	st.feed(done.Add(time.Second), commitRecord("assign-app", "t", 0, 900, done.Add(-time.Second), 1)) // the broker clock is a little behind
	st.feed(done.Add(2*time.Second), commitRecord("assign-app", "t", 0, 950, done.Add(3*time.Second), 1))
	if l, _, _ := advances(); !l.IsZero() {
		t.Fatalf("the write is no advance: %v", l)
	}
	// The consumer comes back: two advances after the write are needed.
	st.feed(at(2*time.Hour), commitRecord("assign-app", "t", 0, 960, at(2*time.Hour), 1))
	if l, p, _ := advances(); !l.Equal(at(2*time.Hour)) || !p.IsZero() {
		t.Fatalf("one advance since: %v %v", l, p)
	}
	st.feed(at(2*time.Hour+10*time.Second), commitRecord("assign-app", "t", 0, 970, at(2*time.Hour+10*time.Second), 1))
	if l, p, _ := advances(); !l.Equal(at(2*time.Hour+10*time.Second)) || !p.Equal(at(2*time.Hour)) {
		t.Fatalf("two advances since: %v %v", l, p)
	}
	st.clearAdvances("nobody", done.UnixMilli()) // a group not held: nothing to do
}

// A group deleted and created again is a new group: the tombstone of its metadata ends the advances
// it had, so that the new group is judged on its own commits.
func TestATombstoneOfTheGroupForgetsItsAdvances(t *testing.T) {
	st, _ := newTestState()
	at := func(d time.Duration) time.Time { return t0.Add(d) }
	advances := func() (last, prev, third time.Time) {
		g := groupOf(t, st, "assign-app", at(3*time.Hour))
		return g.LastAdvance, g.PrevAdvance, g.ThirdAdvance
	}
	for i := range 4 {
		st.feed(at(time.Duration(i)*5*time.Second), commitRecord("assign-app", "t", 0, int64(100+10*i), at(time.Duration(i)*5*time.Second), 1))
	}
	if l, p, th := advances(); l.IsZero() || p.IsZero() || th.IsZero() {
		t.Fatalf("three advances: %v %v %v", l, p, th)
	}
	st.feed(at(time.Hour), groupRecord("assign-app", -1, at(time.Hour), 3))
	if l, p, th := advances(); !l.IsZero() || !p.IsZero() || !th.IsZero() {
		t.Fatalf("the group was deleted, its advances are not the new group's: %v %v %v", l, p, th)
	}
}

// Each partition keeps the date of its own last advance, apart from the commit: a consumer that stalled
// on a partition and commits the same offset again is seen to commit, and not to move.
func TestAPartitionKeepsTheDateOfItsLastAdvance(t *testing.T) {
	st, _ := newTestState()
	at := func(d time.Duration) time.Time { return t0.Add(d) }
	adv := func(topic string, p int32) (commit, advance time.Time) {
		t.Helper()
		commits, ok := st.commitsOf("app")
		if !ok {
			t.Fatal("group not held")
		}
		for _, c := range commits {
			if c.Topic == topic && c.Partition == p {
				commit = c.At
			}
		}
		if commit.IsZero() {
			t.Fatalf("no commit of %s/%d", topic, p)
		}
		advances, _ := st.advancesOf("app")
		for _, a := range advances {
			if a.Topic == topic && a.Partition == p {
				advance = a.At
			}
		}
		return
	}
	st.feed(at(0), commitRecord("app", "t", 0, 100, at(0), 1), commitRecord("app", "t", 1, 100, at(0), 1))
	if _, a := adv("t", 0); !a.IsZero() {
		t.Fatalf("a first commit is no advance: %v", a)
	}
	st.feed(at(time.Minute), commitRecord("app", "t", 0, 110, at(time.Minute), 1), commitRecord("app", "t", 1, 100, at(time.Minute), 1))
	if c, a := adv("t", 0); !a.Equal(at(time.Minute)) || !c.Equal(at(time.Minute)) {
		t.Fatalf("partition 0 moved: commit %v advance %v", c, a)
	}
	// Partition 1 commits the same offset again and again: its commit is fresh, its advance is none.
	st.feed(at(2*time.Minute), commitRecord("app", "t", 0, 120, at(2*time.Minute), 1), commitRecord("app", "t", 1, 100, at(2*time.Minute), 1))
	if c, a := adv("t", 1); !a.IsZero() || !c.Equal(at(2*time.Minute)) {
		t.Fatalf("partition 1 repeats: commit %v advance %v", c, a)
	}
	// A rewind is no advance and keeps the date of the last one.
	st.feed(at(3*time.Minute), commitRecord("app", "t", 0, 5, at(3*time.Minute), 1))
	if _, a := adv("t", 0); !a.Equal(at(2 * time.Minute)) {
		t.Fatalf("a rewind keeps the last advance: %v", a)
	}
	// Partition 1 moves, then repeats: it keeps the date of the move.
	st.feed(at(4*time.Minute), commitRecord("app", "t", 1, 130, at(4*time.Minute), 1))
	st.feed(at(5*time.Minute), commitRecord("app", "t", 1, 130, at(5*time.Minute), 1))
	if c, a := adv("t", 1); !a.Equal(at(4*time.Minute)) || !c.Equal(at(5*time.Minute)) {
		t.Fatalf("partition 1: commit %v advance %v", c, a)
	}
}

// Koncierge writing the positions of a group is no advance: the dates of its partitions are forgotten
// with those of the group, the write itself counts for none, and the stream says from when it watches.
func TestPositionsWrittenByKonciergeClearTheAdvanceOfEveryPartition(t *testing.T) {
	st, _ := newTestState()
	at := func(d time.Duration) time.Time { return t0.Add(d) }
	st.feed(at(0), commitRecord("app", "t", 0, 100, at(0), 1))
	st.feed(at(time.Minute), commitRecord("app", "t", 0, 110, at(time.Minute), 1))
	if g := groupOf(t, st, "app", at(time.Hour)); !g.AdvancesSince.IsZero() {
		t.Fatalf("never cleared: %v", g.AdvancesSince)
	}
	done := at(time.Hour)
	st.clearAdvances("app", done.UnixMilli())
	if g := groupOf(t, st, "app", done); !g.AdvancesSince.Equal(done) {
		t.Fatalf("watched since the write: %v", g.AdvancesSince)
	}
	st.feed(done.Add(time.Second), commitRecord("app", "t", 0, 900, done.Add(time.Second), 1)) // the reset
	if advances, ok := st.advancesOf("app"); !ok || len(advances) != 0 {
		t.Fatalf("the reset is no advance: %+v", advances)
	}
	st.feed(at(2*time.Hour), commitRecord("app", "t", 0, 910, at(2*time.Hour), 1))
	if advances, _ := st.advancesOf("app"); len(advances) != 1 || !advances[0].At.Equal(at(2*time.Hour)) {
		t.Fatalf("the consumer comes back: %+v", advances)
	}
}

// A consumer that commits more often than once a second (a commit after each batch, an auto-commit
// of 500 ms) moves its position at distinct instants, one a second at least: the instants are cut
// from the first commit of one, not chased by the last (a bench found a group committing every 500 ms
// at one instant for ever, so judged unknown, never stuck).
func TestCommitsLessThanASecondApartAreSeveralInstants(t *testing.T) {
	st, _ := newTestState()
	at := func(d time.Duration) time.Time { return t0.Add(d) }
	for i := range 20 {
		d := time.Duration(i) * 500 * time.Millisecond
		st.feed(at(d), commitRecord("fast-app", "t", 0, int64(100+10*i), at(d), 1))
	}
	g := groupOf(t, st, "fast-app", at(time.Minute))
	if g.PrevAdvance.IsZero() || g.ThirdAdvance.IsZero() {
		t.Fatalf("twenty commits 500 ms apart are one instant: last %v prev %v third %v", g.LastAdvance, g.PrevAdvance, g.ThirdAdvance)
	}
	if d := g.LastAdvance.Sub(g.PrevAdvance); d > 1500*time.Millisecond {
		t.Errorf("the last two instants are %v apart, want about a second", d)
	}
}
