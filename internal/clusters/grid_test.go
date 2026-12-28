package clusters

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/series"
)

type gridOut struct {
	Kind  string  `json:"kind"`
	From  int64   `json:"from"`
	Step  float64 `json:"step"`
	Cols  int     `json:"cols"`
	Speed bool    `json:"speed"`
	Rows  []struct {
		Key   string     `json:"key"`
		Cells []*float64 `json:"cells"`
		Now   *float64   `json:"now"`
	} `json:"rows"`
}

// gridAgainstCurve reads the grid of one key with columns as wide as the step of its series, and checks that
// every point of the curve of the same window is the cell of its slice.
func gridAgainstCurve(t *testing.T, r *rig, kind, key, tail string, from, to time.Time, cols int) gridOut {
	t.Helper()
	win := fmt.Sprintf("&from=%d&to=%d%s", from.UnixMilli(), to.UnixMilli(), tail)
	var g gridOut
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/grid?kind=%s&key=%s&cols=%d%s", kind, key, cols, win), &g); status != 200 {
		t.Fatalf("%s grid: %d", kind, status)
	}
	var c struct {
		Points []CurvePoint `json:"points"`
	}
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/curve?kind=%s&key=%s%s", kind, key, win), &c); status != 200 {
		t.Fatalf("%s curve: %d", kind, status)
	}
	if g.Kind != kind || g.From != from.Unix() || g.Cols != cols || len(g.Rows) != 1 || g.Rows[0].Key != key || len(g.Rows[0].Cells) != cols {
		t.Fatalf("%s: shape %+v", kind, g)
	}
	if want := float64(to.Unix()-from.Unix()) / float64(cols); g.Step != want {
		t.Errorf("%s: step %v, want %v", kind, g.Step, want)
	}
	cells, matched := g.Rows[0].Cells, 0
	if len(c.Points) < 2 {
		t.Fatalf("%s: curve %+v", kind, c)
	}
	for _, p := range c.Points {
		i := int((p.T - g.From) * int64(cols) / (to.Unix() - from.Unix()))
		if i >= cols { // a point at the end of the window belongs to no column
			continue
		}
		if cells[i] == nil || math.Abs(*cells[i]-p.V) > 1e-9 {
			t.Errorf("%s: point %+v, cell %d is %v", kind, p, i, cells[i])
			continue
		}
		matched++
	}
	nonNil := 0
	for _, c := range cells {
		if c != nil {
			nonNil++
		}
	}
	// A speed reads one slice earlier than the curve does: the first column may hold one more.
	if nonNil != matched && nonNil != matched+1 {
		t.Errorf("%s: %d cells for %d points of the curve", kind, nonNil, matched)
	}
	return g
}

func TestGridCellsAreThePointsOfTheCurve(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	to := t0.Add(40 * time.Minute)
	// A counter, as its mean speed; the cells are the 5 minutes of its series.
	g := gridAgainstCurve(t, r, collector.KindTopicEnd, "clickstream", "", t0, to, 8)
	if !g.Speed {
		t.Error("a counter has a speed")
	}
	for _, c := range g.Rows[0].Cells[1:7] { // nothing before the first slice, so no speed in the first column
		if c == nil || *c < 54 || *c > 66 {
			t.Errorf("clickstream produces 60 msg/s, not %v", c)
		}
	}
	// A value, as its peak.
	g = gridAgainstCurve(t, r, collector.KindBrokerReplicas, "1", "", t0, to, 8)
	if g.Speed {
		t.Error("a value has no speed")
	}
}

// A partition is kept at every sample: a column holds the mean of the speeds in it.
func TestGridOfAPartitionIsTheMeanOfItsSpeeds(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	var g gridOut
	path := fmt.Sprintf("/api/v1/clusters/demo/grid?kind=end&key=clickstream/0&cols=8&from=%d&to=%d", t0.UnixMilli(), t0.Add(40*time.Minute).UnixMilli())
	if status := r.get(path, &g); status != 200 || len(g.Rows) != 1 {
		t.Fatalf("%d %+v", status, g)
	}
	for i, c := range g.Rows[0].Cells[:7] {
		if c == nil || *c < 2 || *c > 9 {
			t.Errorf("column %d: a partition of clickstream produces about 5 msg/s, not %v", i, c)
		}
	}
}

