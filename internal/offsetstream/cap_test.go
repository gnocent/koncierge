package offsetstream

import (
	"fmt"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"

	"koncierge/internal/clock"
)

// secondOfCommits makes the commits of one second: n commits on 50 groups, 4 partitions each.
func secondOfCommits(n int, at time.Time) []*kgo.Record {
	recs := make([]*kgo.Record, n)
	for i := range recs {
		recs[i] = commitRecord(fmt.Sprintf("g%02d", i%50), "orders", int32(i/50%4), int64(i), at, 3)
	}
	return recs
}

// play makes the stream read perSecond commits a second for seconds seconds, the clock moving one
// second at a time, each commit dated with the second it is read in.
func play(st *state, clk *clock.Manual, perSecond, seconds int) {
	recs := secondOfCommits(perSecond, clk.Now())
	for range seconds {
		clk.Advance(time.Second)
		for _, r := range recs {
			r.Timestamp = clk.Now()
		}
		st.apply(0, recs, int64(len(recs)), clk.Now())
	}
	st.settle(clk.Now().UnixMilli())
}

func statusOf(st *state, now time.Time) Status {
	st.mu.RLock()
	defer st.mu.RUnlock()
	return st.status(now)
}

// The ceiling is a rate and a test is not a minute of a real fleet: under the race detector the
// ceiling is brought down and the rates with it, in the same proportions. over is a rate that
// goes above the ceiling and under one that goes well below it.
func ceiling(t *testing.T) (over, under int) {
	if raceEnabled {
		set(t, &maxCommitsPerSecond, 1_000)
		return 1_250, 250
	}
	return 25_000, 5_000
}

// Above the ceiling over a minute the offsets are dropped, the memory with them, and no commit is
// held any more; the commits are still counted, by group too (what the 30 s counts and the rate
// read), and the metadata of the groups is still read.
func TestAboveTheCeilingOverAMinuteTheOffsetsAreDroppedAndTheCommitsStillCounted(t *testing.T) {
	over, _ := ceiling(t)
	st, clk := newTestState()
	play(st, clk, over, 20)
	if s := statusOf(st, clk.Now()); s.Capped || s.Partitions == 0 {
		t.Fatalf("20 s above the ceiling is not a minute: %+v", s)
	}
	play(st, clk, over, 40)
	s := statusOf(st, clk.Now())
	if !s.Capped || !s.CappedAt.After(t0) || s.CappedAt.After(clk.Now()) {
		t.Fatalf("not capped after a minute above the ceiling: %+v", s)
	}
	if s.Partitions != 0 {
		t.Errorf("the offsets are kept: %+v", s)
	}
	if _, ok := st.commitsOf("g00"); ok {
		t.Error("the offsets of a group are served while capped")
	}
	if want := uint64(over * 60); s.Commits != want {
		t.Errorf("commits counted %d, want %d", s.Commits, want)
	}
	gi := groupOf(t, st, "g00", clk.Now())
	var minutes uint32
	for _, n := range gi.PerMinute {
		minutes += n
	}
	if gi.Partitions != 0 || gi.CommitsTotal != uint64(over*60/50) || uint64(minutes) != gi.CommitsTotal {
		t.Errorf("the count of the group: %+v", gi)
	}
	// still capped: the commits that come are counted and not held; a rebalance is still read
	st.feed(clk.Now(), commitRecord("late", "orders", 0, 5, clk.Now(), 3),
		groupRecord("g00", 7, clk.Now(), 3, testMember{id: "m1", topic: "orders", partitions: []int32{0}}))
	if s = statusOf(st, clk.Now()); s.Partitions != 0 || s.Commits != uint64(over*60+1) {
		t.Errorf("after one more commit: %+v", s)
	}
	if gi = groupOf(t, st, "g00", clk.Now()); !gi.FromStream || gi.Generation != 7 {
		t.Errorf("the metadata is no longer read: %+v", gi)
	}
	if gi = groupOf(t, st, "late", clk.Now()); gi.CommitsTotal != 1 {
		t.Errorf("a group that commits for the first time while capped is counted: %+v", gi)
	}
}

