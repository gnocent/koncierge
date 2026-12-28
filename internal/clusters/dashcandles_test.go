package clusters

import (
	"context"
	"encoding/json"
	"reflect"
	"strconv"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/collector"
	"koncierge/internal/series"
	"koncierge/internal/store"
)

// The candles of a block of the dashboard. The date of the tests is 2026-10-28 14:02:30 UTC, 16:02:30 in the zone of the
// test (UTC+2): the current candle of an hour started at 14:00 UTC.

var candleNow = time.Date(2026, 10, 28, 14, 2, 30, 0, time.UTC)

// candleRig has read the cluster once, two days before candleNow: only the seeded series are in the windows of a day.
func candleRig(t *testing.T, r *rig) *rig {
	t.Helper()
	r.run(4)
	r.c.usualZone = usualTestZone
	r.goTo(candleNow)
	return r
}

func (r *rig) candles(id string, b map[string]any) candlesData {
	r.t.Helper()
	var a struct {
		Candles *candlesData `json:"candles"`
	}
	raw := r.rawDataNull(id, b)
	if err := json.Unmarshal([]byte(raw), &a); err != nil || a.Candles == nil {
		r.t.Fatalf("answer %s: %v", raw, err)
	}
	return *a.Candles
}

func candleBlock(object, measure, window string, names ...string) map[string]any {
	sel := map[string]any{"mode": "names", "names": names}
	if object == "cluster" {
		sel = map[string]any{"mode": "all"}
	}
	return map[string]any{"form": "candles", "clusters": []string{"demo"}, "object": object, "selection": sel,
		"measure": measure, "window": window}
}

func cellsText(cells []*candleCell) string {
	b, _ := json.Marshal(cells)
	return string(b)
}

func TestCandlesOfOpenWhereTheOneBeforeClosedOrAtTheFirstPointAfterAHole(t *testing.T) {
	// candles of 100 s from 1000; the points of [900, 1000) only give the open of the first one
	got := candlesOf([]CurvePoint{
		{890, 99}, // before the extra slice
		{910, 3}, {990, 5},
		{1000, 8}, {1050, 4},
		{1100, 6},
		// no point in [1200, 1300)
		{1310, 20}, {1390, 12},
		{1450, 7}, // after now
	}, 1000, 100, 5, 1420)
	want := []*candleCell{
		{O: 5, C: 4, Lo: 4, Hi: 8},
		{O: 4, C: 6, Lo: 4, Hi: 6},
		nil,
		{O: 20, C: 12, Lo: 12, Hi: 20},
		nil,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %s, want %s", cellsText(got), cellsText(want))
	}
}

func TestCandlesOfOneMeasureAndNone(t *testing.T) {
	got := candlesOf([]CurvePoint{{1150, 7}}, 1000, 100, 3, 1299)
	want := []*candleCell{nil, {O: 7, C: 7, Lo: 7, Hi: 7}, nil}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %s, want %s", cellsText(got), cellsText(want))
	}
	if got := candlesOf(nil, 1000, 100, 2, 1199); !reflect.DeepEqual(got, []*candleCell{nil, nil}) {
		t.Errorf("no point: %s", cellsText(got))
	}
}

func TestCandlesBoundsFallOnTheHoursOfTheServer(t *testing.T) {
	r := candleRig(t, newRig(t))
	for i, c := range []struct {
		window string
		step   int64
		n      int
		last   time.Time // the start of the current candle: 16:00, 15:00, 12:00 and 12:00 local
	}{
		{"24h", 3600, 24, time.Date(2026, 10, 28, 14, 0, 0, 0, time.UTC)},
		{"72h", 3 * 3600, 24, time.Date(2026, 10, 28, 13, 0, 0, 0, time.UTC)},
		{"7d", 6 * 3600, 28, time.Date(2026, 10, 28, 10, 0, 0, 0, time.UTC)},
		{"15d", 12 * 3600, 30, time.Date(2026, 10, 28, 10, 0, 0, 0, time.UTC)},
	} {
		a := r.candles("b"+strconv.Itoa(i), candleBlock("topic", "topic_size", c.window, "orders"))
		if a.Step != c.step || len(a.Cells) != c.n || a.From != c.last.Unix()-int64(c.n-1)*c.step {
			t.Errorf("%s: from %v, step %d, %d cells", c.window, time.Unix(a.From, 0).UTC(), a.Step, len(a.Cells))
		}
	}
}

func TestCandlesOfAGaugeAndOfACounter(t *testing.T) {
	r := candleRig(t, newRig(t))
	from := candleNow.Truncate(time.Hour).Add(-30 * time.Hour)
	// The size is 5000 but 9000 at 13:30 UTC and 2000 in the slice in progress (the store keeps thousandths).
	r.seedRaw(collector.KindTopicBytes, "orders", from, candleNow, func(at time.Time) (int64, bool) {
		switch {
		case at.Equal(candleNow.Truncate(5 * time.Minute)):
			return 2000, true
		case at.Equal(time.Date(2026, 10, 28, 13, 30, 0, 0, time.UTC)):
			return 9000, true
		}
		return 5000, true
	})
	a := r.candles("g", candleBlock("topic", "topic_size", "24h", "orders"))
	// one key keeps its last point, even in the slice in progress
	for i, want := range map[int]candleCell{0: {5000, 5000, 5000, 5000}, 22: {5000, 5000, 5000, 9000}, 23: {5000, 2000, 2000, 5000}} {
		if a.Cells[i] == nil || *a.Cells[i] != want {
			t.Errorf("size, candle %d: %s, want %+v", i, cellsText(a.Cells[i:i+1]), want)
		}
	}
	if a.Unit != "bytes (all replicas)" || a.Worse != "" || a.Points != "" {
		t.Errorf("unit %q, worse %q, points %q", a.Unit, a.Worse, a.Points)
	}
	r.seedRate(collector.KindTopicEnd, "orders", from, candleNow, func(time.Time) float64 { return 10 })
	a = r.candles("r", candleBlock("topic", "topic_rate", "24h", "orders"))
	if c := a.Cells[0]; c == nil || *c != (candleCell{10, 10, 10, 10}) {
		t.Errorf("rate, first candle: %s", cellsText(a.Cells[:1]))
	}
}

