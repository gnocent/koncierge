package clusters

import (
	"math"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/series"
)

// The way a column is made is read in the measure: a speed for a counter, the mean for a rate of an agent, the lowest
// for what is worse when it falls, the peak for the rest.
func TestFoldOfSaysHowEachMeasureBecomesOneValue(t *testing.T) {
	for _, c := range []struct {
		kind, key string
		want      fold
	}{
		{collector.KindTopicEnd, "orders", foldRate},
		{collector.KindBrokerEst, "1|bytes_in", foldRate},
		{collector.KindBrokerMetric, "3|bytes_in", foldMean},
		{collector.KindBrokerMetric, "3|messages_in", foldMean},
		{collector.KindBrokerMetric, "3|fetch_requests", foldMean},
		{collector.KindHostMetric, "a|net_receive_bytes|eth0", foldMean},
		{collector.KindHostMetric, "a|disk_written_bytes|sda", foldMean},
		{collector.KindBrokerMetric, "3|request_handler_idle", foldLow},
		{collector.KindBrokerMetric, "3|network_idle", foldLow},
		{collector.KindPartReaders, "orders|0", foldLow},
		{collector.KindBrokerMetric, "3|produce_p99_ms", foldPeak},
		{collector.KindBrokerMetric, "3|process_cpu", foldPeak},
		{collector.KindHostMetric, "a|cpu_busy|", foldPeak},
		{collector.KindHostMetric, "a|disk_io_seconds|sda", foldPeak},
		{collector.KindGroupLag, "g", foldPeak},
		{collector.KindBrokerMetric, "broken", foldPeak},
	} {
		if got := foldOf(c.kind, c.key); got != c.want {
			t.Errorf("%s %s: fold %d, want %d", c.kind, c.key, got, c.want)
		}
	}
}

// A saw-tooth rate of an agent has the same mean over 6 h, 24 h and 7 d, whatever the width the window is cut to: the
// peak of a column would grow with the window.
func TestTheMeanOfAnAgentRateDoesNotDependOnTheWindow(t *testing.T) {
	for _, c := range []struct {
		name        string
		step, count int64
	}{{"6h", 60, 360}, {"24h", 300, 288}, {"7d", 300, 2016}} {
		var pts []series.Point
		var want float64
		for i := int64(0); i < c.count; i++ {
			v := int64(100_000 + 80_000*(i%7)) // a saw-tooth of period 7
			pts = append(pts, series.Point{T: i * c.step, V: v})
			want += float64(v) / float64(c.count)
		}
		mean, peak := mean0(curveOf(pts, foldMean, c.step, 96)), mean0(curveOf(pts, foldPeak, c.step, 96))
		if math.Abs(mean/want-1) > 0.05 || len(curveOf(pts, foldMean, c.step, 96)) > 96 {
			t.Errorf("%s: mean of the curve %.0f, true mean %.0f", c.name, mean, want)
		}
		if c.count > 96 && peak < want*1.2 {
			t.Errorf("%s: the peak %.0f is expected to stand above the mean %.0f (the case is not one)", c.name, peak, want)
		}
		cells := gridCellsOver(curveValues(pts, false), nil, 0, c.count*c.step, 96, foldMean)
		if m := mean0(cellsAsPoints(cells)); math.Abs(m/want-1) > 0.05 {
			t.Errorf("%s: mean of the grid %.0f, true mean %.0f", c.name, m, want)
		}
	}
}

func mean0(pts []CurvePoint) float64 {
	var s float64
	for _, p := range pts {
		s += p.V
	}
	return s / float64(len(pts))
}

func cellsAsPoints(cells []*float64) []CurvePoint {
	var out []CurvePoint
	for _, c := range cells {
		if c != nil {
			out = append(out, CurvePoint{V: *c})
		}
	}
	return out
}

