package clusters

import (
	"context"
	"sort"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/dashboard"
	"koncierge/internal/series"
	"koncierge/internal/source"
)

// partitionsMax is the count of partitions drawn one by one: over it they are packed.
const partitionsMax = 200

// partitionsData answers a block of the form partitions: the partitions of one topic (the first of the selection) by
// identifier, each with the sum of its replicas' bytes and whether one replica is out of the ISR. Over partitionsMax they
// are packed in runs of consecutive partitions (the last one shorter): a run takes the biggest size and is under
// replicated as soon as one of its partitions is. A topic missing from the snapshot answers with no partition.
func (h *handlers) partitionsData(ctx context.Context, c *Cluster, b dashboard.Block, see bool, out blockData) (blockData, error) {
	out.Partitions = &partitionsData{Parts: []partitionRow{}}
	if c.coll == nil || b.Object != dashboard.ObjTopic {
		return out, nil
	}
	topo := c.coll.Latest().Topology
	if topo == nil {
		return out, nil
	}
	names, _, _, err := h.resolveRender(ctx, b)
	if err != nil {
		return out, api.BadRequest(err.Error())
	}
	if len(names) == 0 {
		return out, nil
	}
	tp := topo.Topic(names[0])
	if tp == nil || len(tp.Partitions) == 0 {
		return out, nil
	}
	sizes := map[int32]int64{}
	for _, rs := range topo.ReplicaSizes {
		if rs.Topic == tp.Name {
			sizes[rs.Partition] += rs.Size
		}
	}
	rows := make([]partitionRow, 0, len(tp.Partitions))
	var total int64
	for _, p := range tp.Partitions {
		in := map[int32]bool{}
		for _, id := range p.ISR {
			in[id] = true
		}
		under := false
		for _, id := range p.Replicas {
			if !in[id] {
				under = true
			}
		}
		rows = append(rows, partitionRow{ID: int(p.ID), Bytes: sizes[p.ID], Under: under})
		total += sizes[p.ID]
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
	if b.Measure != "" {
		ids := make([]int, len(rows))
		for i, r := range rows {
			ids[i] = r.ID
		}
		tm, err := h.partitionsTime(ctx, c, b, tp.Name, ids)
		if err != nil {
			return out, err
		}
		out.Partitions = &partitionsData{Parts: []partitionRow{}, Time: tm}
		return out, nil
	}
	mean := float64(total) / float64(len(rows))
	if len(rows) > partitionsMax {
		packed := (len(rows) + partitionsMax - 1) / partitionsMax
		var runs []partitionRow
		for i := 0; i < len(rows); i += packed {
			run := rows[i]
			for _, r := range rows[i+1 : min(i+packed, len(rows))] {
				run.Bytes = max(run.Bytes, r.Bytes)
				run.Under = run.Under || r.Under
			}
			runs = append(runs, run)
		}
		out.Partitions = &partitionsData{Parts: runs, Mean: mean, Packed: packed, Last: rows[len(rows)-1].ID}
		return out, nil
	}
	out.Partitions = &partitionsData{Parts: rows, Mean: mean}
	return out, nil
}

// partitionsKinds are the kinds of series read for each measure of the partitions over time.
var partitionsKinds = map[string]string{"topic_rate": collector.KindEnd, "topic_size": collector.KindPartBytes, "topic_readers": collector.KindPartReaders}

// partitionsTime reads the measure of b over its window for the partitions ids (sorted) of a topic: dashHeatCols columns
// of one step, one range per partition or, over partitionsMax partitions, per run of consecutive partitions (a sum for a
// rate and a size, the highest for the readers). A column with no point holds null.
func (h *handlers) partitionsTime(ctx context.Context, c *Cluster, b dashboard.Block, topic string, ids []int) (*partitionsTime, error) {
	kind, ok := partitionsKinds[b.Measure]
	if !ok {
		return nil, api.BadRequest("partitions takes no measure " + b.Measure)
	}
	span := int64(dashboard.WindowLen(b.Window) / time.Second)
	if span <= 0 {
		return nil, api.BadRequest("partitions over time needs a window")
	}
	now := h.reg.clk.Now().Unix()
	step := max(span/dashHeatCols, int64(h.gridStep(c, kind, now-span)), 1)
	from := now - dashHeatCols*step
	step = max(step, int64(h.gridStep(c, kind, from)))
	from = now - dashHeatCols*step
	counter := curveKinds[kind]
	// The series are read at their own step, the columns are then cut from them as the route /grid does.
	kstep := int64(h.gridStep(c, kind, from))
	read := from
	if counter {
		read -= kstep // a speed rests on the point before it
	}
	if heldKinds[kind] {
		read -= heldFor
	}
	end := frozenEnd(now, kstep, false, h.reg.clk.Now())
	cells := make(map[int][]*float64, len(ids))
	for i := 0; i < len(ids); i += partitionsMax {
		part := ids[i:min(i+partitionsMax, len(ids))]
		keys := make([]string, len(part))
		for j, id := range part {
			keys[j] = source.PartitionKey(topic, int32(id))
		}
		blocks, err := c.coll.SeriesOf(ctx, kind, keys, int32(kstep), read, now)
		if err != nil {
			return nil, err
		}
		for j, key := range keys {
			var pts []series.Point
			if blk, ok := blocks[key]; ok {
				pts = blk.Points(read, end)
				if heldKinds[kind] {
					pts = hold(pts, from, frozenEnd(now, int64(collector.StepAgg), false, h.reg.clk.Now()), holdTime(kstep, now, end))
				}
			}
			cs := curveOf(pts, counter, lowKinds[kind], len(pts))
			if scale := curveScale(kind); scale != 1 {
				for k := range cs {
					cs[k].V /= scale
				}
			}
			cells[part[j]] = gridCells(cs, from, now, dashHeatCols, counter, lowKinds[kind])
		}
	}
	packed := (len(ids) + partitionsMax - 1) / partitionsMax
	tm := &partitionsTime{Measure: b.Measure, From: from, Step: step, Ranges: []partitionRun{}, Values: [][]*float64{}}
	if m, ok := dashboard.MeasureByName(b.Measure); ok {
		tm.Unit = m.Unit
	}
	for i := 0; i < len(ids); i += packed {
		run := ids[i:min(i+packed, len(ids))]
		row := make([]*float64, dashHeatCols)
		for col := range row {
			var v float64
			has := false
			for _, id := range run {
				x := cells[id][col]
				switch {
				case x == nil:
				case !has:
					v, has = *x, true
				case kind == collector.KindPartReaders:
					v = max(v, *x)
				default:
					v += *x
				}
			}
			if has {
				row[col] = &v
			}
		}
		tm.Ranges = append(tm.Ranges, partitionRun{First: run[0], Last: run[len(run)-1]})
		tm.Values = append(tm.Values, row)
	}
	return tm, nil
}
