package clusters

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
)

// adviceIndex is what the advice of the brokers, machines and racks rests on, made once for a reading: every page asks
// for it, and none of them is worth a pass over the partitions.
type adviceIndex struct {
	in        diag.Input
	m         diag.Map
	brokers   map[int32]*adviceBroker
	uneven    unevenObjects
	exposures diag.Exposures
	disks     []satItem
	// partitions are those of each topic, as their leader holds them.
	partitions map[string][]ledPartition
	// says, machines and racks are what is said of each, judged once for the reading.
	says            map[int32]objectSays
	machines, racks map[string]objectSays
}

// adviceBroker is what the index holds of one broker.
type adviceBroker struct {
	groups []diag.BrokerGroup
	// drainedAt is when it was emptied on purpose, 0 when it was not.
	drainedAt int64
}

// ledPartition is what its leader has of a partition: the messages written per second, known or not, and the size of its
// copy there, 0 when not read or without a leader.
type ledPartition struct {
	id     int32
	leader int32
	msgs   float64
	known  bool
	size   int64
}

// partitionOf gives a partition of a topic, in the order of the reading, where its number is most often its place.
func partitionOf(of []ledPartition, id int32) *ledPartition {
	if i := int(id); i >= 0 && i < len(of) && of[i].id == id {
		return &of[i]
	}
	if i := slices.IndexFunc(of, func(p ledPartition) bool { return p.id == id }); i >= 0 {
		return &of[i]
	}
	return nil
}

// adviceIndex gives the index of the reading of v, nil for a past date, which is not advised on. One construction at a
// time, carried through even if the page that asked for it leaves: the others are waiting for it.
func (h *handlers) adviceIndex(ctx context.Context, c *Cluster, v *view) (*adviceIndex, error) {
	if !v.Live {
		return nil, nil
	}
	slot := h.reg.clk.Now().Unix() / int64(collector.StepAgg)
	// A broker may fall silent between two readings of the topology: each set of silent brokers has its index.
	mute := fmt.Sprint(slices.Sorted(maps.Keys(v.stale())))
	x, err := c.adviceMemo.once(mute, v.Topology, slot, func() (any, error) {
		return h.buildAdviceIndex(context.WithoutCancel(ctx), c, v)
	})
	if err != nil {
		return nil, err
	}
	return x.(*adviceIndex), nil
}

func (h *handlers) buildAdviceIndex(ctx context.Context, c *Cluster, v *view) (*adviceIndex, error) {
	in, err := c.input(ctx, v)
	if err != nil {
		return nil, err
	}
	c.diskTrend(ctx, v, &in)
	c.projectRetention(ctx, v, in.Lags)
	x := &adviceIndex{in: in, m: diag.BuildMap(in), brokers: map[int32]*adviceBroker{}, partitions: make(map[string][]ledPartition, len(v.Topology.Topics))}
	at := func(id int32) *adviceBroker {
		if x.brokers[id] == nil {
			x.brokers[id] = &adviceBroker{}
		}
		return x.brokers[id]
	}
	t := v.Topology

	rate := v.partitionRate()
	for i := range t.Topics {
		tp := &t.Topics[i]
		of := make([]ledPartition, len(tp.Partitions))
		for j, p := range tp.Partitions {
			of[j] = ledPartition{id: p.ID, leader: p.Leader}
			if p.Leader >= 0 {
				of[j].msgs, of[j].known = rate(tp.Name, p.ID)
			}
		}
		x.partitions[tp.Name] = of
	}
	// The sizes come topic by topic most often: the last one is kept at hand.
	var name string
	var of []ledPartition
	for _, s := range t.ReplicaSizes {
		if s.Topic != name {
			name, of = s.Topic, x.partitions[s.Topic]
		}
		if p := partitionOf(of, s.Partition); p != nil && p.leader == s.Broker {
			p.size += s.Size
		}
	}
	for id, groups := range diag.BrokerGroups(t, v.Snapshot.Offsets, v.Snapshot.Lag) {
		at(id).groups = groups
	}

	var emptied []diag.LotBroker
	for _, rack := range x.m.Racks {
		for _, machine := range rack.Machines {
			for _, b := range machine.Brokers {
				at(b.ID)
				if state := diag.LotState(b.Fenced, b.Lost, b.StaleSince > 0, b.Replicas == 0); state == diag.LotEmpty {
					emptied = append(emptied, diag.LotBroker{ID: b.ID, State: state})
				}
			}
		}
	}
	if err := c.dateDrained(ctx, v, emptied); err != nil {
		return nil, err
	}
	for _, b := range emptied {
		x.brokers[b.ID].drainedAt = b.DrainedAt
	}

	x.uneven = h.unevenOf(ctx, c, v, func() diag.Map { return x.m })
	if kept, ok := c.exposeMemo.get(scopeAll, t, 0); ok {
		x.exposures = kept.(diag.Exposures)
	} else {
		x.exposures = diag.ExposeAll(in)
		c.exposeMemo.put(scopeAll, t, 0, x.exposures)
	}
	x.disks, _ = c.disks(ctx)
	return x, h.judgeObjects(ctx, c, v, x)
}
