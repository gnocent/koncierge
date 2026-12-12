package collector

import (
	"context"
	"slices"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/offsetstream"
	"koncierge/internal/source"
)

// stage is what a test makes a capture say of a group.
type stage struct {
	state       string
	typ         string
	epoch       int32
	undescribed bool
	gone        bool
}

// staged is a source whose groups say what the test gives them.
type staged struct {
	source.Source
	by         map[string]*stage
	incomplete bool
}

func (s staged) Topology(ctx context.Context) (*source.Topology, error) {
	topo, err := s.Source.Topology(ctx)
	if err != nil {
		return nil, err
	}
	topo.GroupsIncomplete = s.incomplete
	var kept []source.Group
	for _, g := range topo.Groups {
		if st := s.by[g.Name]; st != nil {
			if st.gone {
				continue
			}
			g.State, g.Epoch, g.Undescribed = st.state, st.epoch, st.undescribed
			if st.typ != "" {
				g.Type = st.typ
			}
		}
		kept = append(kept, g)
	}
	topo.Groups = kept
	return topo, nil
}

// rebalRig is a rig whose collector reads a staged source (and a stream when it is given one).
type rebalRig struct {
	*rig
	src *staged
}

func newRebalRig(t *testing.T, fs *fakeStream) *rebalRig {
	r := newRig(t)
	src := &staged{Source: r.sim, by: map[string]*stage{}}
	if fs != nil {
		r.coll = New(r.cfg, src, r.hist, Options{Clock: r.clk, OffsetStream: fs})
	} else {
		r.coll = New(r.cfg, src, r.hist, Options{Clock: r.clk})
	}
	return &rebalRig{rig: r, src: src}
}

// capture says the state of billing and takes a capture (30 s after the one before).
func (r *rebalRig) at(group, state string) int64 {
	r.t.Helper()
	st := r.src.by[group]
	if st == nil {
		st = &stage{}
		r.src.by[group] = st
	}
	st.state = state
	return r.rig.capture()
}

// of is what the diagnosis is given of a group.
func (r *rebalRig) of(group string) (diag.GroupRebalancing, bool) {
	r.t.Helper()
	r.coll.CollectOffsets(r.ctx) // Live() waits for a reading of the offsets
	g, ok := r.coll.Live().Rebalancing[group]
	return g, ok
}

// Without a stream, the passages of a group in PreparingRebalance that the captures saw are its
// rebalances: each is dated by the first capture that saw it and lasts at least what the captures
// saw of it (0: seen once, so unknown).
func TestTheCapturesCountThePassagesInPreparingRebalance(t *testing.T) {
	r := newRebalRig(t, nil)
	r.at("billing", "Stable")
	t1 := r.at("billing", "PreparingRebalance")
	r.at("billing", "PreparingRebalance")
	r.at("billing", "Stable")
	r.at("billing", "Stable")
	t2 := r.at("billing", "PreparingRebalance")
	t3 := r.at("billing", "Stable")
	g, ok := r.of("billing")
	if !ok || g.Source != diag.RebalanceCaptures {
		t.Fatalf("billing: %+v (%v), want the captures as source", g, ok)
	}
	want := []diag.RebalanceEvent{{At: t1, DurationMs: 30_000}, {At: t2}}
	if !slices.EqualFunc(g.Events, want, func(a, b diag.RebalanceEvent) bool { return a.At == b.At && a.DurationMs == b.DurationMs }) {
		t.Errorf("events %+v, want %+v", g.Events, want)
	}
	if g.State != "Stable" || g.StateSince != t3 {
		t.Errorf("state %q since %d, want Stable since %d", g.State, g.StateSince, t3)
	}
}

// A group that stays in PreparingRebalance is told by its state and the date of its first
// capture in it; the passage is open, as long as what the captures saw of it.
func TestAGroupStillInPreparingRebalanceSaysSince(t *testing.T) {
	r := newRebalRig(t, nil)
	r.at("billing", "Stable")
	t1 := r.at("billing", "PreparingRebalance")
	r.at("billing", "PreparingRebalance")
	r.at("billing", "PreparingRebalance")
	g, _ := r.of("billing")
	if g.State != "PreparingRebalance" || g.StateSince != t1 {
		t.Fatalf("state %q since %d, want PreparingRebalance since %d", g.State, g.StateSince, t1)
	}
	if len(g.Events) != 1 || g.Events[0].At != t1 || g.Events[0].DurationMs != 60_000 {
		t.Fatalf("events %+v, want one open from %d for 60 s", g.Events, t1)
	}
	// A group seen in this state at the first capture of the collector is a passage too, from that
	// capture: how long it was there before, only the state's age tells, and it starts here.
	r2 := newRebalRig(t, nil)
	t0 := r2.at("billing", "PreparingRebalance")
	r2.at("billing", "PreparingRebalance")
	g, _ = r2.of("billing")
	if g.StateSince != t0 || len(g.Events) != 1 || g.Events[0].At != t0 || g.Events[0].DurationMs != 30_000 {
		t.Errorf("since %d, events %+v, want a passage from %d", g.StateSince, g.Events, t0)
	}
}