// Wider columns than the series: a counter gives the mean of its speeds in the column, a value the peak of its points. Each cell is
// compared with the points of /curve that fall in its column, on series that vary (a counter whose speed moves from slice to slice,
// a value that grows: its peak is not its mean).
func TestGridColumnsWiderThanTheSeriesFoldTheirPoints(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	to := t0.Add(40 * time.Minute)
	win := fmt.Sprintf("&from=%d&to=%d", t0.UnixMilli(), to.UnixMilli())
	const cols = 2
	for _, tc := range []struct {
		kind, key string
		counter   bool
	}{
		{"topic_end", "clickstream", true},
		{"end", "clickstream/0", true},
		{"broker_disk", "1", false},
	} {
		var g gridOut
		if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/grid?kind=%s&key=%s&cols=%d%s", tc.kind, tc.key, cols, win), &g); status != 200 {
			t.Fatalf("%s grid: %d", tc.kind, status)
		}
		var c struct {
			Points []CurvePoint `json:"points"`
		}
		if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/curve?kind=%s&key=%s%s", tc.kind, tc.key, win), &c); status != 200 {
			t.Fatalf("%s curve: %d", tc.kind, status)
		}
		for col := range cols {
			var sum, peak float64
			var n int
			distinct := map[float64]bool{}
			peak = math.Inf(-1)
			for _, p := range c.Points {
				if int((p.T-g.From)*cols/(to.Unix()-g.From)) == col {
					sum, n, peak = sum+p.V, n+1, max(peak, p.V)
					distinct[p.V] = true
				}
			}
			if n < 2 || len(distinct) < 2 {
				t.Fatalf("%s column %d: the series must vary in it (%d points, %d values)", tc.kind, col, n, len(distinct))
			}
			want := peak
			if tc.counter {
				want = sum / float64(n)
			}
			if cell := g.Rows[0].Cells[col]; cell == nil || math.Abs(*cell-want) > 1e-9*math.Max(1, math.Abs(want)) {
				t.Errorf("%s column %d: %v, want %v (counter %v)", tc.kind, col, cell, want, tc.counter)
			}
		}
	}
}

func TestGridOfATopicHasARowPerPartition(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	var g gridOut
	path := fmt.Sprintf("/api/v1/clusters/demo/grid?kind=end&topic=clickstream&cols=10&from=%d&to=%d", t0.UnixMilli(), t0.Add(40*time.Minute).UnixMilli())
	if status := r.get(path, &g); status != 200 {
		t.Fatalf("%d", status)
	}
	var topic struct {
		Partitions []struct{} `json:"partitions"`
	}
	if r.get("/api/v1/clusters/demo/topics/clickstream", &topic) != 200 || len(topic.Partitions) == 0 {
		t.Fatalf("topic: %+v", topic)
	}
	if len(g.Rows) != len(topic.Partitions) {
		t.Fatalf("%d rows for %d partitions", len(g.Rows), len(topic.Partitions))
	}
	for i, row := range g.Rows {
		if row.Key != fmt.Sprintf("clickstream/%d", i) || len(row.Cells) != 10 {
			t.Fatalf("row %d: %+v", i, row)
		}
		if c := row.Cells[5]; c == nil || *c < 2 || *c > 9 {
			t.Errorf("%s: %v, about 5 msg/s expected", row.Key, c)
		}
	}
}

func TestGridOfKeysKeepsTheirOrderAndGivesNullWithoutMeasure(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	var g gridOut
	path := fmt.Sprintf("/api/v1/clusters/demo/grid?kind=topic_end&key=clickstream&key=nothing&cols=4&from=%d&to=%d", t0.UnixMilli(), t0.Add(40*time.Minute).UnixMilli())
	if status := r.get(path, &g); status != 200 || len(g.Rows) != 2 || g.Rows[0].Key != "clickstream" || g.Rows[1].Key != "nothing" {
		t.Fatalf("%d %+v", status, g)
	}
	for _, c := range g.Rows[1].Cells {
		if c != nil {
			t.Errorf("a key with no series has a cell: %v", *c)
		}
	}
}

// At a date, only the slices finished at it are read, as the curve does: the two stay the same.
func TestGridAtADateIsTheCurveAtThatDate(t *testing.T) {
	r := newRig(t)
	r.run(4*20 + 10)
	// The date is in the slice in progress (the latest reading is 20 min 10 s in): that slice is not read.
	from, at := t0.Add(5*time.Second), t0.Add(20*time.Minute+5*time.Second)
	g := gridAgainstCurve(t, r, collector.KindTopicEnd, "clickstream", fmt.Sprintf("&at=%d", at.UnixMilli()), from, at, 4)
	if last := g.Rows[0].Cells[3]; last != nil {
		t.Errorf("the slice that holds the date is not read: %v", *last)
	}
	var topic gridOut
	path := fmt.Sprintf("/api/v1/clusters/demo/grid?kind=end&topic=clickstream&cols=4&from=%d&to=%d&at=%d", from.UnixMilli(), at.UnixMilli(), at.UnixMilli())
	if status := r.get(path, &topic); status != 200 || len(topic.Rows) == 0 {
		t.Errorf("a topic at a date: %d %+v", status, topic)
	}
}

