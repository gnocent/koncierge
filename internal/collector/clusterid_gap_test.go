package collector

import (
	"testing"
	"time"

	"koncierge/internal/offsetstream"
)

// The return of the first cluster always tells the stop of the collection the state made, one gap per round trip,
// whatever the delay that the loop waits: a round trip of a few cycles is far under the threshold that tells
// a stop of Koncierge (here an hour), and the history was suspended on purpose all the same.
func TestEachRoundTripTellsOneGapWhateverTheThreshold(t *testing.T) {
	r := newRig(t)
	tw := newTwin(r)
	fs := newFakeStream(offsetstream.Live)
	r.coll = New(r.cfg, tw, r.hist, Options{Clock: r.clk, OffsetStream: &movingStream{fakeStream: fs}})
	ctx := r.ctx
	r.hist.SetGapOver(time.Hour)

	round := func() {
		r.clk.Advance(30 * time.Second)
		r.coll.CollectFeatures(ctx)
		r.coll.CollectTopology(ctx)
		r.coll.CollectOffsets(ctx)
		r.coll.flush(ctx)
	}
	r.coll.CollectTopology(ctx)
	for range 3 {
		round()
	}
	if g := r.gaps(); len(g) != 0 {
		t.Fatalf("a gap in a healthy collection: %+v", g)
	}
	for trip := 1; trip <= 2; trip++ {
		lc, err := r.hist.LastCapture(ctx)
		if err != nil || lc == nil {
			t.Fatalf("trip %d: the last capture: %v", trip, err)
		}
		before := lc.TS
		tw.move(true)
		round() // the topology sees the other cluster
		if r.coll.ClusterChange() == nil || !r.hist.Suspended() {
			t.Fatalf("trip %d: the state did not begin", trip)
		}
		round()
		tw.move(false)
		round() // the topology that sees the id ends the state and stores the first capture
		round()
		if r.coll.ClusterChange() != nil || r.hist.Suspended() {
			t.Fatalf("trip %d: the state did not end", trip)
		}
		g := r.gaps()
		if len(g) != trip {
			t.Fatalf("trip %d: %d gaps, want one per round trip: %+v", trip, len(g), g)
		}
		if last := g[trip-1]; last.TsLo != before {
			t.Errorf("trip %d: the gap begins at %d, the last line stored before the state is at %d", trip, last.TsLo, before)
		}
	}
}
