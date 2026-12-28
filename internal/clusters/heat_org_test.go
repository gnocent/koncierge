package clusters

import (
	"fmt"
	"math"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/series"
	"koncierge/internal/sim"
	"koncierge/internal/source"
)

type orgOut struct {
	Live       bool    `json:"live"`
	Of         string  `json:"of"`
	By         string  `json:"by"`
	Unit       string  `json:"unit"`
	From       int64   `json:"from"`
	Step       float64 `json:"step"`
	Cols       int     `json:"cols"`
	Estimated  bool    `json:"estimated"`
	Total      int     `json:"total"`
	ComputedAt int64   `json:"computed_at"`
	Rows       []struct {
		Name    string     `json:"name"`
		Cells   []*float64 `json:"cells"`
		Mean    float64    `json:"mean"`
		Topics  int        `json:"topics"`
		RateRef *float64   `json:"rate_ref"`
		Usual   any        `json:"usual"`
		State   string     `json:"state"`
		Now     *float64   `json:"now"`

		Behind    []*float64 `json:"behind"`
		BehindNow *float64   `json:"behind_now"`
	} `json:"rows"`
	Rest *struct {
		Count   int        `json:"count"`
		Cells   []*float64 `json:"cells"`
		RateRef *float64   `json:"rate_ref"`
		Now     *float64   `json:"now"`
		Behind  []*float64 `json:"behind"`
	} `json:"rest"`
}

// orgGrid reads the grid over the 40 minutes that the rig has run, in 8 columns.
func orgGrid(t *testing.T, r *rig, query string) (orgOut, int) {
	t.Helper()
	var out orgOut
	status := r.get(fmt.Sprintf("/api/v1/clusters/demo/org-heat?cols=8&from=%d&to=%d&%s", t0.UnixMilli(), t0.Add(40*time.Minute).UnixMilli(), query), &out)
	return out, status
}

func TestOrgHeatHoldsTheColumnsOfThePeriodForEachTopic(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	g, status := orgGrid(t, r, "of=topics&by=produced")
	if status != 200 || g.Of != "topics" || g.By != "produced" || g.Unit != "msg" || g.Cols != 8 || g.Step != 300 || g.From != t0.Unix() || !g.Live {
		t.Fatalf("%d %+v", status, g)
	}
	if g.Total < 3 || len(g.Rows) == 0 || g.Rest != nil {
		t.Fatalf("%d topics, %d rows, rest %+v", g.Total, len(g.Rows), g.Rest)
	}
	// The rows come by their mean, the greatest first; clickstream produces 60 msg/s.
	for i, row := range g.Rows {
		if len(row.Cells) != 8 || (i > 0 && row.Mean > g.Rows[i-1].Mean) {
			t.Errorf("row %d: %+v", i, row)
		}
	}
	var clicks []*float64
	for _, row := range g.Rows {
		if row.Name == "clickstream" {
			clicks = row.Cells
		}
	}
	if clicks == nil {
		t.Fatalf("no clickstream in %+v", g.Rows)
	}
	for _, c := range clicks[1:7] { // nothing before the first slice, so no speed in the first column
		if c == nil || *c < 54 || *c > 66 {
			t.Errorf("clickstream produces 60 msg/s, not %v", c)
		}
	}
}

