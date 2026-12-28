package clusters

import (
	"context"
	"slices"
	"sync"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/placement"
	"koncierge/internal/source"
)

// partWorld is what the verdicts of every topic of a live view share, read once: the loads, the groups that read each
// topic, the disks, the totals of the cluster.
type partWorld struct {
	c        *Cluster
	declared declaredTopics // the topics that a Connect cluster declares
	topo     *source.Topology
	loads    map[string][]diag.PartitionLoad
	readers  map[string][]partReader
	streams  map[string][]string // topic -> the topics read with it by a Streams group
	disks    map[int32]int64
	replicas int     // replicas of the cluster
	writes   float64 // messages written per second in the cluster (the day's mean)
	produced map[string]float64
	// broken lists the partitions that break the rule of the racks, by topic; nil when the placement could not be read.
	broken map[string][]placement.Broken

	once sync.Once
	sums map[string]*topicSplit
	// counted is told the summaries once they are made.
	counted func(map[string]*topicSplit)
}

// topicSplit is what a list of the topics keeps of a topic's distribution and verdict.
type topicSplit struct {
	// Skew is the heaviest partition over the median, on the messages produced when the busiest partition gets at least
	// 1 msg/s, else on the size (SkewOn "size"); nil when none can be given.
	Skew         *float64
	SkewOn       string
	Verdict      *partitioning
	Concentrated bool
	RuleBroken   int
}

// skewMinRate is the rate from which the busiest partition makes the skew a skew of the writes.
const skewMinRate = 1.0

// summaries gives the summary of every topic, made once for the world.
func (w *partWorld) summaries() map[string]*topicSplit {
	w.once.Do(func() {
		w.sums = make(map[string]*topicSplit, len(w.topo.Topics))
		for i := range w.topo.Topics {
			tp := &w.topo.Topics[i]
			d := w.distributionOf(tp)
			t := &topicSplit{Verdict: d.Partitioning, Concentrated: d.Concentrated, RuleBroken: len(d.RuleBroken)}
			axis := func(key string) distAxis {
				for _, a := range d.Axes {
					if a.Key == key {
						return a
					}
				}
				return distAxis{}
			}
			produced, size := axis("produced"), axis("size")
			busiest := 0.0
			for _, v := range produced.Values {
				busiest = max(busiest, v.Value)
			}
			switch {
			case busiest >= skewMinRate && produced.Skew != nil:
				t.Skew, t.SkewOn = produced.Skew, "produced"
			case size.Skew != nil:
				t.Skew, t.SkewOn = size.Skew, "size"
			}
			w.sums[tp.Name] = t
		}
		if w.counted != nil {
			w.counted(w.sums)
		}
	})
	return w.sums
}

// partitioningWorld reads the collection for the verdicts: live only, the rates and the lag being those of the collection.
func (c *Cluster) partitioningWorld(ctx context.Context, v *view) *partWorld {
	topo, snap := v.Topology, &v.Snapshot
	var written map[string]float64
	if snap.Offsets != nil {
		if w, err := c.writeRates(ctx, snap.Offsets.At/1000); err == nil {
			written = w
		}
	}
	w := &partWorld{c: c, topo: topo, readers: map[string][]partReader{}, streams: map[string][]string{}, declared: c.declaredTopics(), disks: diskTotals(topo), produced: map[string]float64{}}
	for _, r := range written {
		w.writes += r
	}
	if pc, err := c.placementOf(ctx, topo); err == nil {
		w.broken = map[string][]placement.Broken{}
		for _, b := range placement.RuleBrokenParts(pc, func(placement.Partition) bool { return true }) {
			w.broken[b.Topic] = append(w.broken[b.Topic], b)
		}
	}
	for i := range topo.Topics {
		for _, p := range topo.Topics[i].Partitions {
			w.replicas += len(p.Replicas)
		}
	}
	in := loadInputsOf(topo, snap, written)
	byTopic := map[string][]diag.PartitionLoad{}
	for _, l := range diag.PartitionLoads(topo, in, nil) {
		byTopic[l.Topic] = append(byTopic[l.Topic], l)
	}
	w.loads = byTopic

	growing := map[[2]string]bool{}
	for _, l := range c.coll.Live().Lags {
		if l.Growing && l.Unreadable == "" {
			growing[[2]string{l.Group, l.Topic}] = true
		}
	}
	for gi := range topo.Groups {
		g := &topo.Groups[gi]
		if g.Type == "share" || g.Undescribed {
			continue
		}
		members := map[string]int{}
		for _, m := range g.Members {
			for topic, parts := range m.Assigned {
				if len(parts) > 0 {
					members[topic]++
				}
			}
		}
		streams := g.Type == streamsGroupType || g.Protocol == streamsAssignor
		var read []string
		for topic, n := range members {
			rd := partReader{Name: g.Name, Type: g.Type, Protocol: g.Protocol, Members: n, Growing: growing[[2]string{g.Name, topic}]}
			if tp := topo.Topic(topic); tp != nil {
				for _, p := range tp.Partitions {
					if r, ok := snap.ConsumeRate(g.Name, topic, p.ID); ok {
						rd.Read += r
					}
				}
			}
			w.readers[topic] = append(w.readers[topic], rd)
			read = append(read, topic)
		}
		if streams {
			for _, a := range read {
				for _, b := range read {
					if a != b && !slices.Contains(w.streams[a], b) {
						w.streams[a] = append(w.streams[a], b)
					}
				}
			}
		}
	}
	w.produced = producedOf(topo, snap)
	return w
}

