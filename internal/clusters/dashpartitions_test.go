package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"testing"

	"koncierge/internal/collector"
	"koncierge/internal/series"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// partsBlock reads the answer of a block partitions on a topic.
func (r *rig) partsBlock(id, topic string) *partitionsData {
	r.t.Helper()
	raw := r.rawDataNull(id, map[string]any{"form": "partitions", "clusters": []string{"demo"}, "object": "topic",
		"selection": map[string]any{"mode": "names", "names": []string{topic}}, "window": "now"})
	var d blockData
	if err := json.Unmarshal([]byte(raw), &d); err != nil || d.Partitions == nil {
		r.t.Fatalf("answer %s: %v", raw, err)
	}
	return d.Partitions
}

// setParts gives the first topic of the snapshot n partitions of replicas 1 and 2, each replica weighing size(p) bytes;
// the partitions in `lame` have the replica 2 out of the ISR. It returns the topic name.
func (r *rig) setParts(n int, size func(p int) int64, lame map[int]bool) string {
	r.t.Helper()
	topo := r.c.coll.Latest().Topology
	tp := &topo.Topics[0]
	tp.Partitions = nil
	topo.ReplicaSizes = nil
	for p := 0; p < n; p++ {
		isr := []int32{1, 2}
		if lame[p] {
			isr = []int32{1}
		}
		tp.Partitions = append(tp.Partitions, source.Partition{ID: int32(p), Leader: 1, Replicas: []int32{1, 2}, ISR: isr})
		for _, b := range []int32{1, 2} {
			topo.ReplicaSizes = append(topo.ReplicaSizes, source.ReplicaSize{Topic: tp.Name, Partition: int32(p), Broker: b, Size: size(p)})
		}
	}
	return tp.Name
}

func TestPartitionsSumsReplicasAndFlagsTheOutOfIsr(t *testing.T) {
	r := newRig(t)
	r.run(2)
	name := r.setParts(4, func(p int) int64 { return int64(100 * (p + 1)) }, map[int]bool{2: true})
	d := r.partsBlock("p1", name)
	if len(d.Parts) != 4 || d.Packed != 0 {
		t.Fatalf("%+v", d)
	}
	for i, p := range d.Parts {
		if p.ID != i || p.Bytes != int64(200*(i+1)) || p.Under != (i == 2) {
			t.Errorf("part %d: %+v", i, p)
		}
	}
	if d.Mean != 500 {
		t.Errorf("mean %v", d.Mean)
	}
}

func TestPartitionsOnePartition(t *testing.T) {
	r := newRig(t)
	r.run(2)
	name := r.setParts(1, func(int) int64 { return 7 }, nil)
	d := r.partsBlock("p1", name)
	if len(d.Parts) != 1 || d.Parts[0].Bytes != 14 || d.Mean != 14 || d.Packed != 0 {
		t.Errorf("%+v", d)
	}
}

func TestPartitionsPackOverTwoHundred(t *testing.T) {
	r := newRig(t)
	r.run(2)
	name := r.setParts(200, func(p int) int64 { return int64(p) }, nil)
	if d := r.partsBlock("p1", name); len(d.Parts) != 200 || d.Packed != 0 {
		t.Errorf("200 are not packed: %d %d", len(d.Parts), d.Packed)
	}
	name = r.setParts(201, func(p int) int64 { return int64(p) }, map[int]bool{3: true})
	d := r.partsBlock("p2", name)
	if d.Packed != 2 || len(d.Parts) != 101 {
		t.Fatalf("packed %d, %d parts", d.Packed, len(d.Parts))
	}
	if p := d.Parts[0]; p.ID != 0 || p.Bytes != 2 || p.Under {
		t.Errorf("first run: %+v", p)
	}
	if p := d.Parts[1]; p.ID != 2 || p.Bytes != 6 || !p.Under {
		t.Errorf("second run: %+v", p)
	}
	if p := d.Parts[100]; p.ID != 200 || p.Bytes != 400 {
		t.Errorf("last, shorter run: %+v", p)
	}
}

func TestPartitionsUnknownTopicIsEmpty(t *testing.T) {
	r := newRig(t)
	r.run(2)
	name := r.setParts(3, func(int) int64 { return 5 }, nil)
	body := map[string]any{"form": "partitions", "clusters": []string{"demo"}, "object": "topic",
		"selection": map[string]any{"mode": "names", "names": []string{name}}, "window": "now"}
	if code := r.putBlock(dashAlice, "p1", body); code != 200 {
		t.Fatalf("put: %d", code)
	}
	topo := r.c.coll.Latest().Topology
	topo.Topics = topo.Topics[1:] // the topic left the snapshot after the block was written
	code, raw, err := r.server.Call(context.Background(), dashAlice, "GET", dashPath+"/blocks/p1/data", nil)
	if err != nil || code != 200 {
		t.Fatalf("data: %d %v %s", code, err, raw)
	}
	var d blockData
	if err := json.Unmarshal(raw, &d); err != nil || d.Partitions == nil || len(d.Partitions.Parts) != 0 || d.Partitions.Mean != 0 {
		t.Errorf("%s: %v", raw, err)
	}
}

