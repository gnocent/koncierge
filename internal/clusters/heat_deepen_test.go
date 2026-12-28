package clusters

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"koncierge/internal/collector"
	"koncierge/internal/series"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// What deepenBehind reads is only what can date a position: the ages are those of a read of the whole of the log.
func TestLagGridDeepenReadsLessAndDatesTheSame(t *testing.T) {
	r := newRig(t)
	const hours = 24 * 12
	now := series.SpanStart(r.clk.Now().Unix(), 3600)
	begin := now - hours*3600
	// The end and the position of each partition at the age a, in seconds since begin; a negative value is a hole.
	cases := []struct {
		name        string
		end, commit func(a int64) int64
	}{
		{"empty", func(int64) int64 { return 0 }, func(int64) int64 { return 0 }},
		{"caught up", func(a int64) int64 { return a }, func(a int64) int64 { return a }},
		{"30 h behind", func(a int64) int64 { return a }, func(a int64) int64 { return max(a-30*3600, 0) }},
		{"5 days behind", func(a int64) int64 { return a }, func(a int64) int64 { return max(a-5*86400, 0) }},
		{"older than the history", func(a int64) int64 { return a + 1000 }, func(int64) int64 { return 10 }},
		{"a hole in the log", func(a int64) int64 {
			if a > 3*86400 && a < 9*86400 {
				return -1
			}
			return a
		}, func(int64) int64 { return 2 * 86400 }},
		{"a log that went back", func(a int64) int64 {
			if a >= 7*86400 {
				return a - 7*86400
			}
			return a + 1000
		}, func(int64) int64 { return 500 }},
		{"compacted", func(a int64) int64 { return a / 3600 * 3600 }, func(a int64) int64 { return max(a/3600*3600-50*3600, 0) }},
		{"no end", func(int64) int64 { return -1 }, func(int64) int64 { return 5 }},
		{"stopped", func(a int64) int64 { return a }, func(int64) int64 { return 4*86400 + 17 }},
	}
	kinds := []string{collector.KindEnd, collector.KindCommit}
	for k, kind := range kinds {
		buf := series.NewBuffer(collector.StepCoarse, 3600)
		var blocks []store.SeriesBlock
		flush := func(done []series.Keyed) {
			for _, b := range done {
				blocks = append(blocks, store.SeriesBlock{Key: b.Key, Start: b.Start, Step: collector.StepCoarse, Data: b.Data})
			}
		}
		for ts := begin; ts < now; ts += 60 {
			for i, tc := range cases {
				key, v := source.PartitionKey("t", int32(i)), tc.end(ts-begin)
				if k == 1 {
					key, v = source.CommitKey("g", "t", int32(i)), tc.commit(ts-begin)
				}
				if v >= 0 {
					buf.Add(key, ts, v)
				}
			}
			if ts%3600 == 3540 {
				flush(buf.Finished())
			}
		}
		flush(append(buf.Finished(), buf.Dirty()...))
		if err := r.c.hist.PutSeries(r.ctx, kind, blocks); err != nil {
			t.Fatal(err)
		}
	}
	h := &handlers{reg: r.reg}
	var endKeys, commitKeys []string
	for i := range cases {
		endKeys, commitKeys = append(endKeys, source.PartitionKey("t", int32(i))), append(commitKeys, source.CommitKey("g", "t", int32(i)))
	}
	for _, w := range []struct{ back, span int64 }{{0, 86400}, {0, 7 * 86400}, {0, 15 * 86400}, {3 * 86400, 86400}, {0, 600}, {6 * 86400, 3 * 3600}} {
		to := now - w.back - 1
		first := to - w.span
		colStep, cols := w.span/48, 48
		ctx := context.Background()
		got, err := seriesByKind(ctx, r.c, kinds, [][]string{endKeys, commitKeys}, collector.StepCoarse, first, to)
		if err != nil {
			t.Fatal(err)
		}
		whole, err := r.c.coll.SeriesOf(ctx, collector.KindEnd, endKeys, collector.StepCoarse, 0, to+1)
		if err != nil {
			t.Fatal(err)
		}
		q := lagByQuery{first: first, to: to, end: to + 1, colStep: colStep, cols: cols}
		var parts []heatRanked
		for i := range cases {
			parts = append(parts, lagPartition("t", int32(i), got[0][endKeys[i]], got[1][commitKeys[i]], q))
		}
		want := make([]heatRanked, len(parts))
		copy(want, parts)
		for i := range want {
			if p := &want[i]; p.open {
				points := whole[endKeys[i]].Points(0, q.end)
				p.behind, p.open = behindCells(points, got[1][commitKeys[i]], first, q.end, colStep, cols)
				p.age = ageNow(points, got[1][commitKeys[i]], q.end-1)
			}
		}
		if err := h.deepenBehind(ctx, r.c, "g", parts, got[0], got[1], collector.StepCoarse, first, q.end, colStep, cols); err != nil {
			t.Fatal(err)
		}
		for i := range parts {
			label := fmt.Sprintf("%s, %d s ending %d s ago", cases[i].name, w.span, w.back)
			if !reflect.DeepEqual(parts[i], want[i]) {
				t.Errorf("%s: open %v/%v age %d/%d behind %v want %v", label, parts[i].open, want[i].open, parts[i].age, want[i].age, parts[i].behind, want[i].behind)
			}
		}
	}
}

