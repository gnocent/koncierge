package clusters

import (
	"fmt"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/series"
	"koncierge/internal/sim"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// block gives a series of one slot a minute from start, the values of vals.
func block(start int64, vals ...int64) series.Block {
	return series.Block{Start: start, Step: 60, Vals: vals}
}

func TestLagCellsKeepTheMaximumOfTheHour(t *testing.T) {
	first := heatFirst(100 * 3600)
	h := func(i int) int64 { return first + int64(i)*heatStep }
	end := block(h(2), 1000, 1000, 1000, 1000, series.Missing)
	commit := block(h(2), 900, 400, series.Missing, 1100, 0)
	got := lagCells(end, commit, first, h(heatHours))
	if len(got) != heatHours {
		t.Fatalf("%d cells", len(got))
	}
	// 100, 600, no commit, a commit past the end (0, not -100), no end: the greatest is 600.
	if got[2] != 600 {
		t.Errorf("the maximum of the hour: %d", got[2])
	}
	for i, v := range got {
		if i != 2 && v != noCell {
			t.Errorf("hour %d has no measure, got %d", i, v)
		}
	}
	// A commit past the end is a lag of 0, which is a measure.
	got = lagCells(block(h(5), 10), block(h(5), 30), first, h(heatHours))
	if got[5] != 0 {
		t.Errorf("past the end: %d", got[5])
	}
	// Points before the first hour or past the end of the window are not cells.
	got = lagCells(block(first-3600, 10), block(first-3600, 0), first, h(heatHours))
	for i, v := range got {
		if v != noCell {
			t.Errorf("hour %d: %d", i, v)
		}
	}
}

// The value of now is the lag of the last measure, not the greatest of the column in progress, and nothing when it is old.
func TestLagRowNow(t *testing.T) {
	first := heatFirst(100 * 3600)
	h := first + 2*heatStep
	end := block(h, 1000, 1000)
	commit := block(h, 900, 960)
	if cells := lagCells(end, commit, first, h+120); cells[2] != 100 {
		t.Errorf("the cell keeps the greatest: %d", cells[2])
	}
	if now := lagNow(end, commit, h+120); now == nil || *now != 40 {
		t.Errorf("now: %v", now)
	}
	if now := lagNow(end, commit, h+60+3*speedWindow); now != nil {
		t.Errorf("a measure of 15 minutes is no value of now: %d", *now)
	}
}

// The age of a position is the time since the end of the log passed it, between two points: the worst of each column.
func TestLagBehindCells(t *testing.T) {
	first := heatFirst(100 * 3600)
	h := first + 2*heatStep
	cells := func(end, commit series.Block) ([]int64, bool) {
		return behindCells(end.Points(0, h+heatStep), commit, first, h+heatStep, heatStep, heatHours)
	}
	// 1 msg/s: at h+180 the group is at 90, which the end passed at h+90.
	end := block(h, 0, 60, 120, 180)
	got, open := cells(end, block(h, 0, 60, 120, 90))
	if got[2] != 90 || open {
		t.Errorf("the age of the position: %d open=%v", got[2], open)
	}
	if got[1] != noCell || got[3] != noCell {
		t.Errorf("a column that is not collected: %d %d", got[1], got[3])
	}
	// A partition up to date has nothing to read.
	if got, open = cells(end, end); got[2] != 0 || open {
		t.Errorf("up to date: %d open=%v", got[2], open)
	}
	// The end had passed the position before its first point: the age is a lower bound.
	if got, open = cells(block(h, 500, 560), block(h, 100, 100)); got[2] != 60 || !open {
		t.Errorf("passed before the first point: %d open=%v", got[2], open)
	}
	// A log that starts again (its end went back) is dated from its new points only.
	if got, open = cells(block(h, 900, 10, 70), block(h, 900, 0, 40)); got[2] != 30 || !open {
		t.Errorf("after a reset: %d open=%v", got[2], open)
	}
}

// The end is read before the window when it passed a position there: the age is not cut at the window.
func TestLagGridBehindReadsBeforeTheWindow(t *testing.T) {
	r := newRig(t)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "old", Partitions: 3, RF: 3, RateMsgsPerSec: 60}); err != nil {
		t.Fatal(err)
	}
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "old-reader", Topics: []string{"old"}, Behaviour: sim.Growing, RateMsgsPerSec: 30}); err != nil {
		t.Fatal(err)
	}
	r.run(4 * 40) // at half the speed, 40 minutes leave a position 20 minutes old
	to := r.clk.Now().UnixMilli()
	var out lagGridAnswer
	path := fmt.Sprintf("/api/v1/clusters/demo/groups/old-reader/lag-grid?topic=old&from=%d&to=%d&cols=5", to-300_000, to)
	if status := r.get(path, &out); status != 200 {
		t.Fatalf("status %d", status)
	}
	if len(out.Rows) != 3 {
		t.Fatalf("3 rows: %+v", out)
	}
	for _, row := range out.Rows {
		if row.Open || len(row.Behind) != 5 || row.Behind[4] == nil || *row.Behind[4] < 900 {
			t.Errorf("partition %d: open=%v behind %v", row.Partition, row.Open, row.Behind)
		}
	}
}