func TestOrgHeatAddsUpTheTopicsOfAFamilyAndFoldsTheOthersPast48(t *testing.T) {
	r := newRig(t)
	for i := range 60 {
		if err := r.sim.CreateTopic(sim.TopicSpec{Name: fmt.Sprintf("fam%02d.events", i), Partitions: 1, RF: 3, RateMsgsPerSec: float64(10 + i)}); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"duo.x.a", "duo.x.b"} {
		if err := r.sim.CreateTopic(sim.TopicSpec{Name: name, Partitions: 2, RF: 3, RateMsgsPerSec: 30}); err != nil {
			t.Fatal(err)
		}
	}
	r.run(4 * 40)
	// 62 topics beyond the three of the preset: 48 rows, the others in one that holds their maximum.
	topics, status := orgGrid(t, r, "of=topics&by=produced")
	if status != 200 || len(topics.Rows) != 48 || topics.Rest == nil || topics.Rest.Count != topics.Total-48 {
		t.Fatalf("%d: %d rows, %+v of %d", status, len(topics.Rows), topics.Rest, topics.Total)
	}
	measured := 0
	for _, c := range topics.Rest.Cells {
		if c != nil {
			measured++
		}
	}
	if measured < 6 {
		t.Errorf("the row of the others has %d columns with a measure", measured)
	}
	// The folded row says the greatest "now" of those it folds: the rows drawn are the other 48.
	drawn := map[string]bool{}
	for _, row := range topics.Rows {
		drawn[row.Name] = true
	}
	greatest := 0.0
	for name, f := range listFigures(t, r, "topics") {
		if !drawn[name] && f.Rate != nil {
			greatest = max(greatest, *f.Rate)
		}
	}
	if topics.Rest.Now == nil || math.Abs(*topics.Rest.Now-greatest) > 1e-9 {
		t.Errorf("rest now %v, want %v", deref(topics.Rest.Now), greatest)
	}
	// A family is the sum of its topics, column by column.
	fams, status := orgGrid(t, r, "of=families&by=produced&q=duo.x")
	if status != 200 || len(fams.Rows) != 1 || fams.Rows[0].Name != "duo.x" || fams.Rows[0].Topics != 2 {
		t.Fatalf("%d %+v", status, fams)
	}
	parts, _ := orgGrid(t, r, "of=topics&by=produced&family=duo.x")
	if len(parts.Rows) != 2 {
		t.Fatalf("%+v", parts.Rows)
	}
	for i, c := range fams.Rows[0].Cells {
		a, b := parts.Rows[0].Cells[i], parts.Rows[1].Cells[i]
		if (c == nil) != (a == nil) || c != nil && math.Abs(*c-*a-*b) > 1e-9 {
			t.Errorf("column %d: %v is not %v + %v", i, c, a, b)
		}
	}
}

func TestOrgHeatACounterThatGoesBackHasNoSpeedThere(t *testing.T) {
	var k orgKeyRun
	pts := []series.Point{{T: 0, V: 0}, {T: 300, V: 3000}, {T: 600, V: 6000}, {T: 900, V: 100}, {T: 1200, V: 1600}}
	k.feed(pts, 0, 1500, 5, true)
	cells, has := k.cells(true)
	want := []float64{0, 10, 10, 0, 5}
	wantHas := []bool{false, true, true, false, true}
	for i := range cells {
		if has[i] != wantHas[i] || has[i] && cells[i] != want[i] {
			t.Errorf("column %d: %v %v, want %v %v", i, cells[i], has[i], want[i], wantHas[i])
		}
	}
	// A point read twice (the block in progress repeats the ones stored) counts once.
	var again orgKeyRun
	again.feed(pts, 0, 1500, 5, true)
	again.feed(pts, 0, 1500, 5, true)
	if c2, _ := again.cells(true); fmt.Sprint(c2) != fmt.Sprint(cells) {
		t.Errorf("read twice: %v, once %v", c2, cells)
	}
	// A value keeps its peak.
	var g orgKeyRun
	g.feed([]series.Point{{T: 10, V: 5}, {T: 20, V: 9}, {T: 30, V: 7}}, 0, 300, 1, false)
	if c, _ := g.cells(false); c[0] != 9 {
		t.Errorf("peak: %v", c)
	}
}

func TestOrgHeatTheSizeIsAValueAndTheLagCarriesTheRateOfTheRow(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	size, status := orgGrid(t, r, "of=topics&by=size")
	if status != 200 || size.Unit != "bytes" || len(size.Rows) == 0 || size.Rows[0].RateRef != nil {
		t.Fatalf("%d %+v", status, size)
	}
	lag, status := orgGrid(t, r, "of=topics&by=lag")
	if status != 200 || lag.Unit != "msg" || len(lag.Rows) == 0 {
		t.Fatalf("%d %+v", status, lag)
	}
	for _, row := range lag.Rows {
		if row.RateRef == nil || *row.RateRef < 0 {
			t.Errorf("%s: rate_ref %v", row.Name, row.RateRef)
		}
	}
	read, status := orgGrid(t, r, "of=topics&by=read")
	if status != 200 || len(read.Rows) == 0 || read.Rows[0].RateRef != nil {
		t.Fatalf("%d %+v", status, read)
	}
}

