package offsetstream

import (
	"testing"
	"time"
)

func rewindsOf(st *state, seq uint64) []Rewind { return st.rewindsSince(seq) }

// A commit below the offset held for the partition is a rewind, with the two offsets and its date.
// The same offset again, a move forward and the partitions that did not go back are none.
func TestACommitBelowTheHeldOffsetIsARewind(t *testing.T) {
	st, _ := newTestState()
	st.positioned = true
	at := func(d time.Duration) time.Time { return t0.Add(d) }
	st.feed(at(0), commitRecord("g", "t", 0, 1000, at(0), 1), commitRecord("g", "t", 1, 1000, at(0), 1))
	st.feed(at(time.Minute), commitRecord("g", "t", 0, 1000, at(time.Minute), 1), commitRecord("g", "t", 1, 1200, at(time.Minute), 1))
	if got := rewindsOf(st, 0); len(got) != 0 {
		t.Fatalf("no commit went back: %+v", got)
	}
	st.feed(at(2*time.Minute), commitRecord("g", "t", 0, 40, at(2*time.Minute), 1))
	got := rewindsOf(st, 0)
	if len(got) != 1 {
		t.Fatalf("rewinds: %+v", got)
	}
	r := got[0]
	if r.Seq != 1 || r.Group != "g" || r.Topic != "t" || r.Partition != 0 || r.Old != 1000 || r.New != 40 || !r.At.Equal(at(2*time.Minute)) {
		t.Errorf("rewind: %+v", r)
	}
	// The next commit is compared with the new offset: a consumer that reads on is no rewind.
	st.feed(at(3*time.Minute), commitRecord("g", "t", 0, 80, at(3*time.Minute), 1))
	if got := rewindsOf(st, 0); len(got) != 1 {
		t.Errorf("a move forward after the rewind: %+v", got)
	}
	// One after another they are in the order read, and the caller asks for what follows.
	st.feed(at(4*time.Minute), commitRecord("g", "t", 1, 5, at(4*time.Minute), 1))
	if got := rewindsOf(st, 1); len(got) != 1 || got[0].Seq != 2 || got[0].Partition != 1 || got[0].Old != 1200 {
		t.Errorf("after the first: %+v", got)
	}
}

// Nothing held, nothing to be below: the first commit of a partition, one that follows its tombstone
// (the topic was deleted, the position expired) and one read before the stream is positioned (the
// start) are no rewind.
func TestNothingIsARewindWhenNothingWasHeldOrTheStreamIsStarting(t *testing.T) {
	st, _ := newTestState()
	at := func(d time.Duration) time.Time { return t0.Add(d) }
	// Starting: the stream is not positioned.
	st.feed(at(0), commitRecord("g", "t", 0, 1000, at(0), 1))
	st.feed(at(time.Second), commitRecord("g", "t", 0, 10, at(time.Second), 1))
	if got := rewindsOf(st, 0); len(got) != 0 {
		t.Fatalf("while the stream starts: %+v", got)
	}
	st.positioned = true
	// A first commit, under whatever another source knew.
	st.feed(at(time.Minute), commitRecord("g", "other", 0, 3, at(time.Minute), 1))
	// The position removed, then committed again lower.
	st.feed(at(2*time.Minute), commitRecord("g", "t", 0, -1, at(2*time.Minute), 1), commitRecord("g", "t", 0, 5, at(2*time.Minute), 1))
	if got := rewindsOf(st, 0); len(got) != 0 {
		t.Fatalf("a first commit is none: %+v", got)
	}
}

// What is kept is bounded: the oldest go first, the order of the others stays.
func TestTheRewindsKeptAreBounded(t *testing.T) {
	set(t, &maxRewinds, 3)
	st, _ := newTestState()
	st.positioned = true
	at := func(d time.Duration) time.Time { return t0.Add(d) }
	for p := range int32(5) {
		st.feed(at(0), commitRecord("g", "t", p, 100, at(0), 1))
	}
	for p := range int32(5) {
		st.feed(at(time.Minute), commitRecord("g", "t", p, 1, at(time.Minute), 1))
	}
	got := rewindsOf(st, 0)
	if len(got) != 3 || got[0].Seq != 3 || got[2].Seq != 5 || got[0].Partition != 2 {
		t.Fatalf("kept: %+v", got)
	}
}
