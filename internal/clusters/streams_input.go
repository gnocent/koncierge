package clusters

import (
	"context"
	"slices"

	"koncierge/internal/source"
	"koncierge/internal/streams"
)

// streamsFacts is what the background pass of the Kafka Streams applications reads of a topology beyond the
// deduction: the members of the described groups, the groups whose reading is not whole, the sizes of the leaders
// of the internal topics, their replication factor and cleanup policy, their identifiers. It asks nothing of Kafka.
type streamsFacts struct {
	// Members are the members of a group, by group name; a group that is undescribed or unread has no entry
	// (its members are unknown, not none).
	Members map[string][]streams.Member
	// Undescribed are the groups whose description failed or was refused; Unread those whose coordinator did not answer.
	Undescribed map[string]bool
	Unread      map[string]bool
	// Incomplete: a coordinator did not answer, a group absent may exist.
	Incomplete bool
	// NoDescribe: the account has not Describe on the cluster, so groups may be hidden from it (rights unknown is not missing).
	NoDescribe bool
	// Sizes maps a topic to the size of the leader of each partition, -1 when it is not known.
	Sizes map[string][]int64
	// MembersWhy says why the members of a group are unknown (a Why code); SizeWhy why a size of a topic is (the code of
	// the strongest cause among its partitions). Only what the collection knows: otherwise WhyUnknown.
	MembersWhy map[string]string
	SizeWhy    map[string]string
	// Topics are the replication factor and the cleanup policy of the topics, for the checks.
	Topics map[string]streams.TopicFacts
	// IDs maps a topic to its identifier.
	IDs map[string]string
}

// streamsFactsOf reads the facts of the groups named and the topics named from a topology. noDescribe is the
// reading of the rights, see (*Cluster).describeRights: here denied, the rights known without Describe (the caller sets NoDescribe
// apart when the rights are only unknown).
func streamsFactsOf(topo *source.Topology, groups, topics []string, noDescribe bool) streamsFacts {
	f := streamsFacts{
		Members: map[string][]streams.Member{}, Undescribed: map[string]bool{}, Unread: map[string]bool{},
		Incomplete: topo.GroupsIncomplete, NoDescribe: noDescribe,
		Sizes: map[string][]int64{}, Topics: map[string]streams.TopicFacts{}, IDs: map[string]string{},
		MembersWhy: map[string]string{}, SizeWhy: map[string]string{},
	}
	byGroup := make(map[string]*source.Group, len(topo.Groups))
	for i := range topo.Groups {
		byGroup[topo.Groups[i].Name] = &topo.Groups[i]
	}
	for _, name := range groups {
		g := byGroup[name]
		switch {
		case g == nil:
			continue
		case topo.GroupUnread(name):
			f.Unread[name] = true
			f.MembersWhy[name] = WhyCoordinatorSilent
		case g.Undescribed:
			f.Undescribed[name] = true
			f.MembersWhy[name] = WhyDescribeFailed
			if noDescribe {
				f.MembersWhy[name] = WhyDescribeDenied
			}
		default:
			f.Members[name] = streamsMembersOf(g.Members)
		}
	}
	wanted := make(map[string]bool, len(topics))
	for _, t := range topics {
		wanted[t] = true
	}
	slot := map[string]map[int32]int{}
	partOf := map[string][]int32{}
	leader := map[string]map[int32]int32{}
	for i := range topo.Topics {
		t := &topo.Topics[i]
		if !wanted[t.Name] {
			continue
		}
		f.IDs[t.Name] = t.ID
		facts := streams.TopicFacts{Topic: t.Name, CleanupPolicy: t.CleanupPolicy}
		l := make(map[int32]int, len(t.Partitions))
		ld := make(map[int32]int32, len(t.Partitions))
		sizes := make([]int64, len(t.Partitions))
		partOf[t.Name] = make([]int32, len(t.Partitions))
		for k, p := range t.Partitions {
			partOf[t.Name][k] = p.ID
			l[p.ID] = k
			ld[p.ID] = p.Leader
			sizes[k] = -1
			if n := int32(len(p.Replicas)); facts.Replicas == 0 || (n > 0 && int(n) < facts.Replicas) {
				facts.Replicas = int(n)
			}
		}
		if facts.Replicas == 1 {
			for _, p := range t.Partitions {
				if len(p.Replicas) == 1 && !slices.Contains(facts.Brokers, p.Replicas[0]) {
					facts.Brokers = append(facts.Brokers, p.Replicas[0])
				}
			}
			slices.Sort(facts.Brokers)
		}
		slot[t.Name], leader[t.Name] = l, ld
		f.Sizes[t.Name] = sizes
		f.Topics[t.Name] = facts
	}
	for _, r := range topo.ReplicaSizes {
		k, ok := slot[r.Topic][r.Partition]
		if !ok || leader[r.Topic][r.Partition] != r.Broker || slices.Contains(topo.LogDirsKept, r.Broker) {
			continue
		}
		f.Sizes[r.Topic][k] = r.Size
	}
	for name, sizes := range f.Sizes {
		for k, s := range sizes {
			if s >= 0 {
				continue
			}
			why := WhyUnknown
			switch {
			case slices.Contains(topo.LogDirsKept, leader[name][partOf[name][k]]):
				why = WhyBrokerSilent
			case noDescribe:
				why = WhyDescribeDenied
			}
			f.SizeWhy[name] = strongerWhy(f.SizeWhy[name], why)
		}
	}
	return f
}