// The partitions read by batches say what a single read of them all says, whatever their order and the size of a batch.
func TestLagGridByReadsByBatches(t *testing.T) {
	r := newRig(t)
	r.run(40)
	h := &handlers{reg: r.reg}
	var read []source.PartitionRef
	for _, tp := range r.c.coll.Latest().Topology.Topics {
		for _, p := range tp.Partitions {
			read = append(read, source.PartitionRef{Topic: tp.Name, Partition: p.ID})
		}
	}
	slices.Reverse(read)
	group := r.c.coll.Latest().Topology.Groups[0].Name
	to := r.clk.Now().Unix()
	q := lagByQuery{first: to - 600, to: to, end: to + 1, colStep: 60, cols: 10, lost: true}
	defer func(n int) { lagBatch = n }(lagBatch)
	var whole []heatRanked
	for _, size := range []int{len(read), 1, 7} {
		lagBatch = size
		parts := make([]heatRanked, len(read))
		if err := h.measureLag(r.ctx, r.c, group, read, parts, q); err != nil {
			t.Fatal(err)
		}
		if whole == nil {
			whole = parts
			if !slices.ContainsFunc(whole, func(p heatRanked) bool { peak, _ := peakOf(p.cells); return peak != noCell }) {
				t.Fatal("no partition of the group is measured")
			}
		} else if !reflect.DeepEqual(parts, whole) {
			t.Errorf("batches of %d differ from a single read", size)
		}
	}
}

// A column weighs each speed by the time it covers: a slice that has just begun does not count as a whole one.
func TestOrgHeatAndGridWeighASpeedByWhatItCovers(t *testing.T) {
	pts := []CurvePoint{{T: 300, V: 40}, {T: 600, V: 100}}
	secs := map[int64]int64{300: 300, 600: 60}
	cells := gridCellsOver(pts, func(at int64) int64 { return secs[at] }, 0, 900, 1, foldRate)
	if *cells[0] != 50 {
		t.Errorf("grid: %v, want 50", *cells[0])
	}
	var k orgKeyRun
	k.feed([]series.Point{{T: 0, V: 0}, {T: 300, V: 12000}, {T: 600, V: 42000}}, 0, 900, 1, true)
	k.settle(&CurvePoint{T: 600, V: 100}, 60, 0, 900, 1)
	if got, _ := k.cells(true); got[0] != 50 {
		t.Errorf("list: %v, want 50", got[0])
	}
}

// The present over a day is kept a minute, then made again while the caller waits.
func TestOrgMemoKeepsTheActivityOfABrokerAMinute(t *testing.T) {
	r := newRig(t)
	r.run(8)
	first := r.through("scope=broker&name=1")
	r.run(2)
	if kept := r.through("scope=broker&name=1"); kept.At != first.At {
		t.Errorf("within the minute: at %d, first %d", kept.At, first.At)
	}
	r.run(4)
	if made := r.through("scope=broker&name=1"); made.At == first.At {
		t.Errorf("past the minute: still at %d", made.At)
	}
}
