package clusters

import (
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

func TestReadRate(t *testing.T) {
	if r, ok := readRate(block(0, 0, 600, 1200), 0, 3600); !ok || r != 10 {
		t.Errorf("10 msg/s: %v %v", r, ok)
	}
	if _, ok := readRate(block(0, 5), 0, 3600); ok {
		t.Error("one point has no speed")
	}
	if _, ok := readRate(block(0, 600, 0), 0, 3600); ok {
		t.Error("a counter that went back has no speed")
	}
}

func TestLagThresholds(t *testing.T) {
	got := lagThresholds(2.5)
	if got == nil || got.Warn != 150 || got.Bad != 750 {
		t.Errorf("a minute and five at 2.5 msg/s: %+v", got)
	}
	if lagThresholds(0) != nil {
		t.Error("a group that reads nothing has no scale")
	}
	if got := lagThresholds(0.001); got.Warn != 1 || got.Bad != 2 {
		t.Errorf("at least one message, and bad above warn: %+v", got)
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
	Thresholds *struct {
		Warn int64 `json:"warn"`
		Bad  int64 `json:"bad"`
	} `json:"thresholds"`
	Rows []struct {
		Partition int32    `json:"partition"`
		Max       int64    `json:"max"`
		Cells     []*int64 `json:"cells"`
	} `json:"rows"`
	Rest *struct {
		Count int      `json:"count"`
		Cells []*int64 `json:"cells"`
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
	}
	// The group reads 30 msg/s over 12 partitions: a minute is 150 messages a partition.
	if out.Thresholds == nil || out.Thresholds.Warn < 100 || out.Thresholds.Warn > 200 || out.Thresholds.Bad != 5*out.Thresholds.Warn {
		t.Errorf("thresholds: %+v", out.Thresholds)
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