// rated gives the world as it is with the rates of a later reading: what costs (sizes, replicas, placement, loads) is shared with
// w, only what is read from the rates of the collection (the production of the topics, what the groups read) is made again. The
// summaries are made again from it. w stays as it was.
func (w *partWorld) rated(snap *collector.Snapshot) *partWorld {
	n := &partWorld{c: w.c, declared: w.declared, topo: w.topo, loads: w.loads, streams: w.streams, disks: w.disks, replicas: w.replicas, writes: w.writes, broken: w.broken, counted: w.counted}
	n.readers = make(map[string][]partReader, len(w.readers))
	for topic, rds := range w.readers {
		tp := w.topo.Topic(topic)
		out := make([]partReader, len(rds))
		for i, rd := range rds {
			rd.Read = 0
			if tp != nil {
				for _, p := range tp.Partitions {
					if r, ok := snap.ConsumeRate(rd.Name, topic, p.ID); ok {
						rd.Read += r
					}
				}
			}
			out[i] = rd
		}
		n.readers[topic] = out
	}
	n.produced = producedOf(w.topo, snap)
	return n
}

// producedOf gives the messages per second written into each topic that has a measured rate, from the rates of the collection.
func producedOf(topo *source.Topology, snap *collector.Snapshot) map[string]float64 {
	out := map[string]float64{}
	for i := range topo.Topics {
		tp := &topo.Topics[i]
		sum, any := 0.0, false
		for _, p := range tp.Partitions {
			if r, ok := snap.Rate(tp.Name, p.ID); ok {
				sum, any = sum+r, true
			}
		}
		if any {
			out[tp.Name] = sum
		}
	}
	return out
}

// diskTotals gives the total of the fullest directory of each broker, as placementOf takes it.
func diskTotals(topo *source.Topology) map[int32]int64 {
	best := map[int32]source.LogDir{}
	for _, d := range topo.LogDirs {
		if d.Err != "" || d.Total <= 0 || d.Offline {
			continue
		}
		if o, ok := best[d.Broker]; !ok || float64(d.Usable)/float64(d.Total) < float64(o.Usable)/float64(o.Total) {
			best[d.Broker] = d
		}
	}
	out := make(map[int32]int64, len(best))
	for id, d := range best {
		out[id] = d.Total
	}
	return out
}

// verdictOf gives the verdict of a topic of the world.
func (w *partWorld) verdictOf(tp *source.Topic) *partitioning {
	in := partInput{
		Topic: tp, Nature: w.declared.natureOf(tp), Brokers: len(w.topo.Brokers), DiskOf: w.disks, Loads: w.loads[tp.Name],
		Compacted: hasCompaction(tp), Readers: w.readers[tp.Name], ProducedRecent: -1,
		ClusterReplicas: w.replicas, ClusterWrites: w.writes, MaxPartitions: w.c.Cfg.Actions.Guardrails.MaxPartitions, Cfg: w.c.partitioningCfg(),
	}
	if r, ok := w.produced[tp.Name]; ok {
		in.ProducedRecent = r
	}
	for _, name := range w.streams[tp.Name] {
		if o := w.topo.Topic(name); o != nil && len(o.Partitions) == len(tp.Partitions) {
			in.Copartitioned = append(in.Copartitioned, name)
		}
	}
	slices.Sort(in.Copartitioned)
	return partitioningOf(in)
}

// distributionOf gives the distribution of a topic of the world, with its verdict.
func (w *partWorld) distributionOf(tp *source.Topic) *distribution {
	d := distributionOf(distInput{Topic: tp, Brokers: w.topo.Brokers, Loads: w.loads[tp.Name], Broken: w.broken[tp.Name]})
	d.Partitioning = w.verdictOf(tp)
	return d
}