// What the ages of a grid of 200 partitions, 96 columns over 72 hours of points a minute cost, without the reads.
func BenchmarkLagBehind(b *testing.B) {
	const points = 72 * 60
	end, commit := series.Block{Step: 60, Vals: make([]int64, points)}, series.Block{Step: 60, Vals: make([]int64, points)}
	for i := range points {
		end.Vals[i], commit.Vals[i] = int64(i)*600, int64(i)*300
	}
	for b.Loop() {
		for range 200 {
			behindCells(end.Points(0, points*60), commit, 0, points*60, points*60/96, 96)
		}
	}
}

type lagGridAnswer struct {
	At         int64  `json:"at"`
	Live       bool   `json:"live"`
	Group      string `json:"group"`
	Topic      string `json:"topic"`
	From       int64  `json:"from"`
	Step       int    `json:"step"`
	Hours      int    `json:"hours"`
	Partitions int    `json:"partitions"`
	Read       int    `json:"read"`
	Measured   int    `json:"measured"`
	Complete   bool   `json:"complete"`
	Rows       []struct {
		Partition int32    `json:"partition"`
		Max       int64    `json:"max"`
		Cells     []*int64 `json:"cells"`
		Now       *int64   `json:"now"`
		Behind    []*int64 `json:"behind"`
		Open      bool     `json:"open"`
	} `json:"rows"`
	Rest *struct {
		Count  int      `json:"count"`
		Cells  []*int64 `json:"cells"`
		Now    *int64   `json:"now"`
		Behind []*int64 `json:"behind"`
		Open   bool     `json:"open"`
	} `json:"rest"`
}

func TestLagGridRoute(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40) // 40 minutes
	var out lagGridAnswer
	path := "/api/v1/clusters/demo/groups/clickstream-agg/lag-grid?topic=clickstream"
	if status := r.get(path, &out); status != 200 {
		t.Fatalf("status %d", status)
	}
	if out.Group != "clickstream-agg" || out.Topic != "clickstream" || out.Step != 3600 || out.Hours != 72 || !out.Live {
		t.Fatalf("answer: %+v", out)
	}
	if out.From%3600 != 0 || out.From != heatFirst(r.clk.Now().Unix()) {
		t.Errorf("the grid starts on an hour, 71 before the one in progress: %d", out.From)
	}
	if out.Partitions != 12 || out.Read != 12 || out.Measured != 12 || !out.Complete || len(out.Rows) != 12 || out.Rest != nil {
		t.Fatalf("12 partitions, all read and drawn: %+v", out)
	}
	for i, row := range out.Rows {
		if len(row.Cells) != 72 {
			t.Fatalf("row %d: %d cells", i, len(row.Cells))
		}
		if i > 0 && row.Max > out.Rows[i-1].Max {
			t.Errorf("the most late first: %d after %d", row.Max, out.Rows[i-1].Max)
		}
		// The collection began 40 minutes ago: the 70 first hours have no measure, which is not a lag of 0.
		for h := 0; h < 70; h++ {
			if row.Cells[h] != nil {
				t.Fatalf("partition %d, hour %d has no measure: %d", row.Partition, h, *row.Cells[h])
			}
		}
		if row.Cells[71] == nil || *row.Cells[71] <= 0 || *row.Cells[71] > row.Max {
			t.Errorf("partition %d: the hour in progress %v, peak %d", row.Partition, row.Cells[71], row.Max)
		}
		if row.Now == nil || *row.Now > row.Max {
			t.Errorf("partition %d: now %v, peak %d", row.Partition, row.Now, row.Max)
		}
	}

	for path, want := range map[string]int{
		"/api/v1/clusters/demo/groups/clickstream-agg/lag-grid":                   400,
		"/api/v1/clusters/demo/groups/clickstream-agg/lag-grid?topic=nothing":     404,
		"/api/v1/clusters/demo/groups/nobody/lag-grid?topic=clickstream":          404,
		"/api/v1/clusters/nothing/groups/clickstream-agg/lag-grid?topic=orders":   404,
		"/api/v1/clusters/demo/groups/clickstream-agg/lag-grid?topic=clickstream": 200,
	} {
		if status := r.get(path, nil); status != want {
			t.Errorf("%s: %d, want %d", path, status, want)
		}
	}
}

