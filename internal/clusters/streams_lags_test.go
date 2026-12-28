package clusters

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"koncierge/internal/series"
	"koncierge/internal/streams"
)

func lagApp() *streams.Application {
	return &streams.Application{
		Name:          "app",
		Subtopologies: []streams.Subtopology{{Index: 0}, {Index: 1, Reads: "a-r-repartition"}},
		Sources:       []streams.Source{{Topic: "in1"}, {Topic: "in2"}},
	}
}

// lagSeries lays readings by topic and date (s) in the columns of the application of lagApp, from start.
func lagSeries(start int64, lags map[string]map[int64]int64) *streamsSeries {
	out := &streamsSeries{start: start, apps: map[string]map[string]*streamsColumn{}}
	for topic, m := range lags {
		for t, v := range m {
			out.add(map[string]bool{"app": true}, "app|"+topic, series.Block{Start: t, Step: int32(streamsSlot), Vals: []int64{v}}, false)
		}
	}
	return out
}

func TestStreamsSubLagsRisingNeedsAThousandAndTheDoubleOfTheStart(t *testing.T) {
	h := int64(3600)
	lags := map[string]map[int64]int64{
		"in1":             {0: 100, h: 800, 2 * h: 1500},
		"in2":             {0: 100, h: 100, 2 * h: 100},
		"a-r-repartition": {0: 5000, h: 5100, 2 * h: 5200},
	}
	got := streamsSubLagsFrom(lagApp(), lagSeries(0, lags))
	if !got[0].Known || got[0].First != 200 || got[0].Now != 1600 || !got[0].Rising {
		t.Fatalf("sub-topology 0 (the sum of its two sources): %+v", got[0])
	}
	if got[1].Rising {
		t.Fatalf("5000 to 5200 is not double: %+v", got[1])
	}
	if streamsRising(0, 999) || !streamsRising(0, 1000) || streamsRising(600, 1100) {
		t.Fatal("the rule is: at least 1000 and at least double the start")
	}
}

func TestStreamsSubLagsAHoleIsNotZeroAndNoLagIsUnknown(t *testing.T) {
	lags := map[string]map[int64]int64{"in1": {0: 10, 3600: 20}, "in2": {0: 5}}
	got := streamsSubLagsFrom(lagApp(), lagSeries(0, lags))
	if got[0].First != 15 || got[0].Now != 15 || got[0].Rising {
		t.Fatalf("a date where one source has no lag is left out: %+v", got[0])
	}
	if got[1].Known || got[1].lastAt != 0 {
		t.Fatalf("a sub-topology with no lag at all is unknown, never 0: %+v", got[1])
	}
}

func TestStreamsLagsAgedKnowsNothingOfTheNowOfAStaleCurve(t *testing.T) {
	const now = int64(10_000_000)
	mk := func(age int64) []streamsSubLag {
		return []streamsSubLag{{Known: true, lastAt: now - age, First: 100, Now: 5000, Rising: true}}
	}
	fresh := mk(streamsLagStaleMs)
	streamsLagsAged(fresh, now)
	if !fresh[0].NowKnown || fresh[0].Now != 5000 || !fresh[0].Rising {
		t.Fatalf("two steps old is still now: %+v", fresh[0])
	}
	stale := mk(streamsLagStaleMs + 1)
	streamsLagsAged(stale, now)
	if stale[0].NowKnown || stale[0].Now != 0 || stale[0].Rising || !stale[0].Known {
		t.Fatalf("older than two steps: now unknown, the step still known: %+v", stale[0])
	}
}

