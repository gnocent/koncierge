package diag

import (
	"cmp"
	"slices"
	"strings"
)

// ScopeCluster takes every broker, beside the scopes of a failure domain.
const ScopeCluster = "cluster"

// What the topics of a broker are sorted by.
const (
	PlaceByLed    = "led"
	PlaceByBytes  = "bytes"
	PlaceByCopies = "copies"
)

// PlaceTopic is what one broker holds of a topic: the partitions it leads, its other replicas and their size.
type PlaceTopic struct {
	Name   string `json:"name"`
	Family string `json:"family"`
	Led    int    `json:"led"`
	Copies int    `json:"copies"`
	// Bytes is -1 when the size of one of these replicas is not known.
	Bytes int64 `json:"bytes"`
}

// PlaceBroker is one broker with its heaviest topics, TopicsTotal counting all those it holds a replica of.
type PlaceBroker struct {
	ID          int32        `json:"id"`
	TopicsTotal int          `json:"topics_total"`
	Topics      []PlaceTopic `json:"topics"`
}

// PlaceView is the brokers of a place, by id.
type PlaceView struct {
	Brokers []PlaceBroker `json:"brokers"`
}

// PlaceTopics gives, for each broker of the scope (ScopeCluster, without a name, or a rack, a machine or a broker), its
// first topics by what by says. False when no broker is in the scope asked by name.
func PlaceTopics(in Input, scope, name, by string, top int, family func(string) string) (PlaceView, bool) {
	l := newLayout(in)
	ids := l.ids
	if scope != ScopeCluster {
		if ids = l.members(scope, name); len(ids) == 0 {
			return PlaceView{}, false
		}
	}
	type key struct {
		topic     string
		partition int32
		broker    int32
	}
	sizes := make(map[key]int64, len(in.Topology.ReplicaSizes))
	for _, s := range in.Topology.ReplicaSizes {
		sizes[key{s.Topic, s.Partition, s.Broker}] = s.Size
	}
	topics := make(map[int32][]PlaceTopic, len(ids))
	for _, id := range ids {
		topics[id] = []PlaceTopic{}
	}
	for i := range in.Topology.Topics {
		tp := &in.Topology.Topics[i]
		held := map[int32]*PlaceTopic{}
		for _, p := range tp.Partitions {
			for _, id := range p.Replicas {
				if _, asked := topics[id]; !asked {
					continue
				}
				h := held[id]
				if h == nil {
					h = &PlaceTopic{Name: tp.Name}
					held[id] = h
				}
				if p.Leader == id {
					h.Led++
				} else {
					h.Copies++
				}
				size, known := sizes[key{tp.Name, p.ID, id}]
				switch {
				case !known:
					h.Bytes = -1
				case h.Bytes >= 0:
					h.Bytes += size
				}
			}
		}
		for id, h := range held {
			topics[id] = append(topics[id], *h)
		}
	}
	measure := func(t PlaceTopic) int64 {
		switch by {
		case PlaceByBytes:
			return t.Bytes
		case PlaceByCopies:
			return int64(t.Copies)
		}
		return int64(t.Led)
	}
	out := PlaceView{Brokers: make([]PlaceBroker, 0, len(ids))}
	for _, id := range ids {
		all := topics[id]
		slices.SortFunc(all, func(a, b PlaceTopic) int {
			return cmp.Or(cmp.Compare(measure(b), measure(a)), cmp.Compare(b.Led+b.Copies, a.Led+a.Copies), strings.Compare(a.Name, b.Name))
		})
		b := PlaceBroker{ID: id, TopicsTotal: len(all), Topics: slices.Clone(all[:min(max(top, 0), len(all))])}
		for i := range b.Topics {
			b.Topics[i].Family = family(b.Topics[i].Name)
		}
		out.Brokers = append(out.Brokers, b)
	}
	return out, true
}
