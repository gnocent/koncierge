package clusters

import (
	"testing"
	"time"

	"koncierge/internal/source"
)

// The note on the assignor needs an assignor that stops everyone, two members and five rebalances of the day; the counts
// are kept for five minutes and then read again from the journal.
func TestTheEagerNoteNeedsTheAssignorTheMembersAndTheRebalances(t *testing.T) {
	r := newRig(t)
	r.run(2)
	now := r.clk.Now().UnixMilli()
	r.c.eager.mu.Lock()
	r.c.eager.at, r.c.eager.counts, r.c.eager.cut = now, map[string]int{"hot": 7, "calm": 4}, true
	r.c.eager.mu.Unlock()
	two := []source.Member{{ID: "a"}, {ID: "b"}}
	g := func(name, typ, pt, as string, m []source.Member) *source.Group {
		return &source.Group{Name: name, Type: typ, ProtocolType: pt, Protocol: as, Members: m}
	}
	note := func(g *source.Group) *GroupEager {
		n, err := r.c.eagerOf(r.ctx, g)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := note(g("hot", "classic", "consumer", "range", two)); n == nil || *n != (GroupEager{Assignor: "range", Count: 7, Members: 2, AtLeast: true}) {
		t.Errorf("hot: %+v", n)
	}
	for name, gr := range map[string]*source.Group{
		"calm":        g("calm", "classic", "consumer", "range", two),
		"cooperative": g("hot", "classic", "consumer", "cooperative-sticky", two),
		"alone":       g("hot", "classic", "consumer", "range", two[:1]),
		"kip848":      g("hot", "consumer", "consumer", "range", two),
		"unknown":     g("hot", "classic", "consumer", "mine", two),
	} {
		if n := note(gr); n != nil {
			t.Errorf("%s: %+v", name, n)
		}
	}
	// Past five minutes the counts are read again, from the journal (none there).
	r.clk.Advance(6 * 60 * 1000 * 1000 * 1000)
	if n := note(g("hot", "classic", "consumer", "range", two)); n != nil {
		t.Errorf("after the memo: %+v", n)
	}
}

// A journal that cannot be read leaves the note out: the page of the group does not fail for it.
func TestTheEagerNoteIsLeftOutWhenTheJournalCannotBeRead(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.c.hist.Close()
	two := []source.Member{{ID: "a"}, {ID: "b"}}
	g := &source.Group{Name: "hot", Type: "classic", ProtocolType: "consumer", Protocol: "range", Members: two}
	if _, err := r.c.eagerOf(r.ctx, g); err == nil {
		t.Skip("the closed journal does not fail here")
	}
	if n := r.c.eagerOrNone(r.ctx, g); n != nil {
		t.Errorf("%+v", n)
	}
}

// A reading of the journal that failed is kept as long as a result: the next pass does not read it again, nor log it again.
func TestAFailedReadingOfTheJournalIsKeptLikeAResult(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.c.hist.Close()
	if _, _, err := r.c.rebalanceCounts(r.ctx); err == nil {
		t.Skip("the closed journal does not fail here")
	}
	at := r.c.eager.at
	r.clk.Advance(time.Minute)
	if _, _, err := r.c.rebalanceCounts(r.ctx); err == nil {
		t.Error("the failure is not kept")
	}
	if r.c.eager.at != at {
		t.Error("the journal was read again inside the five minutes")
	}
	r.clk.Advance(5 * time.Minute)
	r.c.rebalanceCounts(r.ctx)
	if r.c.eager.at == at {
		t.Error("the journal is not read again after the five minutes")
	}
}
