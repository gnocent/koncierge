package sim

import (
	"time"

	"koncierge/internal/source"
)

// The preset convergence: a group of the consumer protocol (KIP-848) caught in the middle of a move
// of its assignment, and a second one at rest. The group starts stable, then a fourth member arrives
// and the scene stays as the broker shows it from then on, whatever the date.

// convergenceEpoch is N: the epoch of a group that has moved its assignment (the member that stays behind is at N-1).
const convergenceEpoch int32 = 42

// convergenceArrival is how long after the creation of the cluster the fourth member arrives: a replay of 15 minutes
// (sim_replay) holds several stable readings, then the move.
const convergenceArrival = 5 * time.Minute

// describeConvergence gives the members of out the scene, as a broker reports it (they hold what a round-robin dealt
// them). Before the arrival of the fourth member, three members at the epoch N-1 hold two partitions each, their target.
// After it, the group and the target are at N: the first two members are as they were; the third stays at N-1 and is
// reported to hold only the partition it keeps (the one it must give up is no longer in its assignment, as a broker leaves
// it out while it awaits the revocation); the fourth is at N, holds nothing yet and has the partition of the third as target.
func (r *rebalanceState) describeConvergence(out *source.Group, now time.Time) {
	out.Type = "consumer"
	if out.Protocol != "" {
		out.Protocol = "uniform"
	}
	ms := out.Members
	if now.Before(r.arrives) {
		out.Epoch, out.AssignmentEpoch = r.epoch-1, r.epoch-1
		// The third member holds its own partition and the one the fourth will take.
		for t, ps := range ms[3].Assigned {
			ms[2].Assigned[t] = append(ms[2].Assigned[t], ps...)
		}
		ms = ms[:3]
		out.Members = ms
		for i := range ms {
			ep, target := r.epoch-1, ms[i].Assigned
			ms[i].MemberEpoch, ms[i].Target = &ep, &target
		}
		return
	}
	out.Epoch, out.AssignmentEpoch = r.epoch, r.epoch
	for i := range ms {
		ep, target := r.epoch, ms[i].Assigned
		switch i {
		case 2:
			ep = r.epoch - 1
		case 3:
			ms[3].Assigned = map[string][]int32{}
		}
		ms[i].MemberEpoch, ms[i].Target = &ep, &target
	}
}

// convergenceSpec is small with two groups of the consumer protocol: orders-enrichment, in the scene
// above (six partitions dealt 2, 2, 1, 1), and payments-ledger-sync, whose members are all up to date.
func convergenceSpec() Spec {
	s := smallSpec()
	s.Groups = append(s.Groups,
		GroupSpec{Name: "orders-enrichment", Type: "consumer", Members: 4, Converging: true, Topics: []string{"orders"}},
		GroupSpec{Name: "payments-ledger-sync", Type: "consumer", Members: 3, Topics: []string{"clickstream"}})
	return s
}
