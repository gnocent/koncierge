package moves

import (
	"slices"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

// BrokerLeads is how many partitions a broker leads before a job of leaders and once it is over.
type BrokerLeads struct {
	Broker int32 `json:"broker"`
	// Before is left out when the job has already elected a partition whose order it kept: who led it before is not written.
	Before *int `json:"before,omitempty"`
	After  int  `json:"after"`
}

// LeadersOf works out, from the leaders of the capture and all the partitions of a job of leaders, what each broker led before the
// job and will lead after it, sorted: what the job has done is taken back, what it has left to do is added. A partition that failed
// or was cancelled counts in neither. nil without a capture.
func LeadersOf(items []store.MoveItem, topo *source.Topology) []BrokerLeads {
	if topo == nil {
		return nil
	}
	now := map[source.PartitionRef]int32{}
	before, after := map[int32]int{}, map[int32]int{}
	for _, b := range topo.Brokers {
		before[b.ID], after[b.ID] = 0, 0
	}
	for _, tp := range topo.Topics {
		for _, p := range tp.Partitions {
			if p.Leader < 0 {
				continue
			}
			now[source.PartitionRef{Topic: tp.Name, Partition: p.ID}] = p.Leader
			before[p.Leader]++
			after[p.Leader]++
		}
	}
	unknown := false
	for _, it := range items {
		leader, ok := now[refOf(it)]
		if !ok || len(it.After) == 0 || it.State == store.ItemFailed || it.State == store.ItemCancelled {
			continue
		}
		target := it.After[0]
		switch {
		case leader != target:
			after[leader]--
			after[target]++
		case it.State != store.ItemDone:
		case it.Election():
			unknown = true
		case len(it.Before) > 0:
			// The first replica of the former order led, unless the partition was already led elsewhere.
			before[target]--
			before[it.Before[0]]++
		}
	}
	ids := make([]int32, 0, len(after))
	for id := range after {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	out := make([]BrokerLeads, len(ids))
	for i, id := range ids {
		out[i] = BrokerLeads{Broker: id, After: after[id]}
		if !unknown {
			n := before[id]
			out[i].Before = &n
		}
	}
	return out
}
