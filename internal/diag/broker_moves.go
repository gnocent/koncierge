package diag

import (
	"cmp"
	"slices"

	"koncierge/internal/source"
)

// BrokerMove is a partition that a reassignment brings to a broker or takes from it.
type BrokerMove struct {
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
	// Direction is "in" (the broker is in Adding) or "out" (in Removing).
	Direction string `json:"direction"`
	// Copied is the size of the replica on the broker, ToCopy that of the leader's (what the replica must reach); both -1 when a size
	// is not read. For a replica that leaves, Copied is what the broker will free.
	Copied int64 `json:"copied"`
	ToCopy int64 `json:"to_copy"`
}

// BrokerMoves is what the reassignments in progress do to a broker.
type BrokerMoves struct {
	In  int `json:"in"`
	Out int `json:"out"`
	// Copied and ToCopy sum the incoming replicas whose sizes are read; Free is what the outgoing ones hold.
	Copied int64 `json:"copied"`
	ToCopy int64 `json:"to_copy"`
	Free   int64 `json:"free"`
	// Rate is the bytes per second that the incoming replicas gained between the two readings of the sizes, nil without two readings
	// or without an incoming replica present in both.
	Rate *float64 `json:"rate,omitempty"`
	// Items are the partitions, the ones with the most left to copy first, at most limit.
	Items []BrokerMove `json:"items,omitempty"`
}

// BrokerMovesOf lists the reassignments that touch broker id. sizes are those read at nowAt (ms), before those read at beforeAt.
func BrokerMovesOf(t *source.Topology, sizes, before []source.ReplicaSize, nowAt, beforeAt int64, id int32, limit int) BrokerMoves {
	key := func(topic string, p, b int32) string { return source.PartitionKey(topic, p) + "@" + itoa(b) }
	now := make(map[string]int64, len(sizes))
	for _, s := range sizes {
		now[key(s.Topic, s.Partition, s.Broker)] = s.Size
	}
	prev := make(map[string]int64, len(before))
	for _, s := range before {
		prev[key(s.Topic, s.Partition, s.Broker)] = s.Size
	}
	var out BrokerMoves
	var gained int64
	measured := false
	for i := range t.Topics {
		tp := &t.Topics[i]
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			in, leaving := slices.Contains(p.Adding, id), slices.Contains(p.Removing, id)
			if !in && !leaving {
				continue
			}
			m := BrokerMove{Topic: tp.Name, Partition: p.ID, Direction: "in", Copied: -1, ToCopy: -1}
			mine, okM := now[key(tp.Name, p.ID, id)]
			if okM {
				m.Copied = mine
			}
			if leaving && !in {
				m.Direction = "out"
				out.Out++
				out.Free += max(mine, 0)
				out.Items = append(out.Items, m)
				continue
			}
			out.In++
			if lead, ok := now[key(tp.Name, p.ID, p.Leader)]; ok && p.Leader >= 0 {
				m.ToCopy = lead
			}
			if m.Copied >= 0 && m.ToCopy >= 0 {
				out.Copied += min(m.Copied, m.ToCopy)
				out.ToCopy += m.ToCopy
			}
			if b, ok := prev[key(tp.Name, p.ID, id)]; ok && okM && beforeAt > 0 && nowAt > beforeAt {
				gained += max(mine-b, 0)
				measured = true
			}
			out.Items = append(out.Items, m)
		}
	}
	if measured {
		r := float64(gained) / (float64(nowAt-beforeAt) / 1000)
		out.Rate = &r
	}
	slices.SortStableFunc(out.Items, func(a, b BrokerMove) int {
		return cmp.Or(cmp.Compare(b.ToCopy-max(b.Copied, 0), a.ToCopy-max(a.Copied, 0)), cmp.Compare(a.Topic, b.Topic), cmp.Compare(a.Partition, b.Partition))
	})
	if limit >= 0 && len(out.Items) > limit {
		out.Items = out.Items[:limit]
	}
	return out
}
