package clusters

import (
	"fmt"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/sim"
)

// lateRig has clickstream (60 msg/s) from the start and "late" (10 msg/s) created after 20 minutes.
func lateRig(t *testing.T) (r *rig, lateAt, from, to int64) {
	r = newRig(t)
	r.run(4 * 20)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "late", Partitions: 1, RF: 3, RateMsgsPerSec: 10}); err != nil {
		t.Fatal(err)
	}
	lateAt = r.clk.Now().Unix()
	r.run(4 * 40)
	return r, lateAt, t0.Unix(), r.clk.Now().Unix()
}

func TestBlockSeriesSumOfSeriesThatStartAtDifferentTimes(t *testing.T) {
	r, lateAt, from, to := lateRig(t)
	got, err := (&handlers{s: r.server, reg: r.reg}).blockSeries(r.ctx, r.c, collector.KindTopicEnd, []string{"clickstream", "late"}, "sum", from, to, false)
	if err != nil {
		t.Fatal(err)
	}
	pts := got["sum"]
	if len(got) != 1 || len(pts) < 8 {
		t.Fatalf("%d series, %d points", len(got), len(pts))
	}
	before, after := 0, 0
	for _, p := range pts {
		switch {
		case p.T <= lateAt:
			before++
			if p.V < 54 || p.V > 66 {
				t.Errorf("before the second series, the sum is the first one (60): %+v", p)
			}
		case p.T > lateAt+300:
			after++
			if p.V < 63 || p.V > 77 {
				t.Errorf("with both series the sum is 70: %+v", p)
			}
		}
		if p.T%300 != 0 {
			t.Errorf("slice not aligned at 5 min: %+v", p)
		}
	}
	if before == 0 || after == 0 {
		t.Errorf("%d points before, %d after", before, after)
	}
}

func TestBlockSeriesMaxAndEach(t *testing.T) {
	r, _, from, to := lateRig(t)
	h := (&handlers{s: r.server, reg: r.reg})
	keys := []string{"clickstream", "late"}
	mx, err := h.blockSeries(r.ctx, r.c, collector.KindTopicEnd, keys, "max", from, to, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(mx["max"]) < 8 {
		t.Fatalf("max: %v", mx)
	}
	for _, p := range mx["max"] {
		if p.V < 54 || p.V > 66 {
			t.Errorf("the maximum is the busiest topic (60): %+v", p)
		}
	}
	each, err := h.blockSeries(r.ctx, r.c, collector.KindTopicEnd, append(keys, "ghost"), "each", from, to, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(each["clickstream"]) < 8 || len(each["late"]) < 3 {
		t.Errorf("each: %d and %d points", len(each["clickstream"]), len(each["late"]))
	}
	want, err := h.curveSeries(r.ctx, r.c, collector.KindTopicEnd, "late", from, to, false)
	if err != nil || fmt.Sprint(want) != fmt.Sprint(each["late"]) {
		t.Errorf("each is the curve of the route: %v / %v (%v)", want, each["late"], err)
	}
}

func TestBlockSeriesAKeyWithNoPointIsEmpty(t *testing.T) {
	r, _, from, to := lateRig(t)
	for _, reduce := range []string{"each", "sum", "max"} {
		got, err := (&handlers{s: r.server, reg: r.reg}).blockSeries(r.ctx, r.c, collector.KindTopicEnd, []string{"ghost"}, reduce, from, to, false)
		if err != nil {
			t.Fatalf("%s: %v", reduce, err)
		}
		key := reduce
		if reduce == "each" {
			key = "ghost"
		}
		if pts, ok := got[key]; !ok || len(pts) != 0 {
			t.Errorf("%s: %v", reduce, got)
		}
	}
}

// A measure that has a Scale gets its series at that scale, in every reduction, and the unscaled call is unchanged.
func TestBlockSeriesScaled(t *testing.T) {
	r, _, from, to := lateRig(t)
	h := &handlers{s: r.server, reg: r.reg}
	keys := []string{"clickstream", "late"}
	for _, reduce := range []string{"sum", "each"} {
		plain, err := h.blockSeries(r.ctx, r.c, collector.KindTopicEnd, keys, reduce, from, to, false)
		if err != nil {
			t.Fatal(err)
		}
		scaled, err := h.blockSeriesScaled(r.ctx, r.c, collector.KindTopicEnd, keys, reduce, from, to, false, 100)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for k, pts := range plain {
			if len(scaled[k]) != len(pts) {
				t.Fatalf("%s %s: %d points, %d scaled", reduce, k, len(pts), len(scaled[k]))
			}
			for i, p := range pts {
				n++
				if scaled[k][i].T != p.T || scaled[k][i].V != p.V*100 {
					t.Errorf("%s %s: %+v became %+v", reduce, k, p, scaled[k][i])
				}
			}
		}
		if n == 0 {
			t.Errorf("%s: no point", reduce)
		}
	}
}

// A topic deleted yesterday does not empty the sum of the sizes of the topics: after its last point it is gone, not missing.
func TestBlockSeriesSumOfSizesKeepsGoingAfterATopicIsDeleted(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.clk.Advance(30 * time.Hour)
	now := r.clk.Now()
	from := now.Add(-26 * time.Hour)
	r.seedSeries(collector.KindTopicBytes, "gone", from, now.Add(-12*time.Hour), func(time.Time) float64 { return 10 })
	r.seedSeries(collector.KindTopicBytes, "clickstream", from, now.Add(-3*time.Hour), func(time.Time) float64 { return 5 })
	h := &handlers{s: r.server, reg: r.reg}
	got, err := h.blockSeriesFine(r.ctx, r.c, collector.KindTopicBytes, []string{"gone", "clickstream"}, "sum", now.Add(-24*time.Hour).Unix(), now.Add(-2*time.Hour).Unix(), 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	var late int
	for _, p := range got["sum"] {
		if p.T > now.Add(-10*time.Hour).Unix() && p.V > 0 {
			late++
		}
	}
	if late < 50 {
		t.Errorf("%d points of the last 10 hours hold a value, want the series to go on", late)
	}
}