func TestCandlesLeaveOutTheSliceInProgressOfASum(t *testing.T) {
	r := candleRig(t, newRig(t))
	brokers := r.c.coll.Latest().Topology.Brokers
	now := candleNow.Add(10 * time.Minute) // 14:12:30: two slices of the current candle are done
	r.goTo(now)
	slot := now.Truncate(5 * time.Minute)
	for i, b := range brokers {
		to := now
		if i == 0 {
			to = slot.Add(-time.Second) // late: it has not written the slice in progress
		}
		r.seedRaw(collector.KindBrokerDisk, strconv.Itoa(int(b.ID)), candleNow.Truncate(time.Hour).Add(-30*time.Hour), to,
			func(time.Time) (int64, bool) { return 100, true })
	}
	a := r.candles("s", candleBlock("cluster", "cluster_size", "24h"))
	all := float64(100 * len(brokers))
	for _, i := range []int{22, 23} {
		if c := a.Cells[i]; c == nil || *c != (candleCell{all, all, all, all}) {
			t.Errorf("candle %d: %s, want %v", i, cellsText(a.Cells[i:i+1]), all)
		}
	}
}

// seedMinutes writes a series of one minute of the metrics of an agent, v at each slot of [from, to].
func (r *rig) seedMinutes(kind, key string, from, to time.Time, v float64) {
	r.t.Helper()
	const step = int64(collector.StepCoarse)
	var blocks []store.SeriesBlock
	for day := series.DayStart(from.Unix()); day <= to.Unix(); day += 86400 {
		vals := make([]int64, 86400/step)
		for i := range vals {
			vals[i] = series.Missing
			if at := day + int64(i)*step; at >= from.Unix() && at <= to.Unix() {
				vals[i] = int64(v * collector.MetricScale)
			}
		}
		blocks = append(blocks, store.SeriesBlock{Key: key, Start: day, Step: int32(step), Data: series.Encode(day, int32(step), vals)})
	}
	if err := r.c.hist.PutSeries(context.Background(), kind, blocks); err != nil {
		r.t.Fatal(err)
	}
}

func TestCandlesSayWhatAPointOfAnAgentIsWorth(t *testing.T) {
	r := candleRig(t, rigWith(t, agentsYAML))
	key := strconv.Itoa(int(r.c.coll.Latest().Topology.Brokers[0].ID))
	from := candleNow.Add(-80 * time.Hour)
	r.seedMinutes(collector.KindBrokerMetric, key+"|process_cpu", from, candleNow, 0.5)
	r.seedSeries(collector.KindBrokerMetric, key+"|process_cpu", from, candleNow, func(time.Time) float64 { return 0.25 })
	for _, c := range []struct {
		window, points string
		value          float64
	}{{"24h", "peak", 50}, {"72h", "peak", 50}, {"7d", "mean", 25}} {
		a := r.candles("m"+c.window, candleBlock("broker", "broker_process_cpu", c.window, key))
		last := a.Cells[len(a.Cells)-2]
		if a.Points != c.points || a.Worse != "up" || last == nil || last.C != c.value {
			t.Errorf("%s: points %q, worse %q, candle %s", c.window, a.Points, a.Worse, cellsText(a.Cells[len(a.Cells)-2:]))
		}
	}
}

// tickingClock moves by a second at each reading, as the real one does between two readings.
type tickingClock struct{ *clock.Manual }

func (c tickingClock) Now() time.Time {
	c.Advance(time.Second)
	return c.Manual.Now()
}

func TestCandlesOf72hStayWithinTheFineSeriesWhileTheClockRuns(t *testing.T) {
	r := candleRig(t, rigWith(t, agentsYAML))
	key := strconv.Itoa(int(r.c.coll.Latest().Topology.Brokers[0].ID))
	r.seedMinutes(collector.KindBrokerMetric, key+"|process_cpu", candleNow.Add(-80*time.Hour), candleNow, 0.5)
	r.reg.clk = tickingClock{r.clk}
	if a := r.candles("t", candleBlock("broker", "broker_process_cpu", "72h", key)); a.Points != "peak" {
		t.Errorf("points %q, want peak", a.Points)
	}
}

func TestCandlesOfCommitsBeyond72hAreMeans(t *testing.T) {
	r := candleRig(t, newRig(t))
	r.seedSeries(collector.KindGroupCommits, "billing", candleNow.Add(-8*24*time.Hour), candleNow, func(time.Time) float64 { return 60 })
	a := r.candles("c", candleBlock("group", "group_commits", "7d", "billing"))
	if last := a.Cells[len(a.Cells)-2]; a.Points != "mean" || last == nil || last.C != 2 {
		t.Errorf("points %q, candle %s", a.Points, cellsText(a.Cells[len(a.Cells)-2:]))
	}
}
