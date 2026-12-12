package diag

import (
	"slices"

	"koncierge/internal/source"
)

// ELRInfo is what the eligible leader replicas (Kafka 4.x, KIP-966) say of the partitions of an
// issue that are offline or under their min ISR. It is there only when the ELR was read for at
// least one of them: a cluster without the feature, a partition that was not asked and a past
// date carry none, and nothing is left to say then.
type ELRInfo struct {
	// Resumable counts the partitions with an ELR: they resume without loss as soon as one of
	// their ELR brokers is back (a clean election, unless that broker was stopped abruptly: it
	// leaves the ELR when it restarts), and the return of a broker outside their ELR does not
	// reopen them. Zero is told when an offline partition was read: none can.
	Resumable int `json:"resumable"`
	// Brokers are the brokers that are awaited, the union of those ELR, sorted.
	Brokers []int32 `json:"brokers"`
	// Emptied counts the offline partitions whose ELR is empty and whose last known ELR is not: only the
	// last leader they knew, or an unclean election, can reopen them.
	Emptied int `json:"emptied,omitempty"`
}

// elrTally counts the ELR of the partitions of one issue.
type elrTally struct {
	read, resumable, emptied int
	brokers                  map[int32]bool
}

// add counts a partition that is offline or under its min ISR; one whose ELR was not read is
// left out. A partition that has a leader and no ELR has nothing to wait for and nothing lost: it
// says nothing of the ELR (the "none can resume without loss" is for partitions that are offline).
func (t *elrTally) add(p *source.Partition) {
	if p.ELR == nil || (p.Leader >= 0 && len(p.ELR) == 0) {
		return
	}
	t.read++
	switch {
	case len(p.ELR) > 0:
		t.resumable++
		if t.brokers == nil {
			t.brokers = map[int32]bool{}
		}
		for _, b := range p.ELR {
			t.brokers[b] = true
		}
	case len(p.LastKnownELR) > 0:
		t.emptied++
	}
}

// info is nil when no partition had its ELR read.
func (t *elrTally) info() *ELRInfo {
	if t.read == 0 {
		return nil
	}
	ids := make([]int32, 0, len(t.brokers))
	for b := range t.brokers {
		ids = append(ids, b)
	}
	slices.Sort(ids)
	return &ELRInfo{Resumable: t.resumable, Brokers: ids, Emptied: t.emptied}
}
