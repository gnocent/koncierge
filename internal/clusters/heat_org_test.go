package clusters

import (
	"fmt"
	"math"
	"testing"
	"time"

	"koncierge/internal/series"
	"koncierge/internal/sim"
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
	} `json:"rows"`
	Rest *struct {
		Count   int        `json:"count"`
		Cells   []*float64 `json:"cells"`
		RateRef *float64   `json:"rate_ref"`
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
