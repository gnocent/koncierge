package clusters

import (
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/series"
	"koncierge/internal/source"
)

// A speed is not measured over a hole of the collection: the counter of a topic that rose by 9 900 000 over 900 s without a reading
// says nothing of the speed there.
func TestTheShareHeatHasNoSpeedOverAHole(t *testing.T) {
	const step = 300
	// 1 000 msg/s at the slots 0 to 1 and 4 to 5; the slots 2 and 3 are missing.
	vals := func(hole bool) []int64 {
		v := []int64{0, 300000, series.Missing, series.Missing, 10_200_000, 10_500_000, 10_800_000}
		if !hole {
			v = []int64{0, 300000, 600000, 900000, 1_200_000, 1_500_000, 1_800_000}
		}
		return v
	}
	lag := series.Block{Start: 0, Step: step, Vals: make([]int64, 7)}
	tp := &source.Topic{Name: "orders"}
	q := lagByQuery{first: 300, to: 1800, end: 1801, colStep: step, cols: 5}
	for _, hole := range []bool{true, false} {
		p := sharePart(tp, lag, series.Block{}, series.Block{Start: 0, Step: step, Vals: vals(hole)}, q)
		// Column 3 holds the point at 1200, which rests on the one at 300 across the hole.
		got := func(c []*float64, i int) float64 {
			if c[i] == nil {
				return -1
			}
			return *c[i]
		}
		wantHole := 1000.0
		if hole {
			wantHole = -1
		}
		if g := got(p.produced, 3); g != wantHole {
			t.Errorf("hole %v: produced %v, want %v", hole, g, wantHole)
		}
		if g := got(p.read, 3); g != wantHole {
			t.Errorf("hole %v: read %v, want %v", hole, g, wantHole)
		}
		if g := got(p.produced, 4); g != 1000 {
			t.Errorf("hole %v: the pair after the hole: %v, want 1000", hole, g)
		}
	}
}

func TestOrgHeatNoSpeedOverAHole(t *testing.T) {
	var k orgKeyRun
	k.feed([]series.Point{{T: 0, V: 0}, {T: 300, V: 300000}, {T: 1200, V: 10_200_000}}, 0, 1500, 5, true)
	cells, has := k.cells(true)
	if has[4] || k.latestOK || !has[1] || cells[1] != 1000 {
		t.Errorf("cells %v %v, latest %v %v", cells, has, k.latest, k.latestOK)
	}
}

// A partition that was not read for 5 minutes and whose position jumped has no speed at the slot after the hole, so the member has no
// value there, and its slots on both sides are those of 1 msg/s.
func TestTheCurveOfAMemberHasNoSpeedOverAHole(t *testing.T) {
	r := newRig(t)
	r.run(13)
	q, from, to := r.window(4*time.Hour, 48)
	var f curvesFlow
	r.get("/api/v1/clusters/demo/flow?group=billing&members=1"+q, &f)
	var m diag.FlowNode
	for _, n := range f.Members {
		if n.Group == "billing" && len(n.Assigned) > 0 {
			m = n
		}
	}
	if m.ID == "" {
		t.Fatal("no member")
	}
	hole := func(t time.Time) bool {
		return !t.Before(from.Add(50*time.Minute)) && t.Before(from.Add(55*time.Minute))
	}
	for _, key := range m.Assigned {
		pos := func(t time.Time) int64 {
			v := 1_000_000 + int64(t.Sub(from).Seconds())
			if !t.Before(from.Add(55 * time.Minute)) {
				v += 9_900_000
			}
			return v
		}
		r.seedPartition(collector.KindCommit, "billing|"+key, from.Add(-5*time.Minute), to, func(t time.Time) (int64, bool) { return pos(t), !hole(t) })
		r.seedPartition(collector.KindEnd, key, from.Add(-5*time.Minute), to, func(t time.Time) (int64, bool) { return pos(t) + 100, true })
	}
	curves, err := r.c.flowSeries(r.ctx, r.pairsFlow(true), seriesWindow{from: from.Unix(), to: to.Unix(), cols: 240})
	if err != nil {
		t.Fatal(err)
	}
	n := float64(len(m.Assigned))
	if v, ok := cellAt(curves.Read[m.ID], 55); ok {
		t.Errorf("a speed over the hole: %v", v)
	}
	if v, ok := cellAt(curves.Read[m.ID], 56); !ok || !closeTo(v, n) {
		t.Errorf("after the hole: %v %v, want %v", v, ok, n)
	}
}
