package chronicle

import (
	"sort"
	"strconv"

	"koncierge/internal/source"
)

// Neighbours gives the objects one hop from o in a topology (the last reading, so what is true now, not at the date asked),
// one line per object, ordered by kind then name, at most MaxNear of them; more is how many were left out. A topic gets its groups (those that have a
// member assigned to it) and the brokers that hold its partitions; a group gets the topics assigned to its members and the
// brokers that lead them; a broker, as the cluster, has none here. Connectors, schemas and ACL are tied elsewhere (they are not in a topology).
func Neighbours(topo *source.Topology, o Object) (near []Near, more int) {
	if topo == nil {
		return nil, 0
	}
	seen := map[Object]string{}
	add := func(kind, name, rel string) { // one line per object: leading says more than holding a replica
		if old, ok := seen[Object{kind, name}]; !ok || old == RelHostedBy {
			seen[Object{kind, name}] = rel
		}
	}
	switch o.Kind {
	case KindTopic:
		if t := topo.Topic(o.Name); t != nil {
			for _, p := range t.Partitions {
				for _, b := range p.Replicas {
					add(KindBroker, strconv.Itoa(int(b)), RelHostedBy)
				}
				if p.Leader >= 0 {
					add(KindBroker, strconv.Itoa(int(p.Leader)), RelLeads)
				}
			}
		}
		for _, g := range topo.Groups {
			if readsTopic(g, o.Name) {
				add(KindGroup, g.Name, RelReadBy)
			}
		}
	case KindGroup:
		leaders := map[string]map[int32]int32{}
		for _, g := range topo.Groups {
			if g.Name != o.Name {
				continue
			}
			for _, m := range g.Members {
				for topic, parts := range m.Assigned {
					add(KindTopic, topic, RelReads)
					idx, ok := leaders[topic]
					if !ok { // the partitions of a topic indexed once by id: a topic of thousands of partitions is not read once per assigned one
						t := topo.Topic(topic)
						if t == nil {
							continue
						}
						idx = make(map[int32]int32, len(t.Partitions))
						for _, p := range t.Partitions {
							idx[p.ID] = p.Leader
						}
						leaders[topic] = idx
					}
					for _, id := range parts {
						if l, ok := idx[id]; ok && l >= 0 {
							add(KindBroker, strconv.Itoa(int(l)), RelLeads)
						}
					}
				}
			}
			if g.Coordinator >= 0 {
				add(KindBroker, strconv.Itoa(int(g.Coordinator)), RelCoordinate)
			}
		}
	}
	for o, rel := range seen {
		near = append(near, Near{o, rel})
	}
	kindOrder := map[string]int{KindBroker: 0, KindTopic: 1, KindGroup: 2}
	sort.Slice(near, func(i, j int) bool {
		a, b := near[i], near[j]
		if a.Kind != b.Kind {
			return kindOrder[a.Kind] < kindOrder[b.Kind]
		}
		if a.Name != b.Name {
			return naturalLess(a.Name, b.Name)
		}
		return false
	})
	if len(near) > MaxNear {
		more = len(near) - MaxNear
		near = near[:MaxNear]
	}
	return near, more
}

func readsTopic(g source.Group, topic string) bool {
	for _, m := range g.Members {
		if _, ok := m.Assigned[topic]; ok {
			return true
		}
	}
	return false
}

// naturalLess puts broker 2 before broker 10.
func naturalLess(a, b string) bool {
	x, e1 := strconv.Atoi(a)
	y, e2 := strconv.Atoi(b)
	if e1 == nil && e2 == nil {
		return x < y
	}
	return a < b
}