// partsTime reads the answer of a block partitions over time on a topic.
func (r *rig) partsTime(id, topic, measure, window string) *partitionsTime {
	r.t.Helper()
	raw := r.rawDataNull(id, map[string]any{"form": "partitions", "clusters": []string{"demo"}, "object": "topic",
		"selection": map[string]any{"mode": "names", "names": []string{topic}}, "measure": measure, "window": window})
	var d blockData
	if err := json.Unmarshal([]byte(raw), &d); err != nil || d.Partitions == nil || d.Partitions.Time == nil {
		r.t.Fatalf("answer %s: %v", raw, err)
	}
	return d.Partitions.Time
}

func TestPartitionsInTimeAreTheCellsOfTheGrid(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	topic := "orders"
	for measure, kind := range partitionsKinds {
		window := "24h"
		if measure == "topic_rate" {
			window = "6h"
		}
		tm := r.partsTime("p-"+measure, topic, measure, window)
		if tm.Measure != measure || len(tm.Ranges) == 0 || len(tm.Ranges) != len(tm.Values) || tm.Step <= 0 {
			t.Fatalf("%s: %+v", measure, tm)
		}
		var g gridOut
		to := tm.From + dashHeatCols*tm.Step
		path := fmt.Sprintf("/api/v1/clusters/demo/grid?kind=%s&topic=%s&cols=%d&from=%d&to=%d", kind, topic, dashHeatCols, tm.From*1000, to*1000)
		if status := r.get(path, &g); status != 200 || len(g.Rows) != len(tm.Ranges) {
			t.Fatalf("%s: %d, %d rows for %d ranges", measure, status, len(g.Rows), len(tm.Ranges))
		}
		seen := false
		for i, row := range g.Rows {
			if tm.Ranges[i].First != tm.Ranges[i].Last || len(tm.Values[i]) != dashHeatCols {
				t.Fatalf("%s: range %d %+v", measure, i, tm.Ranges[i])
			}
			for j, cell := range row.Cells {
				got := tm.Values[i][j]
				if (cell == nil) != (got == nil) || (cell != nil && math.Abs(*cell-*got) > 1e-9) {
					t.Errorf("%s: range %d column %d is %v, the grid says %v", measure, i, j, got, cell)
				}
				seen = seen || got != nil
			}
		}
		if !seen {
			t.Errorf("%s: no cell has a measure", measure)
		}
	}
}

func TestPartitionsInTimePackedRunsFoldTheirPartitions(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	name := r.setParts(401, func(int) int64 { return 1 }, nil)
	tm := r.partsTime("p1", name, "topic_size", "24h")
	if len(tm.Ranges) != 134 || tm.Ranges[0] != (partitionRun{0, 2}) || tm.Ranges[133] != (partitionRun{399, 400}) {
		t.Fatalf("%d ranges, first %+v", len(tm.Ranges), tm.Ranges)
	}
	for i, row := range tm.Values {
		if len(row) != dashHeatCols {
			t.Fatalf("range %d has %d columns", i, len(row))
		}
	}
}

func TestPartitionsWithoutMeasureHaveNoTime(t *testing.T) {
	r := newRig(t)
	r.run(2)
	name := r.setParts(3, func(int) int64 { return 5 }, nil)
	if d := r.partsBlock("p1", name); d.Time != nil || len(d.Parts) != 3 {
		t.Errorf("%+v", d)
	}
}

// A speed that bridges a hole of more than two steps in the collection counts for nothing, as on the grid: the column is
// the 10 msg/s of the minute that was measured, not diluted by the 1 msg/s that the ten minutes of the hole average.
func TestPartitionsInTimeWeighASpeedByWhatItCovers(t *testing.T) {
	r := newRig(t)
	r.run(1)
	step := int64(6*3600) / dashHeatCols
	base := r.clk.Now().Unix() - dashHeatCols*step + 8*step
	base += (60 - base%60) % 60
	// 10 msg/s over a minute, then 1 msg/s on average over the ten minutes of a hole, all in one column.
	buf := series.NewBuffer(collector.StepCoarse, 3600)
	key := source.PartitionKey("orders", 0)
	buf.Add(key, base, 0)
	buf.Add(key, base+60, 600)
	buf.Add(key, base+660, 1200)
	var blocks []store.SeriesBlock
	for _, b := range append(buf.Finished(), buf.Dirty()...) {
		blocks = append(blocks, store.SeriesBlock{Key: b.Key, Start: b.Start, Step: collector.StepCoarse, Data: b.Data})
	}
	if err := r.c.hist.PutSeries(r.ctx, collector.KindEnd, blocks); err != nil {
		t.Fatal(err)
	}
	tm := r.partsTime("p-hole", "orders", "topic_rate", "6h")
	if got := tm.Values[0][8]; got == nil || math.Abs(*got-10) > 1e-9 {
		t.Errorf("column of the hole: %v, want 10", got)
	}
}