// Now is the last measure of the series, not the column it falls in: 10 msg/s then 20 give a column of 15 and 20 now.
func TestGridRowNow(t *testing.T) {
	r := newRig(t)
	for _, rate := range []float64{10, 20} {
		if err := r.sim.SetTopicRate("clickstream", rate); err != nil {
			t.Fatal(err)
		}
		n := 4 * 10
		if rate == 20 {
			n = 4 * 5
		}
		r.run(n)
	}
	var g gridOut
	path := fmt.Sprintf("/api/v1/clusters/demo/grid?kind=topic_end&key=clickstream&cols=1&from=%d&to=%d", t0.Add(5*time.Minute).UnixMilli(), t0.Add(15*time.Minute).UnixMilli())
	if status := r.get(path, &g); status != 200 || len(g.Rows) != 1 {
		t.Fatalf("%d %+v", status, g)
	}
	row := g.Rows[0]
	if row.Cells[0] == nil || math.Abs(*row.Cells[0]-15) > 1.5 {
		t.Errorf("the column is the mean of 10 and 20, not %v", deref(row.Cells[0]))
	}
	if row.Now == nil || math.Abs(*row.Now-20) > 1.5 {
		t.Errorf("now is 20 msg/s, not %v", deref(row.Now))
	}
}

// The map asks for whole columns: its window ends after the present, by up to a column. Now stays the last measure, at the present
// as at a date, and never one that follows the date.
func TestGridRowNowOfAWindowThatEndsLater(t *testing.T) {
	r := newRig(t)
	r.run(4 * 20)
	ask := func(at string, end time.Time) *float64 {
		t.Helper()
		var g gridOut
		path := fmt.Sprintf("/api/v1/clusters/demo/grid?kind=topic_end&key=clickstream&cols=4&from=%d&to=%d%s", t0.UnixMilli(), end.UnixMilli(), at)
		if status := r.get(path, &g); status != 200 || len(g.Rows) != 1 {
			t.Fatalf("%d %+v", status, g)
		}
		return g.Rows[0].Now
	}
	now := r.clk.Now()
	want := ask("", now)
	if want == nil {
		t.Fatal("no value now over a window that ends now")
	}
	for _, later := range []time.Duration{5 * time.Minute, 15 * time.Minute, 2 * time.Hour} {
		if got := ask("", now.Add(later)); got == nil || *got != *want {
			t.Errorf("a window that ends %v later: now is %v, not %v", later, deref(got), *want)
		}
	}
	date := now.Add(-6 * time.Minute)
	at := fmt.Sprintf("&at=%d", date.UnixMilli())
	want = ask(at, date)
	if want == nil {
		t.Fatal("no value now at a date")
	}
	if got := ask(at, date.Add(20*time.Minute)); got == nil || *got != *want {
		t.Errorf("at a date, a window that ends later: now is %v, not %v", deref(got), *want)
	}
}

// A last measure older than 15 minutes says nothing about now.
func TestGridRowNowSilent(t *testing.T) {
	r := newRig(t)
	r.run(4 * 20)
	r.clk.Advance(2 * time.Hour)
	var g gridOut
	path := fmt.Sprintf("/api/v1/clusters/demo/grid?kind=topic_end&key=clickstream&cols=4&from=%d&to=%d", t0.UnixMilli(), r.clk.Now().UnixMilli())
	if status := r.get(path, &g); status != 200 || len(g.Rows) != 1 {
		t.Fatalf("%d %+v", status, g)
	}
	if g.Rows[0].Cells[0] == nil || g.Rows[0].Now != nil {
		t.Errorf("cells %v, now %v: want a measured column and no now", g.Rows[0].Cells, deref(g.Rows[0].Now))
	}
}

// deref prints a value that may be unknown.
func deref(v *float64) any {
	if v == nil {
		return nil
	}
	return *v
}