// The columns of a speed, each times its seconds, add up to the rise of the counter, the last slice that has just
// begun and a hole included.
func TestTheColumnsOfASpeedAddUpToTheRiseOfTheCounter(t *testing.T) {
	var pts []series.Point
	total := int64(0)
	for i := int64(0); i < 290; i++ {
		total += 5000 + (i%11)*400
		pts = append(pts, series.Point{T: i * 300, V: total})
	}
	pts[289].T = pts[288].T + 60 // the last capture is 60 s after the one before: its slice has just begun
	values := curveValues(pts, true)
	covers := speedCovers(pts, 0)
	rise := float64(pts[len(pts)-1].V - pts[0].V)
	cells := gridCellsOver(values, covers, pts[0].T, pts[len(pts)-1].T+1, 20, foldRate)
	var sum float64
	span := float64(pts[len(pts)-1].T+1-pts[0].T) / 20
	for _, c := range cells {
		sum += *c * span
	}
	if math.Abs(sum/rise-1) > 0.01 {
		t.Errorf("sum of the columns over their time %.0f, rise of the counter %.0f", sum, rise)
	}
}

// 59 minutes of free threads at 0.9 and one at 0.05: the column keeps the minute that was bad.
func TestFreeThreadsKeepTheirWorstMinute(t *testing.T) {
	var pts []series.Point
	for i := int64(0); i < 360; i++ {
		v := int64(900)
		if i == 200 {
			v = 50
		}
		pts = append(pts, series.Point{T: i * 60, V: v})
	}
	f := foldOf(collector.KindBrokerMetric, "3|request_handler_idle")
	for _, p := range curveOf(pts, f, 60, 36) {
		if p.T >= 200*60 && p.T < 210*60 && p.V != 50 {
			t.Errorf("curve: column of the bad minute at %v, want 50", p.V)
		}
	}
	cells := gridCellsOver(curveValues(pts, false), nil, 0, 360*60, 6, f)
	if *cells[3] != 50 {
		t.Errorf("grid: column of the bad minute at %v, want 50", *cells[3])
	}
}

// Every way to make the mean speed of a column gives the same one over a series with a hole: a hole of more than two
// steps counts for nothing, a slice does not weigh by its number of points.
func TestOneCutterOfASpeedGivesTheSameMeanOverAHole(t *testing.T) {
	var pts []series.Point
	total := int64(0)
	for i := int64(0); i < 12; i++ {
		if i >= 4 && i < 8 { // 40 minutes with no measure; the counter went on at 10 msg/s
			continue
		}
		total = i * 3000
		pts = append(pts, series.Point{T: 3000 + i*300, V: total})
	}
	step := int64(300)
	// Over the 1 h of the points, one column.
	want := 10.0 // the two stretches of the counter rise at 10 msg/s, and the hole between them is not a measure
	cells := gridCellsOver(curveValues(pts, true), speedCovers(pts, step), 3000, 3000+12*300, 1, foldRate)
	if cells[0] == nil || math.Abs(*cells[0]-want) > 0.01 {
		t.Errorf("grid: %v", cells[0])
	}
	acc := newRatesAcc(3000-1, 3000+12*300-1, 1)
	for _, p := range pts {
		acc.add("k", series.Block{Start: p.T, Step: int32(step), Vals: []int64{p.V}})
	}
	if got := acc.points(); got[0] == nil || math.Abs(*got[0]-*cells[0]) > 0.01 {
		t.Errorf("fleet: %v, want %v", got[0], *cells[0])
	}
	// cutCurve to fewer points than the speeds gives the same mean as the column.
	values := curveValues(pts, true)
	if cut := cutCurve(values, speedCovers(pts, step), foldRate, 1); len(cut) != 1 || math.Abs(cut[0].V-*cells[0]) > 0.01 {
		t.Errorf("curve: %+v, want %v", cut, *cells[0])
	}
}