// The blocks of the lags are walked once for all the applications, and each goes to its own.
func TestStreamsLagsReadWalksTheBlocksOnceForAllTheApplications(t *testing.T) {
	apps := []streams.Application{{Name: "orders"}, {Name: "orders-enricher"}, {Name: "billing"}}
	walks := 0
	got := streamsLagsRead(func(f func(string, series.Block)) {
		walks++
		f("orders|in", series.Block{})
		f("orders-enricher|in2", series.Block{})
		f("other|in", series.Block{})
	}, apps, 0)
	if walks != 1 || len(got.apps["orders"]) != 1 || got.apps["orders"]["in"] == nil || got.apps["orders-enricher"]["in2"] == nil || len(got.apps["billing"]) != 0 || len(got.apps) != 2 {
		t.Fatalf("%d walks: %v", walks, got.apps)
	}
}

// Only the series of the topics the sub-topologies read are asked for, and none without application.
func TestStreamsLagKeysAreTheExactSeriesRead(t *testing.T) {
	apps := []streams.Application{{Name: "a", Subtopologies: []streams.Subtopology{{Index: 0}, {Index: 1, Reads: "a-rep"}}, Sources: []streams.Source{{Topic: "in"}, {Topic: "in2"}}}}
	got := streamsLagKeys(apps)
	if len(got) != 3 || got[0] != "a|in" || got[1] != "a|in2" || got[2] != "a|a-rep" {
		t.Fatalf("%v", got)
	}
	if len(streamsLagKeys(nil)) != 0 {
		t.Fatal("no application, no key")
	}
}

// W1/W2: each sub-topology is served with `rising` and `now_known`, and a curve not read now is never said rising: the
// screen takes the judgement of the server and does not make its own.
func TestStreamsEverySubLagIsServedRisingAndNowKnownAndNeverRisingUnlessKnownNow(t *testing.T) {
	const h = int64(3600)
	now := 10 * h * 1000
	lags := map[string]map[int64]int64{
		"in1":             {8 * h: 100, 9 * h: 800, 10 * h: 1500},
		"in2":             {8 * h: 0, 9 * h: 0, 10 * h: 0},
		"a-r-repartition": {0: 100, h: 900, 2 * h: 5000}, // rises, but the last point is 8 hours old
	}
	subs := streamsSubLagsFrom(lagApp(), lagSeries(0, lags))
	streamsLagsAged(subs, now)
	raw, err := json.Marshal(subs)
	if err != nil {
		t.Fatal(err)
	}
	var got []map[string]any
	if err := json.Unmarshal(raw, &got); err != nil || len(got) != 2 {
		t.Fatalf("%v %s", err, raw)
	}
	for i, s := range got {
		if _, ok := s["rising"].(bool); !ok {
			t.Errorf("sub-topology %d serves no rising: %v", i, s)
		}
		if _, ok := s["now_known"].(bool); !ok {
			t.Errorf("sub-topology %d serves no now_known: %v", i, s)
		}
		if s["now_known"] == false && s["rising"] == true {
			t.Errorf("sub-topology %d is said rising and not known now: %v", i, s)
		}
	}
	if got[0]["now_known"] != true || got[0]["rising"] != true {
		t.Errorf("the curve read now that rises: %v", got[0])
	}
	if got[1]["now_known"] != false || got[1]["rising"] != false {
		t.Errorf("the curve that stopped: %v", got[1])
	}
}

// A slot where one topic of a step has no lag has no lag; the age of a step is the worst of those its topics have.
func TestStreamsSeriesKeepsTheHolesAndTheWorstAge(t *testing.T) {
	s := lagSeries(0, map[string]map[int64]int64{"in1": {0: 10, 300: 20}, "in2": {0: 5}})
	for topic, ages := range map[string][]int64{"in1": {30, series.Missing}, "in2": {90, 40}} {
		s.add(map[string]bool{"app": true}, "app|"+topic, series.Block{Start: 0, Step: 300, Vals: ages}, true)
	}
	app := lagApp()
	sums, ages := streamsSubLagSums(app, s.of("app")), streamsSubAges(app, s.of("app"))
	if sums[0][0] != 15 || sums[0][1] != series.Missing || sums[0][2] != series.Missing {
		t.Fatalf("lag: %v", sums[0][:3])
	}
	if ages[0][0] != 90 || ages[0][1] != 40 || ages[0][2] != series.Missing {
		t.Fatalf("age: %v", ages[0][:3])
	}
	if streamsAny(sums[1]) || streamsAny(ages[1]) {
		t.Fatal("a repartition never read is unknown, never 0")
	}
}