// The delay alone, and the lag without the rate that the commits give.
func TestOrgHeatTheDelayAndTheLagWithoutItsRate(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	lag, status := orgGrid(t, r, "of=topics&by=lag")
	if status != 200 || len(lag.Rows) == 0 {
		t.Fatalf("%d %+v", status, lag)
	}
	plain, status := orgGrid(t, r, "of=topics&by=lag&rate_ref=false")
	if status != 200 || len(plain.Rows) != len(lag.Rows) {
		t.Fatalf("%d %+v", status, plain)
	}
	behind := map[string][]*float64{}
	for i, row := range plain.Rows {
		if row.RateRef != nil {
			t.Errorf("%s: a rate_ref with rate_ref=false", row.Name)
		}
		if fmt.Sprint(row.Name, derefs(row.Cells), derefs(row.Behind)) != fmt.Sprint(lag.Rows[i].Name, derefs(lag.Rows[i].Cells), derefs(lag.Rows[i].Behind)) {
			t.Errorf("%s: cells or behind differ without the rate", row.Name)
		}
		behind[row.Name] = row.Behind
	}
	got, status := orgGrid(t, r, "of=topics&by=behind")
	if status != 200 || got.Unit != "s" || len(got.Rows) == 0 {
		t.Fatalf("%d %+v", status, got)
	}
	for _, row := range got.Rows {
		if row.RateRef != nil || fmt.Sprint(derefs(row.Cells)) != fmt.Sprint(derefs(behind[row.Name])) {
			t.Errorf("%s: %v, the lag says %v", row.Name, derefs(row.Cells), derefs(behind[row.Name]))
		}
	}
	for query, want := range map[string]int{"of=families&by=behind": 200, "of=groups&by=behind": 400, "of=topics&by=lag&rate_ref=no": 400} {
		if _, status := orgGrid(t, r, query); status != want {
			t.Errorf("%s: %d", query, status)
		}
	}
}

// The curve of a topic is coloured by the age that its tile says: a group that stopped long ago does not make it late while another one reads.
func TestTheDelayOfATopicLeavesOutTheStoppedGroupsBesideAReader(t *testing.T) {
	in := diag.Input{
		Topology: &source.Topology{Groups: []source.Group{{Name: "reads", Members: []source.Member{{}}}, {Name: "stopped"}}},
		Lags: []diag.GroupLag{
			{Group: "reads", Topic: "a"}, {Group: "stopped", Topic: "a", Lag: 9},
			{Group: "stopped", Topic: "b", Lag: 9}, // nobody else reads it: its delay is that of the topic
			{Group: "gone", Topic: "a", Lag: 9},    // not in the topology any more: nobody reads in it either
		},
	}
	if got := besideReaders(in); fmt.Sprint(got) != "map[gone|a:true stopped|a:true]" {
		t.Errorf("left out: %v", got)
	}
}

func derefs(cells []*float64) []float64 {
	out := make([]float64, len(cells))
	for i, c := range cells {
		out[i] = -1
		if c != nil {
			out[i] = *c
		}
	}
	return out
}

func TestOrgHeatBytesAreEstimatedAndOfTheBytesOfTheMessages(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	msgs, _ := orgGrid(t, r, "of=topics&by=produced&q=clickstream")
	bytes, status := orgGrid(t, r, "of=topics&by=produced&q=clickstream&unit=bytes")
	if status != 200 || !bytes.Estimated || bytes.Unit != "bytes" || len(bytes.Rows) != 1 || len(msgs.Rows) != 1 {
		t.Fatalf("%d %+v", status, bytes)
	}
	// Bytes a second are the messages a second times one size of message.
	size := 0.0
	for i, c := range bytes.Rows[0].Cells {
		if c == nil || msgs.Rows[0].Cells[i] == nil || *msgs.Rows[0].Cells[i] == 0 {
			continue
		}
		ratio := *c / *msgs.Rows[0].Cells[i]
		if size == 0 {
			size = ratio
		}
		if ratio < 1 || math.Abs(ratio-size) > 1e-6*size {
			t.Errorf("column %d: %v bytes for %v msg/s", i, *c, *msgs.Rows[0].Cells[i])
		}
	}
	if size == 0 {
		t.Error("no column has a measure")
	}
	// The mean size is known of the present only.
	var none orgOut
	if st := r.get(fmt.Sprintf("/api/v1/clusters/demo/org-heat?of=topics&by=produced&unit=bytes&cols=8&at=%d", t0.Add(20*time.Minute).UnixMilli()), &none); st != 400 {
		t.Errorf("bytes a second in the past: %d", st)
	}
}

