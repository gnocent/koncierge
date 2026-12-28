package diag

import (
	"cmp"
	"slices"
	"strconv"

	"koncierge/internal/source"
)

// ReplicaLink is what the followers of a set of partitions copy from their leaders, from one broker to another, or from
// one rack to another: deduced from the placement collected, never measured. A follower copies at the rate of its
// partition, so the rate of a link is the sum of those of the partitions it carries.
type ReplicaLink struct {
	// From and To are broker ids in decimal, or rack names (the empty name stands for the brokers without a rack).
	From, To string
	// Rate is in msg/s, what the topics whose rate is known produce into the partitions carried; 0 when none is.
	Rate float64
	// Partitions counts the copies the link carries, OutOfSync those whose follower is not in the ISR (it copies, and has
	// not caught up), Unmeasured those of a topic whose rate is not known.
	Partitions, OutOfSync, Unmeasured int
	// Even says that a partition carried takes an equal share of its topic, not measured.
	Even bool
}

// ReplicaFlow is the replication of a set of topics, by broker and by rack, each list sorted by From then To.
type ReplicaFlow struct {
	Brokers, Racks []ReplicaLink
}

// ReplicaLinks deduces, from the placement of topics, the links of replication. rate tells the rate of a topic in msg/s
// and whether it is known; the rate of a topic is shared evenly between its partitions that have a leader (the flow
// shares it as they are measured, when they are). A partition without a leader carries nothing, nor does a replica that is offline. rackOf gives the rack of
// each broker; one missing, or without a rack, is in the rack "". Pure: no input or output, no clock.
func ReplicaLinks(topics []*source.Topic, rate func(topic string) (float64, bool), rackOf map[int32]string) ReplicaFlow {
	return replicaLinks(topics, rate, rackOf, nil)
}

// copiesFromLeader says that replica f of p copies it from the leader: a replica that is not the leader and not offline,
// in the ISR or not (one being added or late copies as well). The links of replication and the exchanges between racks
// count the copies by it.
func copiesFromLeader(p *source.Partition, f int32) bool {
	return f != p.Leader && !slices.Contains(p.Offline, f)
}

// replicaLinks is ReplicaLinks with the split of each topic between its partitions that shares gives, nil for equal ones.
func replicaLinks(topics []*source.Topic, rate func(topic string) (float64, bool), rackOf map[int32]string, shares func(*source.Topic) topicShares) ReplicaFlow {
	type key struct{ from, to string }
	byBroker, byRack := map[key]*ReplicaLink{}, map[key]*ReplicaLink{}
	add := func(m map[key]*ReplicaLink, from, to string, share float64, known, synced, even bool) {
		l := m[key{from, to}]
		if l == nil {
			l = &ReplicaLink{From: from, To: to}
			m[key{from, to}] = l
		}
		l.Partitions++
		l.Even = l.Even || even
		l.Rate += share
		if !known {
			l.Unmeasured++
		}
		if !synced {
			l.OutOfSync++
		}
	}
	for _, tp := range topics {
		live := online(tp)
		if live == 0 {
			continue
		}
		r, known := rate(tp.Name)
		var split topicShares
		if shares != nil {
			split = shares(tp)
		}
		even := split.even // false without shares: ReplicaLinks has nothing that could be measured
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			if p.Leader < 0 {
				continue
			}
			share := r / float64(live)
			if split.frac != nil && !even {
				share = r * split.frac[j]
			}
			if !known {
				share = 0
			}
			from := strconv.Itoa(int(p.Leader))
			for _, f := range p.Replicas {
				if !copiesFromLeader(p, f) {
					continue
				}
				// One being added is not a copy the partition misses.
				synced := slices.Contains(p.ISR, f) || slices.Contains(p.Adding, f)
				add(byBroker, from, strconv.Itoa(int(f)), share, known, synced, even)
				add(byRack, rackOf[p.Leader], rackOf[f], share, known, synced, even)
			}
		}
	}
	sorted := func(m map[key]*ReplicaLink) []ReplicaLink {
		out := make([]ReplicaLink, 0, len(m))
		for _, l := range m {
			out = append(out, *l)
		}
		slices.SortFunc(out, func(a, b ReplicaLink) int { return cmp.Or(cmp.Compare(a.From, b.From), cmp.Compare(a.To, b.To)) })
		return out
	}
	return ReplicaFlow{Brokers: sorted(byBroker), Racks: sorted(byRack)}
}

// flowLinks gives the links of replication as links of a flow: by rack when racks, else by broker; with broker, only
// by broker and only those that touch it. Their ids are those of the nodes of the flow ("r:" and "b:").
func (r ReplicaFlow) flowLinks(racks bool, broker string) []FlowLink {
	asked := map[string]bool{}
	for id := range brokerIDs(broker) {
		asked[strconv.Itoa(int(id))] = true
	}
	list, prefix := r.Brokers, "b:"
	if racks && broker == "" {
		list, prefix = r.Racks, "r:"
	}
	var out []FlowLink
	for _, l := range list {
		if broker != "" && !asked[l.From] && !asked[l.To] {
			continue
		}
		out = append(out, FlowLink{Source: prefix + l.From, Target: prefix + l.To, Kind: LinkReplica, Rate: l.Rate, Approx: true, Even: l.Even,
			Replica: &ReplicaInfo{Partitions: l.Partitions, OutOfSync: l.OutOfSync, Unmeasured: l.Unmeasured}})
	}
	return out
}