// A rate that is the ceiling and not above it is no reason to give up the offsets.
func TestAtTheCeilingTheOffsetsAreKept(t *testing.T) {
	ceiling(t)
	st, clk := newTestState()
	play(st, clk, maxCommitsPerSecond, 70)
	if s := statusOf(st, clk.Now()); s.Capped || s.Partitions == 0 {
		t.Errorf("capped at the ceiling: %+v", s)
	}
}

// When the last minute (the mean of the last 60 s) has stayed under the ceiling for a whole
// minute, the following starts again as it does when the stream starts: nothing is held, the offsets are rebuilt by the commits that come,
// .
func TestUnderTheCeilingOverAMinuteTheOffsetsAreFollowedAgain(t *testing.T) {
	over, under := ceiling(t)
	st, clk := newTestState()
	play(st, clk, over, 60)
	if !statusOf(st, clk.Now()).Capped {
		t.Fatal("not capped")
	}
	play(st, clk, under, 10)
	if s := statusOf(st, clk.Now()); !s.Capped {
		t.Fatalf("the last minute still holds too much of what was above the ceiling: %+v", s)
	}
	play(st, clk, under, 50)
	if s := statusOf(st, clk.Now()); !s.Capped {
		t.Fatalf("the last minute went under the ceiling less than a minute ago: %+v", s)
	}
	before := statusOf(st, clk.Now()).Commits
	play(st, clk, under, 30)
	s := statusOf(st, clk.Now())
	if s.Capped || !s.CappedAt.IsZero() {
		t.Fatalf("still capped after a minute under the ceiling: %+v", s)
	}
	if want := before + uint64(under*30); s.Commits != want {
		t.Errorf("commits %d, want %d: every commit is counted, capped or not", s.Commits, want)
	}
	// it started again: what was read while capped is not there, what is committed now is
	if s.Partitions == 0 {
		t.Fatalf("the offsets are not rebuilt: %+v", s)
	}
	if got := commitsOf(t, st, "g00"); len(got) != 4 {
		t.Errorf("g00 holds %d offsets, 4 committed since the restart", len(got))
	}
}

// The cap is lifted by the clock alone: a stream that reads nothing is under the ceiling.
func TestTheCapIsLiftedByTheClockWhenNothingIsRead(t *testing.T) {
	over, _ := ceiling(t)
	st, clk := newTestState()
	play(st, clk, over, 60)
	if !statusOf(st, clk.Now()).Capped {
		t.Fatal("not capped")
	}
	clk.Advance(61 * time.Second)
	st.settle(clk.Now().UnixMilli())
	if s := statusOf(st, clk.Now()); s.Capped || s.Partitions != 0 {
		t.Errorf("after a silent minute: %+v", s)
	}
}

// A stream that goes back above the ceiling gives up the offsets again, and holds the date of the new
// cap, not the one of the first.
func TestAStreamCappedAgainHoldsTheDateOfTheNewCap(t *testing.T) {
	over, under := ceiling(t)
	st, clk := newTestState()
	play(st, clk, over, 60)
	first := statusOf(st, clk.Now()).CappedAt
	play(st, clk, under, 120)
	if statusOf(st, clk.Now()).Capped {
		t.Fatal("still capped")
	}
	play(st, clk, over, 60)
	s := statusOf(st, clk.Now())
	if !s.Capped || !s.CappedAt.After(first) || s.Partitions != 0 {
		t.Errorf("capped again: %+v (first %v)", s, first)
	}
}

