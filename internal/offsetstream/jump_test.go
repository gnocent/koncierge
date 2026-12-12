package offsetstream

import (
	"math"
	"testing"
	"time"
)

// The jump of the last advance of each held partition and the time since the commit before it are summed by group,
// by each commit: the window of reprocessing and the cadence of the group.
func TestTheJumpAndTheGapAreSummedByCommit(t *testing.T) {
	st, _ := newTestState()
	at := func(d time.Duration) time.Time { return t0.Add(d) }
	sums := func() (uint64, int64) {
		j, e, ok := st.reprocessOf("jump-app")
		if !ok {
			t.Fatal("group not held")
		}
		return j, e
	}
	st.feed(at(0), commitRecord("jump-app", "t", 0, 100, at(0), 1), commitRecord("jump-app", "t", 1, 200, at(0), 1))
	if j, e := sums(); j != 0 || e != 0 {
		t.Fatalf("first commits: %d %d", j, e)
	}
	st.feed(at(4*time.Minute), commitRecord("jump-app", "t", 0, 160, at(4*time.Minute), 1))
	if j, e := sums(); j != 60 || e != (4*time.Minute).Milliseconds() {
		t.Fatalf("one advance: %d %d", j, e)
	}
	st.feed(at(5*time.Minute), commitRecord("jump-app", "t", 1, 230, at(5*time.Minute), 1))
	if j, e := sums(); j != 90 || e != (4*time.Minute+5*time.Minute).Milliseconds()/2 {
		t.Fatalf("two partitions: %d %d", j, e)
	}
	// The same offset zeroes the jump of its partition (nothing to read again); a rewind moves nothing.
	st.feed(at(6*time.Minute), commitRecord("jump-app", "t", 0, 160, at(6*time.Minute), 1), commitRecord("jump-app", "t", 1, 10, at(6*time.Minute), 1))
	if j, _ := sums(); j != 30 {
		t.Fatalf("no advance: %d", j)
	}
	// A later advance replaces the jump of its partition, it does not add to it.
	st.feed(at(10*time.Minute), commitRecord("jump-app", "t", 0, 170, at(10*time.Minute), 1))
	if j, e := sums(); j != 10+30 || e == 0 {
		t.Fatalf("replaced: %d %d", j, e)
	}
	// A tombstone takes its partition out of the sums.
	st.feed(at(11*time.Minute), commitRecord("jump-app", "t", 0, -1, at(11*time.Minute), 1))
	if j, _ := sums(); j != 30 {
		t.Fatalf("tombstone: %d", j)
	}
}

// A commit written by Koncierge is no advance: no jump. The sums go with the advances.
func TestAWrittenCommitMakesNoJumpAndTheSumsGoWithTheAdvances(t *testing.T) {
	st, _ := newTestState()
	at := func(d time.Duration) time.Time { return t0.Add(d) }
	st.feed(at(0), commitRecord("jump-w", "t", 0, 100, at(0), 1))
	st.feed(at(time.Minute), commitRecord("jump-w", "t", 0, 120, at(time.Minute), 1))
	if j, _, _ := st.reprocessOf("jump-w"); j != 20 {
		t.Fatalf("jump: %d", j)
	}
	done := at(time.Hour)
	st.clearAdvances("jump-w", done.UnixMilli())
	if j, e, _ := st.reprocessOf("jump-w"); j != 0 || e != 0 {
		t.Fatalf("forgotten: %d %d", j, e)
	}
	st.feed(done.Add(time.Second), commitRecord("jump-w", "t", 0, 900, done.Add(time.Second), 1)) // the write of Koncierge
	if j, _, _ := st.reprocessOf("jump-w"); j != 0 {
		t.Fatalf("a written commit is no jump: %d", j)
	}
	st.feed(at(2*time.Hour), commitRecord("jump-w", "t", 0, 950, at(2*time.Hour), 1))
}

// The jump and the gap saturate at 4 bytes; the entry stays small.
func TestTheJumpSaturatesAndTheGapToo(t *testing.T) {
	st, _ := newTestState()
	st.feed(t0, commitRecord("jump-s", "t", 0, 0, t0, 1))
	st.feed(t0.Add(time.Hour), commitRecord("jump-s", "t", 0, 1<<40, t0.Add(time.Hour), 1))
	g := st.groups["jump-s"]
	e := g.topics["t"].parts[0]
	if e.jump != math.MaxUint32 || g.jumpSum != math.MaxUint32 {
		t.Fatalf("jump: %d %d", e.jump, g.jumpSum)
	}
	if sat4(-5) != 0 || sat4(int64(math.MaxUint32)+9) != math.MaxUint32 {
		t.Fatal("sat4")
	}
}

// A validation at the same offset says the partition has nothing to read again: its jump falls to 0.
func TestAValidationAtTheSameOffsetZeroesTheJump(t *testing.T) {
	st, _ := newTestState()
	at := func(d time.Duration) time.Time { return t0.Add(d) }
	st.feed(at(0), commitRecord("jump-z", "t", 0, 100, at(0), 1))
	st.feed(at(time.Minute), commitRecord("jump-z", "t", 0, 150, at(time.Minute), 1))
	if j, _, _ := st.reprocessOf("jump-z"); j != 50 {
		t.Fatalf("jump: %d", j)
	}
	st.feed(at(2*time.Minute), commitRecord("jump-z", "t", 0, 150, at(2*time.Minute), 1))
	if j, _, _ := st.reprocessOf("jump-z"); j != 0 {
		t.Fatalf("same offset: %d", j)
	}
}