func TestGridRefusals(t *testing.T) {
	r := newRig(t)
	r.run(4 * 10)
	win := fmt.Sprintf("&from=%d&to=%d", t0.UnixMilli(), t0.Add(10*time.Minute).UnixMilli())
	keys := strings.Repeat("&key=k", gridMaxKeys)
	for name, tc := range map[string]struct {
		path   string
		status int
	}{
		"unknown kind":        {"demo/grid?kind=start&key=a&cols=4", 400},
		"no kind":             {"demo/grid?key=a&cols=4", 400},
		"no selector":         {"demo/grid?kind=topic_end&cols=4", 400},
		"two selectors":       {"demo/grid?kind=end&topic=clickstream&key=a&cols=4", 400},
		"no cols":             {"demo/grid?kind=topic_end&key=a", 400},
		"zero cols":           {"demo/grid?kind=topic_end&key=a&cols=0", 400},
		"too many cols":       {fmt.Sprintf("demo/grid?kind=topic_end&key=a&cols=%d", gridMaxCols+1), 400},
		"201 keys":            {"demo/grid?kind=topic_end&cols=4" + keys + "&key=k", 400},
		"empty key":           {"demo/grid?kind=topic_end&key=&cols=4", 400},
		"topic of a total":    {"demo/grid?kind=topic_end&topic=clickstream&cols=4", 400},
		"unknown topic":       {"demo/grid?kind=end&topic=nothing&cols=4", 404},
		"unknown cluster":     {"nothing/grid?kind=topic_end&key=a&cols=4", 404},
		"no reading at a day": {"demo/grid?kind=end&topic=clickstream&cols=4&at=1000", 404},
	} {
		if status := r.get("/api/v1/clusters/"+tc.path+win, nil); status != tc.status {
			t.Errorf("%s: %d, want %d", name, status, tc.status)
		}
	}
	// A window that lasts less than a second (from and to in the same second) is refused: no win, it carries its own.
	if status := r.get("/api/v1/clusters/demo/grid?kind=topic_end&key=a&cols=4&from=5000&to=5999", nil); status != 400 {
		t.Errorf("empty window: %d, want 400", status)
	}
	// 200 keys are accepted.
	if status := r.get("/api/v1/clusters/demo/grid?kind=topic_end&cols=4"+keys+win, nil); status != 200 {
		t.Errorf("200 keys: %d", status)
	}
}

// The size of a partition is a point an hour and its readers a point when they change: a grid with a cell every 5 minutes
// reads each measure for what follows it, from the hour before the window if need be.
func TestGridOfTheSizeAndTheReadersOfAPartitionHoldsTheirMeasure(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	from, to := t0.Add(10*time.Minute), t0.Add(40*time.Minute)
	for _, kind := range []string{collector.KindPartBytes, collector.KindPartReaders} {
		var g gridOut
		path := fmt.Sprintf("/api/v1/clusters/demo/grid?kind=%s&topic=orders&cols=6&from=%d&to=%d", kind, from.UnixMilli(), to.UnixMilli())
		if status := r.get(path, &g); status != 200 || len(g.Rows) != 6 {
			t.Fatalf("%s: %d %+v", kind, status, g)
		}
		for _, row := range g.Rows {
			for i, c := range row.Cells {
				if c == nil || *c != *row.Cells[0] {
					t.Fatalf("%s %s: cell %d is %v, the measure of the start of the window is held", kind, row.Key, i, c)
				}
			}
		}
		if kind == collector.KindPartBytes && *g.Rows[0].Cells[0] <= 0 {
			t.Errorf("a partition of orders holds bytes, not %v", *g.Rows[0].Cells[0])
		}
		if kind == collector.KindPartReaders && *g.Rows[0].Cells[0] != 1 {
			t.Errorf("billing reads orders alone, not %v", *g.Rows[0].Cells[0])
		}
	}
}

// A measure holds until the next one and no longer than the hour of its recall and a slice: past that, nothing is known.
func TestAHeldMeasureStandsForWhatFollowsItAtMostAnHourAndASlice(t *testing.T) {
	pts := []series.Point{{T: 1000, V: 7}, {T: 1600, V: 8}, {T: 1600 + 10_000, V: 9}}
	got := hold(pts, 1000, 1600+10_000+600, heldFor)
	var times []int64
	for _, p := range got {
		times = append(times, p.T)
	}
	want := []int64{1000, 1300, 1600}
	for t := int64(1600); t < 1600+heldFor; t += 300 {
		if t != 1600 {
			want = append(want, t)
		}
	}
	want = append(want, 11_600, 11_900)
	if fmt.Sprint(times) != fmt.Sprint(want) {
		t.Errorf("times %v, want %v", times, want)
	}
	if got[0].V != 7 || got[2].V != 8 {
		t.Errorf("values %+v", got)
	}
}