// Past the rows drawn the partitions fold into one row, the maximum of each hour of those left out.
func TestLagGridFoldsThePartitionsLeftOut(t *testing.T) {
	r := newRig(t)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "wide", Partitions: 60, RF: 3, RateMsgsPerSec: 600}); err != nil {
		t.Fatal(err)
	}
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "wide-reader", Topics: []string{"wide"}, Behaviour: sim.Growing, RateMsgsPerSec: 300, Lag: 100}); err != nil {
		t.Fatal(err)
	}
	r.run(4 * 40)
	var out lagGridAnswer
	if status := r.get("/api/v1/clusters/demo/groups/wide-reader/lag-grid?topic=wide", &out); status != 200 {
		t.Fatalf("status %d", status)
	}
	if out.Partitions != 60 || len(out.Rows) != heatRows || out.Rest == nil || out.Rest.Count != 12 || !out.Complete {
		t.Fatalf("48 drawn, 12 folded: %d %d %+v", out.Partitions, len(out.Rows), out.Rest)
	}
	last := out.Rows[len(out.Rows)-1].Max
	seen := false
	for _, c := range out.Rest.Cells {
		if c != nil {
			seen = true
			if *c > last {
				t.Errorf("a folded hour at %d, over the least late partition drawn (%d)", *c, last)
			}
		}
	}
	if !seen || len(out.Rest.Cells) != 72 {
		t.Errorf("the folded row has its hours: %d", len(out.Rest.Cells))
	}
	if out.Rest.Now == nil {
		t.Error("the folded row says its greatest lag of now")
	}
	// The folded partitions lag like the others: the row has an age where it has a lag.
	for i, c := range out.Rest.Cells {
		if (c == nil) != (out.Rest.Behind[i] == nil) {
			t.Errorf("column %d of the folded row: lag %v, age %v", i, c, out.Rest.Behind[i])
		}
	}
}

// A topic of more partitions than are read says that it is not whole, and reads the ones that lag most now.
func TestLagGridReadsAtMostTheCap(t *testing.T) {
	old := heatMaxRead
	heatMaxRead = 10
	t.Cleanup(func() { heatMaxRead = old })
	r := newRig(t)
	r.run(4 * 20)
	var out lagGridAnswer
	if status := r.get("/api/v1/clusters/demo/groups/clickstream-agg/lag-grid?topic=clickstream", &out); status != 200 {
		t.Fatalf("status %d", status)
	}
	if out.Partitions != 12 || out.Read != 10 || out.Complete || len(out.Rows) != 10 || out.Rest != nil {
		t.Errorf("10 of 12 read: %d %d complete=%v, %d rows", out.Partitions, out.Read, out.Complete, len(out.Rows))
	}
}

// A group that does not commit on a partition has nothing to say of it: it is not a lag of 0.
func TestLagGridOfAPartitionWithoutCommit(t *testing.T) {
	r := newRig(t)
	r.run(4 * 20)
	var out lagGridAnswer
	// payments-svc reads payments, not orders.
	if status := r.get("/api/v1/clusters/demo/groups/payments-svc/lag-grid?topic=orders", &out); status != 200 {
		t.Fatalf("status %d", status)
	}
	if out.Partitions != 6 || out.Measured != 0 || len(out.Rows) != 0 || out.Rest != nil {
		t.Errorf("no commit, no row: %+v", out)
	}
}

// What a topic of 1,000 partitions costs, 72 h of ends and commits at 1 min stored.
func TestLagGridAtScale(t *testing.T) {
	if testing.Short() {
		t.Skip("fills 72 h of 1,000 partitions")
	}
	r := newRig(t)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "big", Partitions: 1000, RF: 3, RateMsgsPerSec: 1000}); err != nil {
		t.Fatal(err)
	}
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "big-reader", Topics: []string{"big"}}); err != nil {
		t.Fatal(err)
	}
	r.run(2)
	now := r.clk.Now().Unix()
	put := func(kind string, keyed []series.Keyed) {
		blocks := make([]store.SeriesBlock, 0, len(keyed))
		for _, k := range keyed {
			blocks = append(blocks, store.SeriesBlock{Key: k.Key, Start: k.Start, Step: collector.StepCoarse, Data: k.Data})
		}
		if err := r.c.hist.PutSeries(r.ctx, kind, blocks); err != nil {
			t.Fatal(err)
		}
	}
	ends, commits := series.NewBuffer(collector.StepCoarse, 3600), series.NewBuffer(collector.StepCoarse, 3600)
	start := time.Now()
	for ts := now - 72*3600; ts < now; ts += 60 {
		for p := range int32(1000) {
			e := (ts - now + 72*3600) * int64(1+p%7)
			ends.Add(source.PartitionKey("big", p), ts, e)
			commits.Add(source.CommitKey("big-reader", "big", p), ts, e-int64(p%50)*int64(1+ts%97))
		}
		if ts%3600 == 0 {
			put(collector.KindEnd, ends.Finished())
			put(collector.KindCommit, commits.Finished())
		}
	}
	put(collector.KindEnd, append(ends.Finished(), ends.Dirty()...))
	put(collector.KindCommit, append(commits.Finished(), commits.Dirty()...))
	t.Logf("filled in %v", time.Since(start).Round(time.Millisecond))
	var out lagGridAnswer
	start = time.Now()
	status := r.get("/api/v1/clusters/demo/groups/big-reader/lag-grid?topic=big", &out)
	took := time.Since(start)
	t.Logf("1,000 partitions: %v, %d measured, %d rows", took.Round(time.Millisecond), out.Measured, len(out.Rows))
	if status != 200 || out.Measured != 1000 || !out.Complete || len(out.Rows) != heatRows || out.Rest == nil || out.Rest.Count != 952 {
		t.Errorf("%d %+v", status, out.Read)
	}
	if slowdown == 1 && took > 3*time.Second {
		t.Errorf("%v, over 3 s", took)
	}
}
