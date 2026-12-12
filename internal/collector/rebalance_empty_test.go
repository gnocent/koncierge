package collector

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/offsetstream"
	"koncierge/internal/source"
)

// memberless is a source whose groups named in none have no member.
type memberless struct {
	source.Source
	none map[string]bool
}

func (m memberless) Topology(ctx context.Context) (*source.Topology, error) {
	topo, err := m.Source.Topology(ctx)
	if err != nil {
		return nil, err
	}
	for i := range topo.Groups {
		if m.none[topo.Groups[i].Name] {
			topo.Groups[i].Members = nil
		}
	}
	return topo, nil
}

func newMemberlessRig(t *testing.T, fs *fakeStream, none map[string]bool) *rebalRig {
	r := newRig(t)
	src := &staged{Source: memberless{Source: r.sim, none: none}, by: map[string]*stage{}}
	if fs != nil {
		r.coll = New(r.cfg, src, r.hist, Options{Clock: r.clk, OffsetStream: fs})
	} else {
		r.coll = New(r.cfg, src, r.hist, Options{Clock: r.clk})
	}
	return &rebalRig{rig: r, src: src}
}

// The captures say that a passage in PreparingRebalance starts from a group without member, for how
// long it had been empty, and that it ends with none.
func TestPassagesFromAndToAnEmptyGroupAreSaid(t *testing.T) {
	r := newRebalRig(t, nil)
	r.at("billing", "Empty")
	r.at("billing", "PreparingRebalance") // a consumer that starts
	r.at("billing", "Stable")
	r.at("billing", "PreparingRebalance") // a member that goes and comes back
	r.at("billing", "Stable")
	r.at("billing", "PreparingRebalance")
	r.at("billing", "Empty") // and all leave
	g, ok := r.of("billing")
	if !ok || len(g.Events) != 3 {
		t.Fatalf("billing: %+v (%v), want three passages", g, ok)
	}
	want := [][2]bool{{true, false}, {false, false}, {false, true}}
	for i, e := range g.Events {
		if [2]bool{e.FromEmpty, e.ToEmpty} != want[i] {
			t.Errorf("passage %d from/to empty %v, want %v", i, [2]bool{e.FromEmpty, e.ToEmpty}, want[i])
		}
	}
	if g.Events[0].EmptyMs != 30_000 || g.Events[1].EmptyMs != 0 {
		t.Errorf("empty for %d and %d ms, want 30000 (the capture before) and 0", g.Events[0].EmptyMs, g.Events[1].EmptyMs)
	}
}

// A rebalance of the stream from or to no member is said so; a baseline never is from an empty
// group (nothing says what was before).
func TestStreamRebalancesFromAndToAnEmptyGroupAreSaid(t *testing.T) {
	fs := newFakeStream(offsetstream.Live)
	r := newRebalRig(t, fs)
	r.at("billing", "Stable")
	now := r.clk.Now()
	fs.groups["billing"] = offsetstream.GroupInfo{Name: "billing", FromStream: true, Rebalances: []offsetstream.Rebalance{
		{Seq: 1, Group: "billing", At: now.Add(-40 * time.Minute), Generation: 4, Baseline: true, Members: 1, Joined: []offsetstream.Member{{ID: "a"}}},
		{Seq: 2, Group: "billing", At: now.Add(-30 * time.Minute), Generation: 5, Members: 0, Left: []offsetstream.Member{{ID: "a"}}},
		{Seq: 3, Group: "billing", At: now.Add(-20 * time.Minute), Generation: 6, Members: 1, Joined: []offsetstream.Member{{ID: "a"}}},
		{Seq: 4, Group: "billing", At: now.Add(-10 * time.Minute), Generation: 7, Members: 2, Joined: []offsetstream.Member{{ID: "b"}}},
		{Seq: 5, Group: "billing", At: now.Add(-9 * time.Minute), Generation: 8, Members: 0, Left: []offsetstream.Member{{ID: "a"}, {ID: "b"}}},
		{Seq: 6, Group: "billing", At: now.Add(-9*time.Minute + 5*time.Second), Generation: 9, Members: 1, Joined: []offsetstream.Member{{ID: "a"}}},
	}}
	r.at("billing", "Stable")
	g, ok := r.of("billing")
	if !ok || len(g.Events) != 6 {
		t.Fatalf("billing: %+v (%v), want six events", g, ok)
	}
	want := [][2]bool{{false, false}, {false, true}, {true, false}, {false, false}, {false, true}, {true, false}}
	for i, e := range g.Events {
		if [2]bool{e.FromEmpty, e.ToEmpty} != want[i] {
			t.Errorf("event %d from/to empty %v, want %v", i, [2]bool{e.FromEmpty, e.ToEmpty}, want[i])
		}
	}
	// The stay empty is the time between the rebalance that emptied the group and the one that left it.
	if got := [2]int64{g.Events[2].EmptyMs, g.Events[5].EmptyMs}; got != [2]int64{600_000, 5_000} {
		t.Errorf("empty for %v ms, want [600000 5000]", got)
	}
}

// A sample of the epoch of a group of the consumer protocol says whether the group had members.
func TestEpochSamplesSayWhetherTheGroupHadMembers(t *testing.T) {
	none := map[string]bool{"billing": true}
	r := newMemberlessRig(t, newFakeStream(offsetstream.Live), none)
	set := func(epoch int32) int64 {
		r.src.by["billing"] = &stage{state: "Stable", typ: "consumer", epoch: epoch}
		return r.rig.capture()
	}
	t0 := set(5)
	delete(none, "billing")
	t1 := set(7)
	g, ok := r.of("billing")
	want := []diag.EpochSample{{At: t0, Epoch: 5, Empty: true}, {At: t1, Epoch: 7}}
	if !ok || len(g.Epochs) != 2 || g.Epochs[0] != want[0] || g.Epochs[1] != want[1] {
		t.Errorf("epochs %+v (%v), want %+v", g.Epochs, ok, want)
	}
}