func TestOrgHeatRefusesWhatItDoesNotKnowAndFollowsTheFilters(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	for query, want := range map[string]int{
		"of=topics&by=produced":              200,
		"of=groups&by=produced":              400,
		"of=topics&by=speed":                 400,
		"of=topics&by=produced&unit=lines":   400,
		"of=topics&by=produced&team=nobody":  200,
		"of=topics&by=produced&tag=nothing":  200,
		"of=topics&by=produced&q=zzzzzzzzzz": 200,
	} {
		if _, status := orgGrid(t, r, query); status != want {
			t.Errorf("%s: %d, want %d", query, status, want)
		}
	}
	if st := r.get("/api/v1/clusters/demo/org-heat?of=topics&by=produced", nil); st != 400 {
		t.Errorf("without columns: %d", st)
	}
	// Nothing lets through: no rows, no row of the others.
	for _, query := range []string{"team=nobody", "tag=nothing", "q=zzzzzzzzzz", "family=nofamily"} {
		g, _ := orgGrid(t, r, "of=topics&by=produced&"+query)
		if g.Total != 0 || len(g.Rows) != 0 || g.Rest != nil {
			t.Errorf("%s: %+v", query, g)
		}
	}
	// A name and a family narrow the rows.
	g, _ := orgGrid(t, r, "of=topics&by=produced&q=click")
	if len(g.Rows) != 1 || g.Rows[0].Name != "clickstream" {
		t.Errorf("q=click: %+v", g.Rows)
	}
}

// Live, the slice in progress of a counter holds the last measure taken in it: it is the speed of the time it has lasted, not of a whole
// slice, so that the last column and the figure at the right do not rise and fall with the clock.
func TestOrgHeatTheSliceInProgressIsReadAsTheTimeItHasLasted(t *testing.T) {
	r := newRig(t)
	// 42 minutes: the slice in progress began at the 40th and has lasted two, `to` does not fall on 300 s.
	r.run(4 * 42)
	now := r.clk.Now()
	var g orgOut
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/org-heat?of=topics&by=produced&q=clickstream&cols=8&from=%d&to=%d", now.Add(-40*time.Minute).UnixMilli(), now.UnixMilli()), &g); status != 200 || len(g.Rows) != 1 {
		t.Fatalf("%d %+v", status, g)
	}
	cells := g.Rows[0].Cells
	for i, c := range cells[:7] {
		if c == nil || *c < 54 || *c > 66 {
			t.Errorf("column %d: clickstream produces 60 msg/s, not %v", i, c)
		}
	}
	// Counted as a whole slice, two minutes of messages over five would give 24.
	if last := cells[7]; last == nil || *last < 54 || *last > 66 {
		t.Errorf("the slice in progress: %v, want about 60 msg/s", last)
	}
}

// The rate that turns a lag into a delay is the mean read rate of the row over the period: that of the same row read by `by=read`.
func TestOrgHeatTheRateOfALagRowIsTheMeanOfWhatIsRead(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	lag, _ := orgGrid(t, r, "of=topics&by=lag")
	read, _ := orgGrid(t, r, "of=topics&by=read")
	means := map[string]float64{}
	for _, row := range read.Rows {
		means[row.Name] = row.Mean
	}
	checked := 0
	for _, row := range lag.Rows {
		if row.RateRef == nil || *row.RateRef == 0 {
			continue
		}
		want, ok := means[row.Name]
		if !ok || math.Abs(*row.RateRef-want) > 0.05*want {
			t.Errorf("%s: rate_ref %v, the mean read %v", row.Name, *row.RateRef, want)
		}
		checked++
	}
	if checked == 0 {
		t.Fatalf("no row of lag has a rate to check: %+v", lag.Rows)
	}
}

