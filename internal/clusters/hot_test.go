package clusters

import (
	"fmt"
	"math"
	"testing"
	"time"

	"context"
	"koncierge/internal/collector"
	"koncierge/internal/series"
	"koncierge/internal/store"
)

// minutes makes the points of a series of a minute from t0: n[i] is the share of minute i, NaN for no measure.
func minutes(t0 int64, shares ...float64) []CurvePoint {
	var out []CurvePoint
	for i, v := range shares {
		if !math.IsNaN(v) {
			out = append(out, CurvePoint{T: t0 + int64(i)*60, V: v})
		}
	}
	return out
}

func TestAStretchOverTheShareIsToTheMinute(t *testing.T) {
	const t0, step = int64(36000), int64(60)
	nan := math.NaN()
	rep := func(v float64, n int) []float64 {
		out := make([]float64, n)
		for i := range out {
			out[i] = v
		}
		return out
	}
	cat := func(parts ...[]float64) []float64 {
		var out []float64
		for _, p := range parts {
			out = append(out, p...)
		}
		return out
	}
	cases := []struct {
		name         string
		shares       []float64
		present      int64 // minutes after t0
		from, to     int64 // minutes after t0 (to 0: the end of the points)
		none, ending bool
		wantFrom     int64 // minutes after t0
		wantMinutes  int64
	}{
		{name: "one minute says nothing", shares: cat(rep(0.2, 10), rep(0.9, 1), rep(0.2, 10)), present: 21, none: true},
		{name: "four minutes say nothing", shares: cat(rep(0.2, 10), rep(0.9, 4), rep(0.2, 10)), present: 24, none: true},
		{name: "seven minutes are seven minutes", shares: cat(rep(0.2, 10), rep(0.9, 7), rep(0.2, 10)), present: 27, wantFrom: 10, wantMinutes: 7},
		{name: "still over at the last minute has no end", shares: cat(rep(0.2, 10), rep(0.9, 7)), present: 17, ending: true, wantFrom: 10},
		{name: "a gap does not close it", shares: cat(rep(0.9, 3), rep(nan, 10), rep(0.9, 3), rep(0.2, 5)), present: 21, wantFrom: 0, wantMinutes: 16},
		{name: "a gap of more than a quarter of an hour ends it", shares: cat(rep(0.9, 6), rep(nan, 20), rep(0.9, 3), rep(0.2, 5)), present: 34, wantFrom: 0, wantMinutes: 6},
		{name: "a gap does not extend it", shares: cat(rep(0.2, 5), rep(0.9, 7), rep(nan, 30)), present: 42, wantFrom: 5, wantMinutes: 7},
		{name: "a gap alone does not make five minutes", shares: cat(rep(0.9, 2), rep(nan, 10), rep(0.9, 2)), present: 14, none: true},
	}
	for _, c := range cases {
		points := minutes(t0, c.shares...)
		to := t0 + int64(len(c.shares))*60
		got := hotSpanOf(points, step, t0, to, t0+c.present*60)
		if c.none {
			if got != nil {
				t.Errorf("%s: %+v, want none", c.name, got)
			}
			continue
		}
		if got == nil || got.From != t0+c.wantFrom*60 || math.Abs(got.Peak-0.9) > 1e-9 {
			t.Errorf("%s: %+v", c.name, got)
			continue
		}
		switch {
		case c.ending && got.To != nil:
			t.Errorf("%s: ends at %d, still going on", c.name, *got.To)
		case !c.ending && (got.To == nil || (*got.To-got.From)/60 != c.wantMinutes):
			t.Errorf("%s: %+v, want %d minutes", c.name, got, c.wantMinutes)
		}
	}
}

// A grid of a host serves the stretch of its processor, read on the minutes and not on the columns that fold them.
func TestGridOfAHostSaysWhenItsProcessorWasSaturated(t *testing.T) {
	r := newRig(t)
	r.clk.Advance(time.Hour)
	now := r.clk.Now()
	start := now.Add(-time.Hour).Truncate(time.Minute)
	const key = "kafka-b|cpu_busy|"
	// The minutes are kept in blocks of an hour.
	var blocks []store.SeriesBlock
	for hour := series.HourStart(start.Unix()); hour <= now.Unix(); hour += 3600 {
		vals := make([]int64, 60)
		for i := range vals {
			vals[i] = series.Missing
			at := hour + int64(i)*60
			if at < start.Unix() || at > now.Unix() {
				continue
			}
			v := 0.2
			if m := (at - start.Unix()) / 60; m >= 10 && m < 17 { // seven minutes, inside a column of a quarter of an hour
				v = 0.9
			}
			vals[i] = int64(math.Round(v * collector.MetricScale))
		}
		blocks = append(blocks, store.SeriesBlock{Key: key, Start: hour, Step: 60, Data: series.Encode(hour, 60, vals)})
	}
	if err := r.c.hist.PutSeries(context.Background(), collector.KindHostMetric, blocks); err != nil {
		t.Fatal(err)
	}
	var g struct {
		Rows []struct {
			Cells []*float64 `json:"cells"`
			Hot   *HotSpan   `json:"hot"`
		} `json:"rows"`
	}
	path := fmt.Sprintf("/api/v1/clusters/demo/grid?kind=host_metric&key=%s&cols=4&from=%d&to=%d", key, start.UnixMilli(), now.UnixMilli())
	if status := r.get(path, &g); status != 200 || len(g.Rows) != 1 {
		t.Fatalf("%d %+v", status, g)
	}
	h := g.Rows[0].Hot
	if h == nil || h.From != start.Unix()+10*60 || h.To == nil || *h.To != start.Unix()+17*60 || math.Abs(h.Peak-0.9) > 1e-9 {
		t.Logf("cells %v", g.Rows[0].Cells)
		t.Errorf("hot %+v, want from minute 10 to minute 17", h)
	}
}

// At a step of 5 minutes each point is the highest of its slice: one is a spike of a minute at most, two in a row are a stretch.
func TestAStretchOfTheCoarseStepNeedsTwoPoints(t *testing.T) {
	const t0, step = int64(36000), int64(300)
	week := make([]CurvePoint, 7*24*12)
	for i := range week {
		week[i] = CurvePoint{T: t0 + int64(i)*step, V: 0.3}
	}
	to := t0 + int64(len(week))*step
	week[500].V = 0.9
	if got := hotSpanOf(week, step, t0, to, to); got != nil {
		t.Errorf("one point over the share: %+v", got)
	}
	week[501].V = 0.9
	got := hotSpanOf(week, step, t0, to, to)
	if got == nil || got.From != week[500].T || got.To == nil || *got.To-got.From != 600 {
		t.Errorf("two points in a row: %+v, want 10 minutes", got)
	}
}

// A stretch is not ended by two minutes of silence of the agent: it is when nothing was measured for 15 minutes.
func TestAStretchGoesOnUntilAQuarterOfAnHourOfSilence(t *testing.T) {
	const t0, step = int64(36000), int64(60)
	shares := make([]float64, 31)
	for i := range shares {
		shares[i] = 0.95
	}
	points := minutes(t0, shares...)
	to := t0 + 31*60
	if got := hotSpanOf(points, step, t0, to, t0+33*60); got == nil || got.To != nil {
		t.Errorf("read 3 minutes after the last measure: %+v, want it going on", got)
	}
	if got := hotSpanOf(points, step, t0, to, t0+46*60); got == nil || got.To == nil || *got.To != t0+31*60 {
		t.Errorf("read 16 minutes after the last measure: %+v, want it ended at minute 31", got)
	}
}
