package clusters

import (
	"cmp"
	"context"
	"slices"
	"strconv"

	"koncierge/internal/api"
	"koncierge/internal/dashboard"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// marimekkoMaxBrokers is the number of brokers above which the parts are the racks.
const marimekkoMaxBrokers = 24

// dashMarimekko answers a block of the form marimekko: the size now of the topics of the selection, shared out between the
// brokers, or between the racks when the brokers are too many.
func (h *handlers) dashMarimekko(ctx context.Context, c *Cluster, b dashboard.Block, see bool, out blockData) (blockData, error) {
	out.Marimekko = &marimekkoData{By: "broker", Parts: []marimekkoPart{}, Topics: []marimekkoTopic{}}
	m, ok := dashboard.MeasureByName(b.Measure)
	if !ok {
		return out, api.BadRequest("unknown measure " + b.Measure)
	}
	out.Marimekko.Unit, out.Unit = m.Unit, m.Unit
	if c.coll == nil || b.Object != dashboard.ObjTopic {
		return out, nil
	}
	snap := c.coll.Latest()
	if snap.Topology == nil {
		return out, nil
	}
	names, gone, _, err := h.resolveRender(ctx, b)
	if err != nil {
		return out, api.BadRequest(err.Error())
	}
	var alive []string
	for _, n := range names {
		if !gone[n] {
			alive = append(alive, n)
		}
	}
	kept, more, err := h.capNames(ctx, c, b, alive)
	if err != nil {
		return out, err
	}
	out.More = more
	in, err := c.input(ctx, &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap})
	if err != nil {
		return out, err
	}
	out.Marimekko = marimekkoOf(diag.BuildMap(in), snap.Topology, kept, m.Unit)
	return out, nil
}

// marimekkoOf shares out the size of the topics `names` between the parts of the map, in the order of the balance (racks by
// name, the one with no name last, brokers by id). A broker is empty when it holds no replica and no byte of any topic.
// Without any size read there is no topic: a column of zeros would be a lie.
func marimekkoOf(mp diag.Map, topo *source.Topology, names []string, unit string) *marimekkoData {
	out := &marimekkoData{By: "broker", Unit: unit, Parts: []marimekkoPart{}, Topics: []marimekkoTopic{}}
	empty := map[int]bool{}
	named := false
	for _, r := range mp.Racks {
		named = named || r.Name != ""
		for _, mc := range r.Machines {
			for _, br := range mc.Brokers {
				empty[int(br.ID)] = br.Replicas == 0 && br.Bytes == 0
			}
		}
	}
	if len(empty) > marimekkoMaxBrokers && named {
		out.By = "rack"
	}
	partOf, rackOf := map[int32]int{}, map[int32]int{}
	var rackSizes []int // the brokers of each rack
	for i, r := range balanceOf(mp, nil, unit).Racks {
		rackSizes = append(rackSizes, len(r.Brokers))
		for _, br := range r.Brokers {
			rackOf[int32(br.ID)] = i
		}
		if out.By == "rack" {
			p := marimekkoPart{Name: r.Name, Rack: r.Name, Empty: true}
			for _, br := range r.Brokers {
				p.Empty = p.Empty && empty[br.ID]
				partOf[int32(br.ID)] = len(out.Parts)
			}
			out.Parts = append(out.Parts, p)
			continue
		}
		for _, br := range r.Brokers {
			partOf[int32(br.ID)] = len(out.Parts)
			out.Parts = append(out.Parts, marimekkoPart{Name: strconv.Itoa(br.ID), Rack: r.Name, Empty: empty[br.ID]})
		}
	}
	if len(topo.ReplicaSizes) == 0 {
		return out
	}
	sizes := map[string][]source.ReplicaSize{}
	for _, s := range topo.ReplicaSizes {
		sizes[s.Topic] = append(sizes[s.Topic], s)
	}
	whole := diag.TopicSizes(topo)
	for _, n := range names {
		tp := topo.Topic(n)
		if tp == nil {
			continue
		}
		t := marimekkoTopic{Name: n, Cells: make([]marimekkoCell, len(out.Parts))}
		for _, s := range sizes[n] {
			if i, ok := partOf[s.Broker]; ok {
				t.Cells[i].Bytes += s.Size
				t.Bytes += s.Size
			}
		}
		switch {
		case whole[n].State == diag.SizeMissing:
			t.Gap = "missing"
		// A failed log directory on a live broker: the sizes of its offline replicas are the last ones read.
		case whole[n].State == diag.SizeKept:
			t.Gap = "kept"
		}
		// A skew needs complete sizes, brokers as parts, and partitions that could have been placed otherwise.
		if out.By == "broker" && t.Gap != "missing" && len(tp.Partitions) > 1 {
			markHot(t.Cells, tp, partOf, rackOf, rackSizes)
		}
		out.Topics = append(out.Topics, t)
	}
	slices.SortFunc(out.Topics, func(a, b marimekkoTopic) int {
		return cmp.Or(cmp.Compare(b.Bytes, a.Bytes), cmp.Compare(a.Name, b.Name))
	})
	return out
}

// markHot marks the brokers that hold at least 1.5 times the equal share of their rack: the size of the topic in the rack
// divided by the smallest of the brokers of the rack and of the replicas of the topic in it.
func markHot(cells []marimekkoCell, tp *source.Topic, partOf, rackOf map[int32]int, rackSizes []int) {
	bytes := make([]int64, len(rackSizes))
	replicas := make([]int, len(rackSizes))
	for b, i := range partOf {
		bytes[rackOf[b]] += cells[i].Bytes
	}
	for _, p := range tp.Partitions {
		for _, b := range p.Replicas {
			if r, ok := rackOf[b]; ok {
				replicas[r]++
			}
		}
	}
	for b, i := range partOf {
		r := rackOf[b]
		share := int64(min(rackSizes[r], replicas[r]))
		cells[i].Hot = cells[i].Bytes > 0 && 2*share*cells[i].Bytes >= 3*bytes[r]
	}
}