// The status of a stream, as the caller reads it, settles the cap with the clock of the stream.
func TestTheStatusOfTheStreamSettlesTheCap(t *testing.T) {
	over, _ := ceiling(t)
	f := newFakeCluster(t)
	clk := clock.NewManual(time.Now())
	s := f.start(Options{Clock: clk})
	ready(t, s)
	recs := secondOfCommits(over, clk.Now())
	for range 60 {
		clk.Advance(time.Second)
		for _, r := range recs {
			r.Timestamp = clk.Now()
		}
		s.st.apply(0, recs, int64(len(recs)), clk.Now())
	}
	if st := s.Status(); !st.Capped {
		t.Fatalf("not capped: %+v", st)
	}
	clk.Advance(2 * time.Minute)
	if st := s.Status(); st.Capped {
		t.Errorf("a quiet stream stays capped: %+v", st)
	}
}

// The ceiling is a rate of commits, and a commit is dated by its record: a stream that catches up
// after the coordinator was away reads in a few seconds what was written over two minutes at a rate
// that never went above the ceiling, and the cap is no answer to that. Only the commits of the last
// minute count, each in the second it was written.
func TestACatchUpOfCommitsAlwaysUnderTheCeilingDoesNotCapTheStream(t *testing.T) {
	over, _ := ceiling(t)
	real := over * 12 / 25 // 12 000 a second, 600 under the race detector
	st, clk := newTestState()
	clk.Advance(5 * time.Minute)
	from := clk.Now().Add(-2 * time.Minute)
	// 24 seconds of what was written are read in each second of the clock.
	for step := range 5 {
		clk.Advance(time.Second)
		var recs []*kgo.Record
		for sec := step * 24; sec < (step+1)*24; sec++ {
			recs = append(recs, secondOfCommits(real, from.Add(time.Duration(sec)*time.Second))...)
		}
		st.apply(0, recs, int64(len(recs)), clk.Now())
	}
	st.settle(clk.Now().UnixMilli())
	s := statusOf(st, clk.Now())
	if s.Capped {
		t.Fatalf("capped by a catch-up of commits that were never above the ceiling: %+v", s)
	}
	if want := uint64(real * 120); s.Commits != want {
		t.Errorf("commits counted %d, want %d", s.Commits, want)
	}
}

// A commit dated in the future counts now, and one older than the last minute does not count.
func TestACommitIsDatedByItsRecordWithinTheLastMinute(t *testing.T) {
	var r rate
	now := t0.UnixMilli()
	r.add(now+30_000, now) // ahead: now
	r.add(now-59_000, now)
	r.add(now-61_000, now) // out of the window
	r.add(now-120_000, now)
	if r.sum != 2 {
		t.Errorf("%d commits in the window, want 2", r.sum)
	}
	r.advance(now + 2_000) // the one of 59 s ago is 61 s old
	if r.sum != 1 {
		t.Errorf("%d commits 2 s later, want 1 (the one that was dated now)", r.sum)
	}
}

// When the stream follows the offsets again after a cap, it says since when its partitions are right:
// the end of the cap, not the start of the stream.
func TestTheStatusSaysSinceWhenTheOffsetsAreFollowedAfterACap(t *testing.T) {
	over, under := ceiling(t)
	st, clk := newTestState()
	if s := statusOf(st, clk.Now()); !s.UncappedAt.IsZero() {
		t.Errorf("a stream never capped: %+v", s)
	}
	play(st, clk, over, 60)
	capped := statusOf(st, clk.Now())
	if !capped.Capped || !capped.UncappedAt.IsZero() {
		t.Fatalf("capped: %+v", capped)
	}
	play(st, clk, under, 120)
	s := statusOf(st, clk.Now())
	if s.Capped || !s.UncappedAt.After(capped.CappedAt) || s.UncappedAt.After(clk.Now()) {
		t.Fatalf("followed again: %+v", s)
	}
	// Capped again: the date of the last end stays until the next one.
	again := s.UncappedAt
	play(st, clk, over, 60)
	if s = statusOf(st, clk.Now()); !s.Capped || !s.UncappedAt.Equal(again) {
		t.Errorf("capped again: %+v (last end %v)", s, again)
	}
}
