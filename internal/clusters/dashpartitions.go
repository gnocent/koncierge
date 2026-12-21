package clusters

import (
	"context"
	"sort"

	"koncierge/internal/api"
	"koncierge/internal/dashboard"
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
