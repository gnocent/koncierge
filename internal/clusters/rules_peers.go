package clusters

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/rules"
	"koncierge/internal/series"
	"koncierge/internal/source"
)

// A rule "against the other brokers of the rack" (vs: peers) compares a broker with the median of the
// other brokers measured in its rack, at the same reading. Which brokers a rule judges (brokers:) does not
// say what it compares with: the reference is always taken among all the brokers measured. A rack of fewer
// than peerRackMin brokers, or a broker without a rack, is compared with the other brokers of the cluster;
// with fewer than peerMin other brokers measured there is no reference, and the rule says nothing.
const (
	peerRackMin = 3
	peerMin     = 2
)

// racksOf gives the rack of each broker and the number of brokers of each rack, as the topology has them today.
func racksOf(topo *source.Topology) (rack map[int32]string, size map[string]int) {
	rack, size = map[int32]string{}, map[string]int{}
	if topo == nil {
		return
	}
	for _, b := range topo.Brokers {
		rack[b.ID] = b.Rack
		if b.Rack != "" {
			size[b.Rack]++
		}
	}
	return
}

// peerReferences gives, for each broker that has a value, the median of the values of its peers: the other brokers of
// its rack, or of the cluster (see above). A broker with no reference is not in the answer.
func peerReferences(values map[int32]float64, rack map[int32]string, size map[string]int) map[int32]float64 {
	ids := slices.Sorted(maps.Keys(values))
	out := make(map[int32]float64, len(ids))
	for _, id := range ids {
		sameRack := rack[id] != "" && size[rack[id]] >= peerRackMin
		var others []float64
		for _, o := range ids {
			if o != id && (!sameRack || rack[o] == rack[id]) {
				others = append(others, values[o])
			}
		}
		if len(others) >= peerMin {
			out[id] = median(others)
		}
	}
	return out
}

// median of a list that is not empty.
func median(v []float64) float64 {
	s := slices.Clone(v)
	slices.Sort(s)
	if n := len(s); n%2 == 1 {
		return s[n/2]
	} else {
		return (s[n/2-1] + s[n/2]) / 2
	}
}

// peersReadings gives the value of each broker a rule with vs: peers is about, and the median of its peers as its
// reference (nil when it has none).
func (s *ruleSources) peersReadings(r *rules.Rule) []rules.Reading {
	values := s.brokerValues(r.Def.Name)
	rack, size := racksOf(s.v.Topology)
	refs := peerReferences(values, rack, size)
	ids := slices.Sorted(maps.Keys(values))
	var out []rules.Reading
	for _, id := range ids {
		if !r.WantsBroker(id) {
			continue
		}
		rd := rules.Reading{Object: strconv.Itoa(int(id)), Value: values[id]}
		if m, ok := refs[id]; ok {
			rd.Ref = &m
		}
		out = append(out, rd)
	}
	return out
}

// replayPeers plays a rule against the rack over the series of the brokers: at each slice of 5 minutes, the median of the
// other brokers of the rack that have a measure in it. The series of all the brokers are read, those the rule does not judge
// too (it says whom it judges, not whom it compares with), and the racks are today's, whatever the history.
func (c *Cluster) replayPeers(ctx context.Context, r *rules.Rule, spec relSeries, src *ruleSources, now time.Time) (replayOut, bool, error) {
	metric := strings.TrimPrefix(r.Def.Name, "broker.")
	var ids []int32
	for _, b := range src.agentsNow().Brokers {
		if id, err := strconv.Atoi(b.Name); err == nil {
			ids = append(ids, int32(id))
		}
	}
	slices.Sort(ids)
	keys := make([]string, len(ids))
	for i, id := range ids {
		keys[i] = strconv.Itoa(int(id)) + "|" + metric
	}
	step := int64(collector.StepAgg)
	last := (now.Unix()/step)*step - step // the last slice that is over, as the live rules read it
	first := last - int64(c.replaySpan().Seconds())/step*step
	slots := make([]int64, 0, int((last-first)/step)+1)
	for t := first; t <= last; t += step {
		slots = append(slots, t)
	}
	rows := map[string][]int64{}
	for lo := 0; lo < len(keys); lo += replayBatch {
		got, err := c.coll.SlotValues(ctx, spec.kind, keys[lo:min(lo+replayBatch, len(keys))], slots)
		if err != nil {
			return replayOut{}, false, err
		}
		maps.Copy(rows, got)
	}
	rack, size := racksOf(src.v.Topology)
	points := map[string][]rules.Point{}
	for i := range slots {
		values := map[int32]float64{}
		for j, id := range ids {
			if row := rows[keys[j]]; row != nil && row[i] != series.Missing {
				values[id] = float64(row[i]) / spec.scale
			}
		}
		refs := peerReferences(values, rack, size)
		for id, v := range values {
			if !r.WantsBroker(id) {
				continue
			}
			pt := rules.Point{At: (slots[i] + step) * 1000, Value: v}
			if m, ok := refs[id]; ok {
				pt.Ref, pt.HasRef = m, true
			}
			name := strconv.Itoa(int(id))
			points[name] = append(points[name], pt)
		}
	}
	if err := c.joinReplayAdded(ctx, r, src, points, first, last, step); err != nil {
		return replayOut{}, false, err
	}
	return replayResult(withAlone(replayOut{State: replayOK, Coarse: r.For < rules.ReplayStep}, r, points, rules.ReplayStep), rules.Replay(r, points), r), true, nil
}
