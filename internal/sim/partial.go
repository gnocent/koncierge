package sim

import (
	"context"
	"slices"
	"time"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// The reading of the preset partial: it is complete for its first seconds, then, for good, lacks a part of the
// cluster, as the reading served by a broker that lags behind its peers. The collector takes its reference in the
// first seconds and the topology that follows lacks topics, and partitions of one more.
const (
	// partialAfter is when the reading begins to lack, from the start of the source.
	partialAfter = 10 * time.Second
	// partialHalf is the topic that is read with the half of its partitions.
	partialHalf = "clickstream"
)

// partialLost are the topics that the reading lacks altogether; orders is read to the end, and the topics of the
// system are not touched.
var partialLost = []string{"payments", "audit-log", "hot-events"}

// Partial is the simulator as the preset partial serves it: the cluster is the simulator's, whole and well, but the
// readings of its topology lack a part of it after partialAfter, and never come back. It is also the other brokers
// of the cluster, which give the second opinion (collector.OpinionSource) from the whole state: they are not late,
// they say what the cluster holds. The simulator that is not wrapped has no opinion: it is never said to read
// incompletely, which is the limit of a source without one.
type Partial struct {
	*Cluster
	from time.Time
}

// NewPartial wraps c for the preset partial; the time of its readings is counted from now.
func NewPartial(c *Cluster) *Partial { return &Partial{Cluster: c, from: c.clk.Now()} }

// Topology is the reading of the simulator, cut once partialAfter has passed.
func (p *Partial) Topology(ctx context.Context) (*source.Topology, error) {
	t, err := p.Cluster.Topology(ctx)
	if err != nil || p.clk.Now().Sub(p.from) < partialAfter {
		return t, err
	}
	kept := t.Topics[:0] // the reading is new at each call
	for _, tp := range t.Topics {
		switch {
		case slices.Contains(partialLost, tp.Name):
			continue
		case tp.Name == partialHalf:
			tp.Partitions = tp.Partitions[:len(tp.Partitions)/2]
		}
		kept = append(kept, tp)
	}
	t.Topics = kept
	t.ReplicaSizes = slices.DeleteFunc(t.ReplicaSizes, func(r source.ReplicaSize) bool {
		tp := t.Topic(r.Topic)
		return tp == nil || int(r.Partition) >= len(tp.Partitions)
	})
	return t, nil
}

// others are the brokers of the reading other than the one that served it, in order of ID, n of them at most.
func others(topo *source.Topology, n int) []int32 {
	var ids []int32
	for _, b := range topo.Brokers {
		if len(ids) < n && (topo.ReadBy == nil || b.ID != *topo.ReadBy) {
			ids = append(ids, b.ID)
		}
	}
	return ids
}

// TopicsOpinions answers for the other brokers, which know the whole cluster.
func (p *Partial) TopicsOpinions(ctx context.Context, topo *source.Topology, names []string, n int, stop func(source.TopicsOpinion) bool) ([]source.TopicsOpinion, error) {
	full, err := p.Cluster.Topology(ctx)
	if err != nil {
		return nil, err
	}
	var out []source.TopicsOpinion
	for _, id := range others(topo, n) {
		views := make(map[string]kafkaclient.TopicView, len(names))
		for _, name := range names {
			if t := full.Topic(name); t != nil {
				views[name] = kafkaclient.TopicView{Known: true, ID: t.ID, Partitions: len(t.Partitions)}
			} else {
				views[name] = kafkaclient.TopicView{}
			}
		}
		o := source.TopicsOpinion{Broker: id, Topics: views}
		out = append(out, o)
		if stop != nil && stop(o) {
			break
		}
	}
	return out, nil
}

// TotalOpinion gives the total of the partitions that the first of the other brokers lists: all of them.
func (p *Partial) TotalOpinion(ctx context.Context, topo *source.Topology) (int, int32, bool, error) {
	full, err := p.Cluster.Topology(ctx)
	if err != nil {
		return 0, 0, false, err
	}
	ids := others(topo, 1)
	if len(ids) == 0 {
		return 0, 0, false, nil
	}
	return full.Counts().Partitions, ids[0], true, nil
}
