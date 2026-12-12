package diag

import "testing"

// A group in the middle of a rebalance has no assignment (the members hold nothing until it ends) and commits
// nothing: the freeze that its partitions would show is gone, the group is judged inactive and its lag does not
// grow. It is not healthy for that: nobody can tell whether it reads.
func TestVerdictAGroupThatRebalancesIsNeverHealthy(t *testing.T) {
	for _, state := range []string{"PreparingRebalance", "CompletingRebalance"} {
		t.Run(state, func(t *testing.T) {
			in := verdictGroup(2, 3200, &Activity{State: ActivityInactive, LastAdvance: 99 * hour})
			in.Topology.Groups[0].State = state
			for i := range in.Topology.Groups[0].Members {
				in.Topology.Groups[0].Members[i].Assigned = nil
			}
			v := verdictOf(t, in)
			want(t, v, VerdictUnknown, "rebalancing")
			if p := proofOf(v, "rebalancing"); p.num("lag") != 3200 || p.Values["state"] != state {
				t.Errorf("figures: %+v", p.Values)
			}
		})
	}
}

// The same group once stable is judged as before, and a group that commits through a rebalance is not unknown.
func TestVerdictARebalanceIsOnlyUnknownForAGroupThatDoesNotMove(t *testing.T) {
	in := verdictGroup(2, 3200, &Activity{State: ActivityInactive, LastAdvance: 99 * hour})
	if v := verdictOf(t, in); v.Name != VerdictHealthy {
		t.Errorf("stable: %+v", v)
	}
	in = verdictGroup(2, 3200, &Activity{State: ActivityActive, LastAdvance: 100*hour - 1000})
	in.Topology.Groups[0].State = "PreparingRebalance"
	if v := verdictOf(t, in); v.Name != VerdictHealthy {
		t.Errorf("a group that commits: %+v", v)
	}
}