// A measure that is not one (the readers were not known) ends the one before it and stands for nothing.
func TestAMeasureThatIsUnknownEndsTheHold(t *testing.T) {
	pts := []series.Point{{T: 0, V: 2}, {T: 600, V: -1}, {T: 1200, V: 2}}
	var times []int64
	for _, p := range hold(pts, 0, 1800, heldFor) {
		times = append(times, p.T)
	}
	if fmt.Sprint(times) != fmt.Sprint([]int64{0, 300, 1200, 1500}) {
		t.Errorf("held at %v, want 0 and 300, then 1200 and 1500", times)
	}
}

// The lowest value of a column is kept for the readers of a partition, the peak for the others.
func TestTheReadersOfAColumnAreTheLowestAndNotThePeak(t *testing.T) {
	pts := []CurvePoint{{T: 0, V: 1}, {T: 300, V: 0}, {T: 600, V: 1}, {T: 900, V: 1}}
	if low, peak := gridCells(pts, 0, 1200, 2, foldLow), gridCells(pts, 0, 1200, 2, foldPeak); *low[0] != 0 || *low[1] != 1 || *peak[0] != 1 {
		t.Errorf("low %v %v, peak %v", *low[0], *low[1], *peak[0])
	}
	got := curveOf([]series.Point{{T: 0, V: 1}, {T: 300, V: 0}, {T: 600, V: 1}, {T: 900, V: 1}}, foldLow, 0, 2)
	if len(got) != 2 || got[0].V != 0 || got[1].V != 1 {
		t.Errorf("curve %+v, want the trough in the first half", got)
	}
}

// A view at a date in the hour in progress holds the size of the hour before up to the last 5 minutes done: the point of
// the hour that is not finished is not read, what it will say is not yet known.
func TestAPastViewInTheHourInProgressHoldsTheMeasureBefore(t *testing.T) {
	r := newRig(t)
	r.run(4 * 100) // to 13:40, the sizes of 12:00 and of 13:00 are written
	at := t0.Add(90 * time.Minute)
	for _, kind := range []string{collector.KindPartBytes, collector.KindPartReaders} {
		var g gridOut
		path := fmt.Sprintf("/api/v1/clusters/demo/grid?kind=%s&topic=orders&cols=3&from=%d&to=%d&at=%d", kind, at.Add(-30*time.Minute).UnixMilli(), at.UnixMilli(), at.UnixMilli())
		if status := r.get(path, &g); status != 200 || len(g.Rows) != 6 {
			t.Fatalf("%s: %d %+v", kind, status, g)
		}
		for _, c := range g.Rows[0].Cells {
			if c == nil {
				t.Errorf("%s: a hole in %v at 13:30, the hour is held", kind, g.Rows[0].Cells)
				break
			}
		}
	}
}

func TestGridGrowthOfTheDiskOfABrokerIsSignedAndOfBrokerDiskOnly(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	win := fmt.Sprintf("&from=%d&to=%d", t0.UnixMilli(), t0.Add(40*time.Minute).UnixMilli())
	var g gridOut
	if status := r.get("/api/v1/clusters/demo/grid?kind=broker_disk&key=1&by=growth&cols=4"+win, &g); status != 200 || len(g.Rows) != 1 {
		t.Fatalf("%d %+v", status, g)
	}
	var plain gridOut
	r.get("/api/v1/clusters/demo/grid?kind=broker_disk&key=1&cols=4"+win, &plain)
	last := func(cells []*float64) float64 {
		for i := len(cells) - 1; i >= 0; i-- {
			if cells[i] != nil {
				return *cells[i]
			}
		}
		return 0
	}
	sum := 0.0
	for _, c := range g.Rows[0].Cells {
		if c != nil {
			sum += *c
		}
	}
	// The columns added up are the last value of the period minus the last before it (the first of the first column here).
	if first := plain.Rows[0].Cells[0]; first == nil || sum < 0 || sum > last(plain.Rows[0].Cells) {
		t.Errorf("growth %v, disk %v", sum, plain.Rows[0].Cells)
	}
	for _, q := range []string{"kind=topic_end&key=clickstream&by=growth", "kind=broker_disk&key=1&by=size"} {
		if status := r.get("/api/v1/clusters/demo/grid?"+q+"&cols=4"+win, nil); status != 400 {
			t.Errorf("%s: %d, want 400", q, status)
		}
	}
}
