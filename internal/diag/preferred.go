package diag

import "slices"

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
	if in.Topology == nil {
		return Issue{}, false
	}
	lacking := map[string]int{}
	var brokers []int32
	n := 0
	for i := range in.Topology.Topics {
		for _, p := range in.Topology.Topics[i].Partitions {
			if len(p.Replicas) < 2 || p.Leader < 0 || len(p.Adding) > 0 || len(p.Removing) > 0 {
				continue
			}
			want := p.Replicas[0]
			if p.Leader == want || !slices.Contains(p.ISR, want) || in.Topology.Broker(want) == nil {
				continue
			}
			n++
			lacking[strconvID(want)]++
			if !slices.Contains(brokers, want) {
				brokers = append(brokers, want)
			}
		}
	}
	if n == 0 {
		return Issue{}, false
	}
	slices.Sort(brokers)
	items, total := topItems(lacking)
	return Issue{ID: KindLeadersNotPreferred, Kind: KindLeadersNotPreferred, Severity: Info, Focus: Focus{Brokers: brokers}, Counts: Counts{Partitions: n}, Items: items, Total: total}, true
}