// A cell of the day without a reading is null, never 0, and holds the largest of its readings otherwise.
func TestStreamsDayKeepsTheHoles(t *testing.T) {
	const at = int64(90000) // the grid of 900 s over 24 h ends at 90900, its first cell starts at 4500
	col, none := streamsMissing(), streamsMissing()
	col[15], col[16], col[21] = 7, 9, 0 // 4500, 4800, 6300
	g := streamsGridOf(col, none, 0, at, streamsListDay)
	if g.From != 4500_000 || g.Step != 900 || len(g.Lag) != 96 || len(g.Behind) != 96 {
		t.Fatalf("grid: %d %d %d", g.From, g.Step, len(g.Lag))
	}
	if g.Lag[0] == nil || *g.Lag[0] != 9 || g.Lag[1] != nil || g.Lag[2] == nil || *g.Lag[2] != 0 || g.Behind[0] != nil {
		t.Fatalf("cells: %v %v %v", g.Lag[0], g.Lag[1], g.Lag[2])
	}
	if empty := streamsGridOf(nil, nil, 0, at, streamsSheetDay); len(empty.Lag) != 288 || empty.Lag[287] != nil {
		t.Fatalf("no column: %+v", empty)
	}

	r := streamsRig(t)
	if !r.c.streamsPass(r.ctx) {
		t.Fatal("pass")
	}
	type grids struct {
		Day   *streamsGrid `json:"day"`
		Hours *streamsGrid `json:"hours"`
	}
	var l struct{ Items []grids }
	r.get("/api/v1/clusters/demo/streams", &l)
	var o struct {
		grids
		Lags []grids `json:"lags"`
	}
	r.get("/api/v1/clusters/demo/streams/orders-enricher", &o)
	if len(l.Items) != 3 || l.Items[2].Day == nil || len(l.Items[2].Day.Lag) != 96 || len(l.Items[2].Hours.Lag) != 90 {
		t.Fatalf("list: %+v", l.Items)
	}
	if o.Day == nil || len(o.Day.Lag) != 288 || len(o.Hours.Lag) != 360 || len(o.Lags) != 2 || o.Lags[0].Day == nil || len(o.Lags[1].Hours.Behind) != 360 || o.Day.Lag[286] == nil {
		t.Fatalf("sheet: %+v", o.Day)
	}
	// the ages of the series reach the sheet, in seconds
	oldest := int64(0)
	for _, v := range o.Day.Behind {
		if v != nil {
			oldest = max(oldest, *v)
		}
	}
	if oldest != 585 {
		t.Fatalf("behind of the day: %d", oldest)
	}
	var past struct {
		grids
		Lags []grids `json:"lags"`
	}
	r.get(fmt.Sprintf("/api/v1/clusters/demo/streams/orders-enricher?at=%d", r.clk.Now().Add(-5*time.Minute).UnixMilli()), &past)
	if past.Day != nil || past.Hours != nil || past.Lags != nil {
		t.Fatalf("at a date: %+v", past.Day)
	}
}

