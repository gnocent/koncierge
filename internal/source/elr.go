package source

import (
	"context"

	"koncierge/internal/kafkaclient"
)

// ELRFeature is the feature that makes a Kafka 4.x cluster keep the eligible leader replicas.
const ELRFeature = "eligible.leader.replicas.version"

// readELR fills the ELR of the partitions of the topics that have one without a leader or under
// their min ISR, with one request (followed by its pages). It asks nothing when no partition is
// in that state, nor when the feature is not finalized (Kafka 3.9 answers with empty lists, which
// would say no replica is eligible). What it cannot read is left out: a failure of this request
// never fails the topology, and a topic that it refused keeps nil ELR (not asked), not an empty one.
func (k *Kafka) readELR(ctx context.Context, t *Topology) {
	if !t.FeatureAtLeast(ELRFeature, 1) {
		return
	}
	var names []string
	for i := range t.Topics {
		if degraded(&t.Topics[i], t.MinBounded()) {
			names = append(names, t.Topics[i].Name)
		}
	}
	if len(names) == 0 {
		return
	}
	got, _ := k.cl.EligibleReplicas(ctx, names) // a lost page leaves what the others gave
	applyELR(t, got)
}

// degraded says that a topic has a partition without a leader or with fewer replicas in the ISR
// than its min ISR (one at least).
func degraded(tp *Topic, bounded bool) bool {
	for i := range tp.Partitions {
		p := &tp.Partitions[i]
		if h := p.Health(tp.MinISR, bounded); h.Offline || h.UnderMin {
			return true
		}
	}
	return false
}

// applyELR sets the ELR of the partitions that the reading gave.
func applyELR(t *Topology, got map[string]map[int32]kafkaclient.ELR) {
	for i := range t.Topics {
		by, ok := got[t.Topics[i].Name]
		if !ok {
			continue
		}
		for j := range t.Topics[i].Partitions {
			p := &t.Topics[i].Partitions[j]
			if e, ok := by[p.ID]; ok {
				p.ELR, p.LastKnownELR = e.ELR, e.LastKnownELR
			}
		}
	}
}