// What the captures saw is judged over the last hour: the older passages are forgotten.
func TestPassagesOlderThanTheWindowAreForgotten(t *testing.T) {
	r := newRebalRig(t, nil)
	r.at("billing", "Stable")
	r.at("billing", "PreparingRebalance")
	r.at("billing", "Stable")
	r.clk.Advance(61 * time.Minute)
	t2 := r.at("billing", "PreparingRebalance")
	r.at("billing", "Stable")
	g, _ := r.of("billing")
	if len(g.Events) != 1 || g.Events[0].At != t2 {
		t.Fatalf("events %+v, want the one of %d only", g.Events, t2)
	}
}

// While the stream is live and reads the group, its rebalances are the stream's, each at its
// date, with who came and who went (a static member by its instance id), and the captures'
// passages are not added to them: never both.
func TestTheRebalancesOfTheStreamAreGivenWithTheirMembers(t *testing.T) {
	fs := newFakeStream(offsetstream.Live)
	r := newRebalRig(t, fs)
	r.at("billing", "Stable")
	now := r.clk.Now()
	fs.groups["billing"] = offsetstream.GroupInfo{Name: "billing", FromStream: true, Rebalances: []offsetstream.Rebalance{
		{Seq: 1, Group: "billing", At: now.Add(-90 * time.Minute), Generation: 3, Joined: []offsetstream.Member{{ID: "old"}}}, // out of the window
		{Seq: 2, Group: "billing", At: now.Add(-40 * time.Minute), Generation: 4, Baseline: true, Joined: []offsetstream.Member{{ID: "a"}, {ID: "b", InstanceID: "pod-b"}}},
		{Seq: 3, Group: "billing", At: now.Add(-10 * time.Minute), Generation: 5, Duration: 12 * time.Second,
			Joined: []offsetstream.Member{{ID: "c"}}, Left: []offsetstream.Member{{ID: "b2", InstanceID: "pod-b"}}},
	}}
	r.at("billing", "PreparingRebalance") // the captures see one too
	r.at("billing", "Stable")
	g, ok := r.of("billing")
	if !ok || g.Source != diag.RebalanceStream || len(g.Events) != 2 {
		t.Fatalf("billing: %+v (%v), want two events from the stream", g, ok)
	}
	if e := g.Events[0]; e.At != now.Add(-40*time.Minute).UnixMilli() || !e.Baseline || !slices.Equal(e.Joined, []string{"a", "pod-b"}) {
		t.Errorf("first %+v", e)
	}
	if e := g.Events[1]; e.DurationMs != 12_000 || e.Baseline || !slices.Equal(e.Joined, []string{"c"}) || !slices.Equal(e.Left, []string{"pod-b"}) {
		t.Errorf("second %+v", e)
	}
}

// The stream is the source only when it is live and reads the group: while it starts, or when it
// does not follow the metadata of the group, the captures are.
func TestTheCapturesAreTheSourceWhenTheStreamDoesNotTellTheGroup(t *testing.T) {
	for name, tune := range map[string]func(fs *fakeStream){
		"starting": func(fs *fakeStream) { fs.setState(offsetstream.Starting) },
		"seed only": func(fs *fakeStream) {
			gi := fs.groups["billing"]
			gi.FromStream, gi.Seeded = false, true
			fs.groups["billing"] = gi
		},
		"untracked": func(fs *fakeStream) {
			gi := fs.groups["billing"]
			gi.MembersUntracked = true
			fs.groups["billing"] = gi
		},
		"not held": func(fs *fakeStream) { delete(fs.groups, "billing") },
	} {
		t.Run(name, func(t *testing.T) {
			fs := newFakeStream(offsetstream.Live)
			r := newRebalRig(t, fs)
			r.at("billing", "Stable")
			fs.groups["billing"] = offsetstream.GroupInfo{Name: "billing", FromStream: true, Rebalances: []offsetstream.Rebalance{
				{Seq: 1, Group: "billing", At: r.clk.Now().Add(-time.Minute), Generation: 2}}}
			tune(fs)
			t1 := r.at("billing", "PreparingRebalance")
			r.at("billing", "Stable")
			g, _ := r.of("billing")
			if g.Source != diag.RebalanceCaptures || len(g.Events) != 1 || g.Events[0].At != t1 {
				t.Fatalf("%+v, want the passage of the captures at %d", g, t1)
			}
		})
	}
}