// The last point of the speed of a cluster of the fleet is that of the time its slice has lasted, not of its 300 s:
// a counter at 10 msg/s is at 10 at the end of its curve, with a last slice that has lasted 101 s.
func TestFleetRatesLastPointIsNotDilutedByTheSliceInProgress(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	r.run(2)
	r.goTo(r.base().Add(30 * time.Second)) // two days on: what is read is in the store, not in the memory of the rig
	open := series.SpanStart(r.clk.Now().Unix(), 300)
	r.seedSamples("orders", time.Unix(open-300, 0).UTC(), time.Unix(open, 0).UTC(), func(int64) float64 { return 10 }, func(s int64) (int64, bool) {
		if s == open {
			return s + 100, true // 101 s after the last capture of the slice before
		}
		return s + 299, true
	})
	acc := newRatesAcc(open-1500, open+300, 6)
	acc.cut = r.c.curveCutter(r.ctx, collector.KindTopicEnd, collector.StepAgg, false, r.clk.Now().Unix())
	acc.add("orders", series.Block{Start: open - 300, Step: 300, Vals: []int64{2990, 4000}})
	got := acc.points()
	if acc.err != nil || got[4] == nil || math.Abs(*got[4]-10) > 0.01 {
		t.Errorf("slot of the open slice: %v (%v), want 10", fmtRate(got[4]), acc.err)
	}
}

// A stock summed over members gives no value in a slice where a member that had begun has none; a flow does.
func TestAStockHasNoValueWhereAMemberIsMissing(t *testing.T) {
	r := newRig(t)
	r.run(4 * 20)
	if err := r.sim.BrokerDown(2); err != nil {
		t.Fatal(err)
	}
	r.run(4 * 30)
	now := r.clk.Now().Unix()
	keys, h := []string{"1", "2", "3"}, &handlers{s: r.server, reg: r.reg}
	for _, c := range []struct {
		kind string
		gap  bool
	}{{collector.KindBrokerDisk, true}} {
		fine, err := h.blockSeriesFine(r.ctx, r.c, c.kind, keys, "sum", now-3600, now, 1, nil)
		plain, err2 := h.blockSeriesScaled(r.ctx, r.c, c.kind, keys, "sum", now-3600, now, false, 1)
		if err != nil || err2 != nil {
			t.Fatal(err, err2)
		}
		if len(fine["sum"]) >= len(plain["sum"]) {
			t.Errorf("%s: %d slices with the member missing kept, %d in the plain reading", c.kind, len(fine["sum"]), len(plain["sum"]))
		}
	}
}

// A gauge with a peak of one slice an hour has the same mean in "each" and in "sum" of its one object over 7 days: the
// forms that take a mean read the series without the cut to curveWidth points, which keeps peaks.
func TestTheFormsThatAverageReadTheSeriesWithoutReduction(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.goTo(r.base())
	h := &handlers{s: r.server, reg: r.reg}
	to := r.base()
	from := to.Add(-7 * 24 * time.Hour)
	r.seedRaw(collector.KindTopicBytes, "spiky", from, to, func(at time.Time) (int64, bool) {
		if at.Minute() == 0 {
			return 1000, true
		}
		return 10, true
	})
	keys := []string{"spiky"}
	each, err1 := h.blockSeriesFine(r.ctx, r.c, collector.KindTopicBytes, keys, "each", from.Unix(), to.Unix(), 1, nil)
	sum, err2 := h.blockSeriesFine(r.ctx, r.c, collector.KindTopicBytes, keys, "sum", from.Unix(), to.Unix(), 1, nil)
	cut, err3 := h.blockSeriesScaled(r.ctx, r.c, collector.KindTopicBytes, keys, "each", from.Unix(), to.Unix(), false, 1)
	if err1 != nil || err2 != nil || err3 != nil {
		t.Fatal(err1, err2, err3)
	}
	a, b, c := mean0(each["spiky"]), mean0(sum["sum"]), mean0(cut["spiky"])
	if math.Abs(a/b-1) > 0.01 {
		t.Errorf("each %.1f, sum %.1f: the same object has two values", a, b)
	}
	if c < a*1.2 {
		t.Errorf("the cut curve %.1f is expected above the mean %.1f (the case is not one)", c, a)
	}
}