// A date where a step that has a lag misses it is left out of the curve of the application, its age too.
func TestStreamsHoursLeaveOutADateWithAMissingStep(t *testing.T) {
	col := func(v ...int64) []int64 {
		out := streamsMissing()
		copy(out, v)
		return out
	}
	lags := [][]int64{col(1, 2), col(10, series.Missing), col()}
	ages := [][]int64{col(30, 40), col(50, 60), col()}
	lag, behind := streamsAppColumns(lags, ages)
	if lag[0] != 11 || behind[0] != 50 || lag[1] != series.Missing || behind[1] != series.Missing || lag[2] != series.Missing {
		t.Fatalf("columns: %v %v", lag[:3], behind[:3])
	}
	g := streamsGridOf(lag, behind, 0, 3600, streamsSheetHours)
	if i := len(g.Lag) - 2; g.Lag[i] == nil || *g.Lag[i] != 11 || *g.Behind[i] != 50 || g.Lag[i+1] != nil {
		t.Fatalf("hours: %v", g.Lag[i:])
	}
}

// The list of 48 applications of 3 steps stays under 400 kB uncompressed, the series under 160 kB of them.
func TestStreamsListOf48ApplicationsStaysUnder400KB(t *testing.T) {
	app := &streams.Application{Name: "orders-enrichment-and-scoring-application",
		Subtopologies: []streams.Subtopology{{Index: 0, Stores: []string{"a", "b"}}, {Index: 1, Reads: "r1", Stores: []string{"c"}}, {Index: 2, Reads: "r2"}},
		Sources:       []streams.Source{{Topic: "orders-enrichment-input-events", LagKnown: true}},
		Repartitions:  []streams.Repartition{{Topic: "r1", LagKnown: true}, {Topic: "r2", LagKnown: true}},
		Stores:        []streams.Store{{Name: "a"}, {Name: "b"}, {Name: "c"}},
	}
	col := streamsMissing()
	for i := range col {
		col[i] = 9_999_999 // ten thousand messages to ten million, and ages of months
	}
	lag, behind, behindMs, rate := int64(999_999_999), int64(99_999_999), int64(99_999_999), 123456.789
	day := streamsGridOf(col, col, 0, int64(streamsSlots-1)*streamsSlot, streamsListDay)
	hours := streamsGridOf(col, col, 0, int64(streamsSlots-1)*streamsSlot, streamsListHours)
	hole := streamsGridOf(col, col, 0, int64(streamsSlots-1)*streamsSlot, streamsListHours)
	if len(hole.Lag) != 90 || hole.Lag[89] == nil {
		t.Fatalf("not full: %v", hole.Lag)
	}
	items := make([]streamItem, 48)
	for i := range items {
		items[i] = streamItem{Name: app.Name, Confidence: streams.Certain, Basis: streams.BasisAssignor, State: "Stable", Members: 24, Subtopologies: 3, Stores: 3,
			Sources: []string{app.Sources[0].Topic}, Written: []string{"orders-enrichment-output"}, WrittenSeen: true, Lag: lag, LagKnown: true,
			BehindMs: &behindMs, Read: &rate, Produced: &rate, Steps: streamCardStepsOf(nil, app), Day: day, Hours: hours,
			Instances: &streamCardInstances{Known: true, Items: slices.Repeat([]streamCardInstance{{ID: "orders-enrichment-instance-01", Host: "host-01.example.internal"}}, 8)},
			KeptTotal: &behind, Checks: []streamCheckView{}}
	}
	size := func(v any) int {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return len(b)
	}
	curves, all := 48*(size(day)+size(hours)), size(items)
	t.Logf("48 applications: %d bytes, %d of series", all, curves)
	if all >= 400_000 || curves > 160_000 {
		t.Errorf("48 applications: %d bytes, %d of series", all, curves)
	}
}

// A grid allocates for the values it keeps, not for every slot of the column.
func TestStreamsGridAllocatesByCellNotBySlot(t *testing.T) {
	col := streamsMissing()
	for i := range col {
		col[i] = 1
	}
	if n := testing.AllocsPerRun(5, func() { streamsGridOf(col, col, 0, int64(streamsSlots-1)*streamsSlot, streamsSheetDay) }); n > 2*float64(streamsSheetDay.cells)+10 {
		t.Fatalf("%v allocations", n)
	}
}