// Past 48 rows the row of the others has the mean read rate of the rows it folds, which tells its lag as a delay.
func TestOrgHeatTheFoldedRowOfALagHasItsOwnRate(t *testing.T) {
	r := newRig(t)
	names := make([]string, 60)
	for i := range names {
		names[i] = fmt.Sprintf("fam%02d.events", i)
		if err := r.sim.CreateTopic(sim.TopicSpec{Name: names[i], Partitions: 1, RF: 3, RateMsgsPerSec: float64(10 + i)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "reader-of-all", Topics: names}); err != nil {
		t.Fatal(err)
	}
	r.run(4 * 40)
	g, status := orgGrid(t, r, "of=topics&by=lag&q=fam")
	if status != 200 || len(g.Rows) != 48 || g.Rest == nil || g.Rest.Count != 12 {
		t.Fatalf("%d: %d rows, rest %+v", status, len(g.Rows), g.Rest)
	}
	if g.Rest.RateRef == nil || *g.Rest.RateRef <= 0 {
		t.Errorf("the others have no rate: %+v", g.Rest)
	}
	for _, by := range []string{"lag", "growth"} {
		g, status = orgGrid(t, r, "of=topics&q=fam&rows=56&by="+by)
		if status != 200 || len(g.Rows) != 56 || g.Rest == nil || g.Rest.Count != 4 {
			t.Errorf("%s, rows=56: %d: %d rows, rest %+v", by, status, len(g.Rows), g.Rest)
		}
	}
	for _, rows := range []string{"0", "201"} {
		if _, status := orgGrid(t, r, "of=topics&by=lag&rows="+rows); status != 400 {
			t.Errorf("rows=%s: %d", rows, status)
		}
	}
}

// What a topic usually produces comes with its row, for what is produced in messages, and for nothing else.
func TestOrgHeatTheUsualOfATopicComesWithItsRowForWhatIsProduced(t *testing.T) {
	r := usualRig(t)
	r.run(9)
	r.get("/api/v1/clusters/demo/org-heat?of=topics&by=produced&cols=8", nil) // starts the pass in the background
	r.c.bgWG.Wait()
	var g orgOut
	if status := r.get("/api/v1/clusters/demo/org-heat?of=topics&by=produced&cols=8", &g); status != 200 {
		t.Fatalf("%d", status)
	}
	var found bool
	for _, row := range g.Rows {
		if row.Name == "orders" {
			found = true
			if row.Usual == nil {
				t.Errorf("orders has a usual and the row has none")
			}
		} else if row.Usual != nil {
			t.Errorf("%s has no series, and a usual: %v", row.Name, row.Usual)
		}
	}
	if !found {
		t.Fatalf("no row for orders: %+v", g.Rows)
	}
	for _, query := range []string{"of=topics&by=produced&unit=bytes", "of=topics&by=read", "of=topics&by=lag", "of=families&by=produced"} {
		var other orgOut
		r.get("/api/v1/clusters/demo/org-heat?cols=8&"+query, &other)
		for _, row := range other.Rows {
			if row.Usual != nil {
				t.Errorf("%s: %s has a usual", query, row.Name)
			}
		}
	}
}

// The groups: a row each, what it reads (its pairs added up) or its lag, and the rate that turns the lag into a delay is its own read rate.
func TestOrgHeatOfTheGroupsReadAndLag(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	read, status := orgGrid(t, r, "of=groups&by=read")
	if status != 200 || read.Of != "groups" || read.Total < 2 || len(read.Rows) == 0 {
		t.Fatalf("%d %+v", status, read)
	}
	var click float64
	for _, row := range read.Rows {
		if row.Name == "clickstream-agg" {
			click = row.Mean
		}
	}
	// clickstream-agg reads about 30 msg/s of the 60 that clickstream is written at.
	if click < 15 || click > 45 {
		t.Errorf("clickstream-agg reads %v msg/s", click)
	}
	lag, status := orgGrid(t, r, "of=groups&by=lag")
	if status != 200 || len(lag.Rows) == 0 {
		t.Fatalf("lag: %d %+v", status, lag)
	}
	for _, row := range lag.Rows {
		if row.Name == "clickstream-agg" && (row.RateRef == nil || math.Abs(*row.RateRef-click) > 0.05*click) {
			t.Errorf("rate_ref of its lag %v, its read %v", row.RateRef, click)
		}
	}
	// A name narrows the rows, and a size is not a measure of a group.
	one, _ := orgGrid(t, r, "of=groups&by=read&q=clickstream")
	if len(one.Rows) != 1 || one.Rows[0].Name != "clickstream-agg" || one.Total != 1 {
		t.Errorf("q=clickstream: %+v", one)
	}
	if _, st := orgGrid(t, r, "of=groups&by=produced"); st != 400 {
		t.Errorf("what is produced into a group: %d", st)
	}
	// The size of a group is the partitions it has a position on: clickstream has 12.
	size, status := orgGrid(t, r, "of=groups&by=size&q=clickstream")
	if status != 200 || size.Unit != "partitions" || len(size.Rows) != 1 || size.Rows[0].Name != "clickstream-agg" {
		t.Fatalf("size: %d %+v", status, size)
	}
	if size.Rows[0].Mean != 12 {
		t.Errorf("clickstream-agg has a position on %v partitions, want 12", size.Rows[0].Mean)
	}
}

// A key with no measure at all has no mean, and adds nothing to a rate (never a NaN).
func TestOrgHeatTheMeanOfNoCellIsNotANumber(t *testing.T) {
	if m, ok := meanOfCells([]float64{5, 7}, []bool{false, false}); ok || math.IsNaN(m) {
		t.Errorf("no measure: %v %v", m, ok)
	}
	if m, ok := meanOfCells([]float64{4, 99, 8}, []bool{true, false, true}); !ok || m != 6 {
		t.Errorf("the columns that have one: %v %v", m, ok)
	}
}

// A group row carries its health, the point before its name; a topic's does not.
func TestOrgHeatOfTheGroupsCarriesTheirState(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	g, _ := orgGrid(t, r, "of=groups&by=read")
	if len(g.Rows) == 0 {
		t.Fatal("no row")
	}
	for _, row := range g.Rows {
		if row.State != "ok" && row.State != "warn" && row.State != "bad" {
			t.Errorf("%s: state %q", row.Name, row.State)
		}
	}
	tp, _ := orgGrid(t, r, "of=topics&by=read")
	for _, row := range tp.Rows {
		if row.State != "" {
			t.Errorf("topic %s has a state %q", row.Name, row.State)
		}
	}
}

func TestOrgHeatGrowthIsSignedInBytesAndRefusesTheGroups(t *testing.T) {
	r := newRig(t)
	for i := range 60 {
		if err := r.sim.CreateTopic(sim.TopicSpec{Name: fmt.Sprintf("gro%02d.events", i), Partitions: 1, RF: 3, RateMsgsPerSec: float64(10 + i)}); err != nil {
			t.Fatal(err)
		}
	}
	r.run(4 * 40)
	for _, of := range []string{"topics", "families"} {
		g, status := orgGrid(t, r, "of="+of+"&by=growth")
		if status != 200 || g.By != "growth" || g.Unit != "bytes" || len(g.Rows) == 0 || len(g.Rows) > 48 {
			t.Fatalf("%s: %d %+v", of, status, g)
		}
		for _, row := range g.Rows {
			sum := 0.0
			for _, c := range row.Cells {
				if c != nil {
					sum += *c
				}
			}
			if math.Abs(sum-row.Mean) > 1e-6 {
				t.Errorf("%s %s: the columns give %v, the period %v", of, row.Name, sum, row.Mean)
			}
		}
	}
	_, status := orgGrid(t, r, "of=groups&by=growth")
	if status != 400 {
		t.Errorf("of=groups&by=growth: %d, want 400", status)
	}
	topics, _ := orgGrid(t, r, "of=topics&by=growth")
	if topics.Rest == nil || topics.Total <= 48 {
		t.Fatalf("%d topics, rest %+v: the fold is expected", topics.Total, topics.Rest)
	}
}

// listFigure is what a list says of a topic or of a group now.
type listFigure struct {
	Name       string   `json:"name"`
	Rate       *float64 `json:"rate"`
	Read       *float64 `json:"read"`
	Lag        *float64 `json:"lag"`
	Bytes      *float64 `json:"bytes"`
	Partitions *float64 `json:"partitions"`
}

func listFigures(t *testing.T, r *rig, of string) map[string]listFigure {
	t.Helper()
	var out struct {
		Items []listFigure `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/"+of+"?limit=200", &out); status != 200 || len(out.Items) == 0 {
		t.Fatalf("%s: %d", of, status)
	}
	byName := map[string]listFigure{}
	for _, f := range out.Items {
		byName[f.Name] = f
	}
	return byName
}

// The "now" of a row is the figure of the list of the same reading, measure by measure; a growth has none.
func TestOrgHeatNowIsTheFigureOfTheList(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	topics, groups := listFigures(t, r, "topics"), listFigures(t, r, "groups")
	// A list leaves out a lag of 0 and a size of 0 (omitempty).
	orZeroOf := func(v *float64) float64 {
		if v == nil {
			return 0
		}
		return *v
	}
	for _, tc := range []struct {
		of, by string
		list   map[string]listFigure
		figure func(listFigure) float64
	}{
		{"topics", "produced", topics, func(f listFigure) float64 { return orZeroOf(f.Rate) }},
		{"topics", "read", topics, func(f listFigure) float64 { return orZeroOf(f.Read) }},
		{"topics", "lag", topics, func(f listFigure) float64 { return orZeroOf(f.Lag) }},
		{"topics", "size", topics, func(f listFigure) float64 { return orZeroOf(f.Bytes) }},
		{"groups", "read", groups, func(f listFigure) float64 { return orZeroOf(f.Rate) }},
		{"groups", "lag", groups, func(f listFigure) float64 { return orZeroOf(f.Lag) }},
		{"groups", "size", groups, func(f listFigure) float64 { return orZeroOf(f.Partitions) }},
	} {
		g, status := orgGrid(t, r, "of="+tc.of+"&by="+tc.by)
		if status != 200 || len(g.Rows) == 0 {
			t.Fatalf("%s %s: %d", tc.of, tc.by, status)
		}
		for _, row := range g.Rows {
			if want := tc.figure(tc.list[row.Name]); row.Now == nil || math.Abs(*row.Now-want) > 1e-9 {
				t.Errorf("%s %s %s: now %v, the list says %v", tc.of, tc.by, row.Name, deref(row.Now), want)
			}
		}
	}
	// A family adds up its topics.
	fams, _ := orgGrid(t, r, "of=families&by=produced")
	parts, _ := orgGrid(t, r, "of=topics&by=produced")
	sum, total := 0.0, 0.0
	for _, row := range fams.Rows {
		sum += orZeroOf(row.Now)
	}
	for _, row := range parts.Rows {
		total += orZeroOf(row.Now)
	}
	if len(fams.Rows) == 0 || sum <= 0 || math.Abs(sum-total) > 1e-9 {
		t.Errorf("families add up to %v, topics to %v", sum, total)
	}
	growth, _ := orgGrid(t, r, "of=topics&by=growth")
	for _, row := range growth.Rows {
		if row.Now != nil {
			t.Errorf("a growth has no now: %s %v", row.Name, *row.Now)
		}
	}
}

// At a date, "now" is the last point before it, and nothing when that one is older than 15 minutes.
func TestOrgHeatNowAtADate(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	at := t0.Add(30 * time.Minute)
	for _, by := range []string{"produced", "read", "lag", "size"} {
		var g orgOut
		path := fmt.Sprintf("/api/v1/clusters/demo/org-heat?of=topics&by=%s&cols=6&at=%d&from=%d&to=%d", by, at.UnixMilli(), t0.UnixMilli(), at.UnixMilli())
		if status := r.get(path, &g); status != 200 || len(g.Rows) == 0 {
			t.Fatalf("%s: %d", by, status)
		}
		for _, row := range g.Rows {
			if row.Now == nil {
				t.Errorf("%s %s: no now at a date", by, row.Name)
			} else if by == "produced" && row.Name == "clickstream" && math.Abs(*row.Now-60) > 6 {
				t.Errorf("clickstream produces 60 msg/s, not %v", *row.Now)
			}
		}
	}
}

// A reading older than 15 minutes says nothing about now, at the present and at a date.
func TestOrgHeatNowSilent(t *testing.T) {
	r := newRig(t)
	r.run(4 * 20)
	r.clk.Advance(2 * time.Hour)
	to := r.clk.Now().UnixMilli()
	for _, tail := range []string{"by=produced", "by=size", fmt.Sprintf("by=produced&at=%d", to)} {
		var g orgOut
		path := fmt.Sprintf("/api/v1/clusters/demo/org-heat?of=topics&cols=6&from=%d&to=%d&%s", t0.UnixMilli(), to, tail)
		if status := r.get(path, &g); status != 200 || len(g.Rows) == 0 {
			t.Fatalf("%s: %d", tail, status)
		}
		for _, row := range g.Rows {
			if row.Now != nil {
				t.Errorf("%s %s: now %v", tail, row.Name, *row.Now)
			}
		}
	}
}

// The lag of a row also says how long ago its oldest unread message was written: in each column the worst of its pairs.
func TestOrgHeatLagSaysTheAgeOfTheOldestUnreadInEachColumn(t *testing.T) {
	r := newRig(t)
	r.run(4 * 30)
	// Two ages in one group: orders is unread since the collection began, clickstream since the group was made.
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "two-ages", Topics: []string{"orders", "clickstream"}, Behaviour: sim.Stopped}); err != nil {
		t.Fatal(err)
	}
	if err := r.sim.SetGroupBehaviour("two-ages", sim.Stopped); err != nil {
		t.Fatal(err)
	}
	r.run(4 * 10)
	// The window begins 40 minutes before the collection: its first four columns have no point.
	from, to := t0.Add(-40*time.Minute).UnixMilli(), t0.Add(40*time.Minute).UnixMilli()
	window := fmt.Sprintf("cols=8&from=%d&to=%d", from, to)
	var pairs struct {
		Rows []struct {
			Key   string     `json:"key"`
			Cells []*float64 `json:"cells"`
		} `json:"rows"`
	}
	if st := r.get("/api/v1/clusters/demo/grid?kind=group_pair_behind&key=analytics|orders&key=two-ages|orders&key=two-ages|clickstream&"+window, &pairs); st != 200 || len(pairs.Rows) != 3 {
		t.Fatalf("pairs: %d %+v", st, pairs)
	}
	analytics, orders, clicks := pairs.Rows[0].Cells, pairs.Rows[1].Cells, pairs.Rows[2].Cells

	var g orgOut
	if st := r.get("/api/v1/clusters/demo/org-heat?of=groups&by=lag&"+window, &g); st != 200 {
		t.Fatalf("lag: %d", st)
	}
	rows := map[string]int{}
	for i, row := range g.Rows {
		rows[row.Name] = i
		if len(row.Behind) != 8 || row.Behind[0] != nil || row.Behind[3] != nil {
			t.Fatalf("%s: behind %v", row.Name, row.Behind)
		}
	}
	one, two, ok := g.Rows[rows["analytics"]], g.Rows[rows["two-ages"]], g.Rows[rows["payments-svc"]]
	// analytics is stopped since the start: its oldest unread message is 40 minutes old, less the time between two samples.
	if one.BehindNow == nil || math.Abs(*one.BehindNow-2400) > 30 || deref(one.Behind[7]) != deref(analytics[7]) || analytics[7] == nil || *analytics[7] < 2000 {
		t.Errorf("analytics: now %v, cells %v, pair %v", deref(one.BehindNow), deref(one.Behind[7]), deref(analytics[7]))
	}
	if orders[7] == nil || clicks[7] == nil || *orders[7] <= *clicks[7]+600 {
		t.Fatalf("the two ages: orders %v, clickstream %v", deref(orders[7]), deref(clicks[7]))
	}
	if deref(two.Behind[7]) != *orders[7] || two.BehindNow == nil || math.Abs(*two.BehindNow-2400) > 30 {
		t.Errorf("two-ages: %v now %v, the worst is %v", deref(two.Behind[7]), deref(two.BehindNow), *orders[7])
	}
	if ok.Behind[7] == nil || *ok.Behind[7] != 0 || ok.BehindNow == nil || *ok.BehindNow != 0 {
		t.Errorf("a group up to date: %v now %v", deref(ok.Behind[7]), deref(ok.BehindNow))
	}

	// At a date, the age is the last point before it; a topic takes the worst of the groups that read it.
	var past orgOut
	if st := r.get(fmt.Sprintf("/api/v1/clusters/demo/org-heat?of=topics&by=lag&q=orders&at=%d&%s", to, window), &past); st != 200 || len(past.Rows) != 1 {
		t.Fatalf("at a date: %d %+v", st, past)
	}
	if now := past.Rows[0].BehindNow; now == nil || *now < 2000 {
		t.Errorf("orders at a date: %v", deref(now))
	}
	var other orgOut
	if st := r.get("/api/v1/clusters/demo/org-heat?of=topics&by=read&"+window, &other); st != 200 || other.Rows[0].Behind != nil || other.Rows[0].BehindNow != nil {
		t.Errorf("read says no age: %+v", other.Rows)
	}
}

// The folded row takes the worst age of its rows, column by column.
func TestOrgHeatTheFoldedRowOfALagTakesTheWorstAge(t *testing.T) {
	a, b := newOrgCells(3), newOrgCells(3)
	a.worst([]float64{10, 0, 0}, []bool{true, true, false})
	b.worst([]float64{4, 7, 0}, []bool{true, true, false})
	a.worst(b.sum, b.has)
	if got := a.out(); *got[0] != 10 || *got[1] != 7 || got[2] != nil {
		t.Errorf("worst: %v %v %v", deref(got[0]), deref(got[1]), got[2])
	}
}
