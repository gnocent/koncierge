package diag

import (
	"maps"
	"runtime"
	"slices"
	"sync"
	"weak"

	"koncierge/internal/source"
)

// BrokerLoad is what one broker carries of a physical flow, whatever the level: never gathered by rack, never folded.
type BrokerLoad struct {
	ID   int32  `json:"id"`
	Rack string `json:"rack"`
	// Rate is what is produced into the partitions it leads, Read what is read from its copies, Replication what it
	// copies as a follower, in msg/s, all of what the flow shows.
	Rate        float64 `json:"rate"`
	Read        float64 `json:"read"`
	Replication float64 `json:"replication"`
	// RatePartial says that a rate that is not measured is missing from one of the three: they are then floors.
	RatePartial bool `json:"rate_partial,omitempty"`
	// BytesRate, ReadBytesRate and ReplicationBytesRate are the three in bytes/s, estimates (the rate of each topic times the mean size
	// of its messages); absent when no mean size is known. The flag of each says that a topic with a rate and no mean size is missing.
	BytesRate               *float64 `json:"bytes_rate,omitempty"`
	BytesPartial            bool     `json:"bytes_partial,omitempty"`
	ReadBytesRate           *float64 `json:"read_bytes_rate,omitempty"`
	ReadBytesPartial        bool     `json:"read_bytes_partial,omitempty"`
	ReplicationBytesRate    *float64 `json:"replication_bytes_rate,omitempty"`
	ReplicationBytesPartial bool     `json:"replication_bytes_partial,omitempty"`
	// Partitions are those of the flow it leads; Replicas those it holds in the whole cluster, 0 for an empty broker.
	Partitions int `json:"partitions"`
	Replicas   int `json:"replicas"`
	// Coordinates is how many of the groups of the flow it coordinates.
	Coordinates int `json:"coordinates"`
	// Down says that the listing does not give it: isolated (Topology.Fenced), or cited by a replica only.
	Down bool `json:"down"`
	// Uneven says that all it carries stands out of the brokers that are there and not empty (see Uneven).
	Uneven bool `json:"uneven"`
	// aside is a broker that the collection set aside (Input.Stale): its figures are old, out of the lot.
	aside bool

	bytes, readBytes, copyBytes bytesSum
}

func (b *BrokerLoad) total() float64 { return b.Rate + b.Read + b.Replication }

func (b *BrokerLoad) lacks(unmeasured bool) { b.RatePartial = b.RatePartial || unmeasured }

type brokerLoads map[int32]*BrokerLoad

// newBrokerLoads holds every broker of the cluster: those listed, the isolated ones and those a replica cites.
func newBrokerLoads(in Input) brokerLoads {
	loads := brokerLoads{}
	for _, b := range in.Topology.Brokers {
		loads[b.ID] = &BrokerLoad{ID: b.ID, Rack: b.Rack}
	}
	for id := range in.Stale {
		if b := loads[id]; b != nil {
			b.aside = true
		}
	}
	absent := func(id int32, rack func() string) *BrokerLoad {
		b := loads[id]
		if b == nil {
			b = &BrokerLoad{ID: id, Rack: rack(), Down: true}
			loads[id] = b
		}
		return b
	}
	for _, f := range in.Topology.Fenced {
		absent(f.ID, func() string { return f.Rack }).Down = true
	}
	for i := range in.Topology.Topics {
		for _, p := range in.Topology.Topics[i].Partitions {
			for _, r := range p.Replicas {
				absent(r, func() string { return in.Known[r].Rack }).Replicas++
			}
		}
	}
	return loads
}

// brokerCounts keeps countBrokers by topology (weak.Pointer[source.Topology] -> int), which is not written to once read:
// it walks every replica, and a flow is built several times over the same one.
var brokerCounts sync.Map

// countBrokers is how many brokers newBrokerLoads holds: listed, isolated or cited by a replica.
func countBrokers(in Input) int {
	key := weak.Make(in.Topology)
	if n, ok := brokerCounts.Load(key); ok {
		return n.(int)
	}
	ids := map[int32]bool{}
	for _, b := range in.Topology.Brokers {
		ids[b.ID] = true
	}
	for _, f := range in.Topology.Fenced {
		ids[f.ID] = true
	}
	for i := range in.Topology.Topics {
		for _, p := range in.Topology.Topics[i].Partitions {
			for _, r := range p.Replicas {
				ids[r] = true
			}
		}
	}
	if _, loaded := brokerCounts.LoadOrStore(key, len(ids)); !loaded {
		runtime.AddCleanup(in.Topology, func(k weak.Pointer[source.Topology]) { brokerCounts.Delete(k) }, key)
	}
	return len(ids)
}

// at gives the load of a broker; one that nothing tells of is counted apart and left out.
func (l brokerLoads) at(id int32) *BrokerLoad {
	if b := l[id]; b != nil {
		return b
	}
	return &BrokerLoad{}
}

// list gives the brokers by id and the median of what those that are there and hold or lead a partition of the topics
// shown carry: under a zoom, the others say nothing of it. There is no median when none of them has a figure. The uneven
// ones are marked when judge says so.
func (l brokerLoads) list(shown []*source.Topic, judge bool) ([]BrokerLoad, *float64) {
	in := map[int32]bool{}
	for _, tp := range shown {
		for _, p := range tp.Partitions {
			in[p.Leader] = true
			for _, r := range p.Replicas {
				in[r] = true
			}
		}
	}
	ids := slices.Sorted(maps.Keys(l))
	var totals []float64
	for _, id := range ids {
		// A 0 that lacks a rate is not a measure.
		if b := l[id]; !b.Down && !b.aside && in[id] && !(b.RatePartial && b.total() == 0) {
			totals = append(totals, b.total())
		}
	}
	lot := LotOf(totals, 1)
	out := make([]BrokerLoad, 0, len(ids))
	for _, id := range ids {
		b := *l[id]
		_, verdict := lot.Judge(b.total())
		b.BytesRate, b.BytesPartial = b.bytes.value()
		b.ReadBytesRate, b.ReadBytesPartial = b.readBytes.value()
		b.ReplicationBytesRate, b.ReplicationBytesPartial = b.copyBytes.value()
		b.Uneven = judge && !b.Down && !b.aside && in[id] && verdict == LotOver
		out = append(out, b)
	}
	if len(totals) == 0 {
		return out, nil
	}
	return out, &lot.Median
}
