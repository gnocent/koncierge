package collector

import (
	"fmt"
	"testing"
)

// G7: in the window of a start the gap_max of a name does not move (the writes may lag); after it, it does.
func TestClientsGapMaxFrozenInTheWindow(t *testing.T) {
	t0 := int64(1_800_000_000_000)
	tr := NewClientTracker(t0) // window of 2 h
	tr.Observe(t0, read("g", "a-1", "b-1"))
	tr.Observe(t0+20*60*1000, read("g", "a-1"))
	tr.Observe(t0+30*60*1000, read("g", "a-1", "b-1"))
	if got := tr.groups["g"].rows["b-1"].GapMaxMs; got != 0 {
		t.Errorf("gap_max moved in the window: %d", got)
	}
	late := t0 + tr.window + hMs
	tr.Observe(late, read("g", "a-1"))
	tr.Observe(late+hMs, read("g", "a-1", "b-1"))
	if got := tr.groups["g"].rows["b-1"].GapMaxMs; got == 0 {
		t.Error("gap_max did not move after the window")
	}
}

// W1: a change read one reading after the previous one is bounded by it; after a longer gap, and for a first reading, it is not.
func TestClientsDeltaSaysOneReading(t *testing.T) {
	t0 := int64(1_800_000_000_000)
	tr := NewClientTracker(t0)
	tr.muteAfter = 10 * 60 * 1000
	tr.Observe(t0, read("g", "a-1"))
	tr.groups["g"].since.JudgedMs -= 2 * 24 * hMs // primed: a new name is said
	tr.groups["g"].since.FirstMs -= 2 * 24 * hMs
	step := tr.muteAfter
	d := tr.Observe(t0+step, read("g", "a-1", "b-1"))
	if len(d) != 1 || !d[0].OneReading {
		t.Fatalf("one reading apart: %+v", d)
	}
	d = tr.Observe(t0+step+step+1000, read("g", "a-1", "b-1", "c-1"))
	if len(d) != 1 || d[0].OneReading {
		t.Fatalf("a longer gap: %+v", d)
	}
	tr2 := NewClientTracker(t0)
	tr2.muteAfter = tr.muteAfter
	if d := tr2.Observe(t0, read("h", "a-1")); len(d) != 0 {
		t.Fatalf("first reading says nothing: %+v", d)
	}
}

// G19: past 500 names the oldest last sights go in one pass, the newcomer stays, the follow says when; same for the addresses.
func TestClientsEvictsTheOldestInOnePass(t *testing.T) {
	t0 := int64(1_800_000_000_000)
	tr := NewClientTracker(t0)
	var names []string
	for i := 0; i < 520; i++ {
		names = append(names, fmt.Sprintf("a-%03d", i))
	}
	tr.Observe(t0, read("g", names[:500]...))
	tr.Observe(t0+1000, read("g", names[10:]...))
	rows := tr.groups["g"].rows
	if len(rows) != 500 {
		t.Fatalf("%d names", len(rows))
	}
	for _, n := range names[:20] { // the 10 of the first reading not seen again, then the 10 oldest first sights of those seen again
		if rows[n] != nil {
			t.Errorf("%s stayed", n)
		}
	}
	if rows["a-519"] == nil || tr.groups["g"].since.EvictedMs != t0+1000 {
		t.Errorf("newcomer or eviction date wrong: %+v", tr.groups["g"].since)
	}
}