// A group of the consumer protocol (KIP-848) is followed by its epoch, which the stream does not
// tell: one sample each time it changes, the first seen and the falls included (what they mean is
// the problem's), the state and since when.
func TestTheEpochOfAGroupOfTheConsumerProtocolIsFollowed(t *testing.T) {
	fs := newFakeStream(offsetstream.Live)
	r := newRebalRig(t, fs)
	set := func(state string, epoch int32) int64 {
		r.src.by["billing"] = &stage{state: state, typ: "consumer", epoch: epoch}
		return r.rig.capture()
	}
	t0 := set("Stable", 5)
	set("Stable", 5)
	t2 := set("Reconciling", 7)
	set("Reconciling", 7)
	t4 := set("Stable", 3) // the group was made again
	g, ok := r.of("billing")
	if !ok || g.Source != diag.RebalanceEpoch || len(g.Events) != 0 {
		t.Fatalf("billing: %+v (%v), want the epoch as source and no event", g, ok)
	}
	want := []diag.EpochSample{{At: t0, Epoch: 5}, {At: t2, Epoch: 7}, {At: t4, Epoch: 3}}
	if !slices.Equal(g.Epochs, want) {
		t.Errorf("epochs %+v, want %+v", g.Epochs, want)
	}
	if g.State != "Stable" || g.StateSince != t4 {
		t.Errorf("state %q since %d, want Stable since %d", g.State, g.StateSince, t4)
	}
	// Still reconciling: since the first capture in it.
	t5 := set("Assigning", 4)
	set("Assigning", 4)
	g, _ = r.of("billing")
	if g.State != "Assigning" || g.StateSince != t5 {
		t.Errorf("state %q since %d, want Assigning since %d", g.State, g.StateSince, t5)
	}
}

// The epochs older than the hour go, but the last one before it stays: it is what the first
// change of the hour is read against. A group that was not described has no epoch to give.
func TestOldEpochsGoButTheLastBeforeTheWindowStays(t *testing.T) {
	r := newRebalRig(t, nil)
	set := func(epoch int32, undescribed bool) int64 {
		r.src.by["billing"] = &stage{state: "Stable", typ: "consumer", epoch: epoch, undescribed: undescribed}
		return r.rig.capture()
	}
	set(1, false)
	t1 := set(2, false)
	r.clk.Advance(2 * time.Hour)
	set(0, true) // not described: no epoch, no sample
	t3 := set(9, false)
	g, _ := r.of("billing")
	want := []diag.EpochSample{{At: t1, Epoch: 2}, {At: t3, Epoch: 9}}
	if !slices.Equal(g.Epochs, want) {
		t.Errorf("epochs %+v, want %+v", g.Epochs, want)
	}
}

// A group that is gone is forgotten, unless the list of the groups is not whole: a coordinator
// that did not answer is no group removed.
func TestAGroupGoneIsForgottenOnlyWhenTheListIsWhole(t *testing.T) {
	r := newRebalRig(t, nil)
	r.at("billing", "PreparingRebalance")
	r.src.by["billing"].gone, r.src.incomplete = true, true
	r.rig.capture()
	if _, ok := r.of("billing"); !ok {
		t.Fatal("forgotten on an incomplete list")
	}
	r.src.incomplete = false
	r.rig.capture()
	if _, ok := r.of("billing"); ok {
		t.Fatal("kept after the group went")
	}
	// Made again: nothing of the one before.
	r.src.by["billing"].gone = false
	t3 := r.at("billing", "Stable")
	if g, _ := r.of("billing"); len(g.Events) != 0 || g.StateSince != t3 {
		t.Fatalf("%+v: a new group", g)
	}
}

func TestAssigningThenReconcilingIsOneStay(t *testing.T) {
	var w rebalanceWatch
	g := func(state string, at int64) *source.Topology {
		return &source.Topology{At: at, Groups: []source.Group{{Name: "k", Type: "consumer", State: state}}}
	}
	w.observe(g("Assigning", 1000))
	w.observe(g("Reconciling", 61000))
	if gw := w.groups["k"]; gw.since != 1000 || gw.state != "Reconciling" {
		t.Fatalf("since %d state %q, want 1000 Reconciling", gw.since, gw.state)
	}
	w.observe(g("Stable", 121000))
	if gw := w.groups["k"]; gw.since != 121000 {
		t.Fatalf("since %d after Stable, want 121000", gw.since)
	}
}