// The codes that say why something is unknown on the pages of the applications: only what the collection knows, never
// a cause guessed. WhyUnknown: it does not know.
const (
	WhyDescribeDenied    = "describe_denied"    // the account has not Describe on the cluster
	WhyCoordinatorSilent = "coordinator_silent" // the coordinator of the group did not answer
	WhyDescribeFailed    = "describe_failed"    // the description of the group failed or was refused, the cause is not told
	WhyBrokerSilent      = "broker_silent"      // the sizes of the broker are those kept from before its silence
	WhyUnknown           = "unknown"
)

// strongerWhy keeps the more precise of two causes of a size that is unknown.
func strongerWhy(a, b string) string {
	rank := func(w string) int {
		switch w {
		case WhyBrokerSilent:
			return 3
		case WhyDescribeDenied:
			return 2
		case WhyUnknown:
			return 1
		}
		return 0
	}
	if rank(b) > rank(a) {
		return b
	}
	return a
}

// streamsSizeWhy says why the size of each store of an application is unknown (by changelog, only the stores that are) and
// the cause of the total (the strongest).
func streamsSizeWhy(app *streams.Application, f streamsFacts) (map[string]string, string) {
	out := map[string]string{}
	total := ""
	for _, s := range app.Stores {
		sz := f.Sizes[s.Changelog]
		missing := len(sz) == 0
		for _, b := range sz {
			missing = missing || b < 0
		}
		if !missing {
			continue
		}
		why := f.SizeWhy[s.Changelog]
		if why == "" {
			why = WhyUnknown
		}
		out[s.Changelog] = why
		total = strongerWhy(total, why)
	}
	return out, total
}

// streamsMembersOf turns the members of a group into what the instances are told from.
func streamsMembersOf(ms []source.Member) []streams.Member {
	out := make([]streams.Member, len(ms))
	for i, m := range ms {
		out[i] = streams.Member{ID: m.ID, ClientID: m.ClientID, Host: m.ClientHost, Assigned: m.Assigned}
	}
	return out
}

// noDescribeOnCluster says that the orphans must not be judged: the account has not Describe on the cluster, so groups may be
// hidden from it (arbitration 9). Only DescribeCluster is asked. On a real Kafka, a cluster whose rights the brokers do not say
// or a failed reading is "not judged" too. A source that cannot be asked (the simulator) leaves it false.
func (c *Cluster) noDescribeOnCluster(ctx context.Context) bool {
	notJudged, _ := c.describeRights(ctx)
	return notJudged
}

// describeRights gives the two things the rights say: notJudged (the orphans must not be judged: no Describe, or rights not
// said, or a failed reading) and denied (the rights are known and hold no Describe: the only case the screen may say
// describe_denied, never an error or a right not told).
func (c *Cluster) describeRights(ctx context.Context) (notJudged, denied bool) {
	rr, ok := c.src.(source.ClusterRightsReader)
	if !ok {
		return false, false
	}
	ops, known, err := rr.ClusterAuthorizedOperations(ctx)
	if err != nil || !known {
		return true, false
	}
	d := !slices.Contains(ops, "Describe")
	return d, d
}
