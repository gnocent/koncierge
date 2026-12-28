package diag

import (
	"slices"

	"koncierge/internal/source"
)

// KindLeadersNotPreferred is the problem of the partitions that a broker leads that is not their preferred replica (the
// first of their replicas) while the preferred one is alive and in the ISR: low, and the leaders could be elected back.
// It is not a problem at once (a restart puts them there, and the election undoes it): the clusters package says it
// after ten minutes without a break (clusters/preferred.go), and the alerts leave it out by default.
const KindLeadersNotPreferred = "leaders_not_preferred"

// PreferredIssue reads the partitions that are led by another broker than their preferred one. A partition counts when
// it has a leader, more than one replica, no move in progress, and its preferred replica is a broker of the cluster
// that is in its ISR. The objects are the brokers that should lead and do not, with the partitions they lack; Counts
// gives all the partitions, and the share of the cluster is these over its partitions (the counters of the cluster).
func PreferredIssue(in Input) (Issue, bool) {
	is, _, ok := preferredAway(in, nil)
	return is, ok
}

// PreferredIssueOf is PreferredIssue for the partitions (source.PartitionKey) that keep says count: the brokers and the items
// are those of these partitions only.
func PreferredIssueOf(in Input, keep func(key string) bool) (Issue, bool) {
	is, _, ok := preferredAway(in, keep)
	return is, ok
}

// PreferredAway names the partitions (source.PartitionKey) whose leader is not their preferred replica, which PreferredIssue counts.
func PreferredAway(in Input) []string {
	_, keys, _ := preferredAway(in, nil)
	return keys
}

func preferredAway(in Input, keep func(key string) bool) (Issue, []string, bool) {
	if in.Topology == nil {
		return Issue{}, nil, false
	}
	var keys []string
	lacking := map[string]int{}
	var brokers []int32
	n := 0
	for i := range in.Topology.Topics {
		for _, p := range in.Topology.Topics[i].Partitions {
			if p.Away() != source.AwayFixable {
				continue
			}
			// A preferred replica that the cluster no longer lists cannot take the lead, whatever a stale ISR says.
			want := p.Replicas[0]
			if in.Topology.Broker(want) == nil {
				continue
			}
			key := source.PartitionKey(in.Topology.Topics[i].Name, p.ID)
			if keep != nil && !keep(key) {
				continue
			}
			n++
			keys = append(keys, key)
			lacking[strconvID(want)]++
			if !slices.Contains(brokers, want) {
				brokers = append(brokers, want)
			}
		}
	}
	if n == 0 {
		return Issue{}, nil, false
	}
	slices.Sort(brokers)
	items, total := topItems(lacking)
	return Issue{ID: KindLeadersNotPreferred, Kind: KindLeadersNotPreferred, Severity: Info, Focus: Focus{Brokers: brokers}, Counts: Counts{Partitions: n}, Items: items, Total: total}, keys, true
}
