package diag

import (
	"slices"

	"koncierge/internal/source"
)

// Which brokers stay up: a replica counts when its broker is neither taken away nor already offline.
func aliveOn(p *source.Partition, id int32, lost map[int32]bool) bool {
	return !lost[id] && !slices.Contains(p.Offline, id)
}

// NextLeader says who leads p once the brokers of lost are stopped: the leader if it stays up, else the first replica in assignment
// order (not ISR order: the rule of Kafka) that is in the ISR and up. It returns -1 and false when nobody does, as for a partition
// that has no leader already.
func NextLeader(p *source.Partition, lost map[int32]bool) (id int32, ok bool) {
	if p.Leader < 0 {
		return -1, false
	}
	if aliveOn(p, p.Leader, lost) {
		return p.Leader, true
	}
	for _, r := range p.Replicas {
		if slices.Contains(p.ISR, r) && aliveOn(p, r, lost) {
			return r, true
		}
	}
	return -1, false
}

// Loss is the state of a partition as to what a stop costs it.
type Loss struct {
	// Copies is the number of ISR members that are up, 0 without a leader.
	Copies int32
	// Closed: fewer copies than min.insync.replicas, writes with acks=all fail; never with Offline.
	Closed bool
	// Offline: no leader or no copy left.
	Offline bool
}

// StopEffect gives the state of p now and once the brokers of lost are stopped: what the stop adds is read by comparing them. A
// partition without a leader is offline on both sides, although Kafka keeps its last member in the ISR.
func StopEffect(p *source.Partition, minISR int32, lost map[int32]bool) (before, after Loss) {
	loss := func(lost map[int32]bool) Loss {
		var l Loss
		if p.Leader >= 0 {
			for _, r := range p.ISR {
				if aliveOn(p, r, lost) {
					l.Copies++
				}
			}
		}
		l.Offline = l.Copies == 0
		l.Closed = !l.Offline && l.Copies < max(minISR, 1)
		return l
	}
	return loss(nil), loss(lost)
}

// QuorumLeft is what remains of the metadata quorum once brokers are stopped.
type QuorumLeft struct {
	Voters int `json:"voters"`
	// Kept are the voters neither stopped nor already silent.
	Kept int `json:"kept"`
	// Need is the majority.
	Need int `json:"need"`
	// Unknown are voters that run nobody knows where (dedicated controllers), for the stop of a rack or of a machine:
	// they are not among Kept.
	Unknown int `json:"unknown,omitempty"`
}

// QuorumAfter counts the voters left once the brokers of lost are stopped. nil when the quorum is not known (not read, or ZooKeeper).
func QuorumAfter(t *source.Topology, lost map[int32]bool) *QuorumLeft {
	if t == nil || t.Quorum == nil || len(t.Quorum.Voters) == 0 {
		return nil
	}
	q := t.Quorum
	out := &QuorumLeft{Voters: len(q.Voters), Need: len(q.Voters)/2 + 1}
	for _, id := range q.Voters {
		if !lost[id] && !q.Silent(id) {
			out.Kept++
		}
	}
	return out
}

// LostBrokers are the brokers that the map says lost, sorted: not listed, and isolated or still named by a replica or a
// vote. One taken out that holds nothing is not among them, however long it stays known.
func LostBrokers(in Input) []int32 {
	if in.Topology == nil {
		return nil
	}
	l := newLayout(in)
	return slices.DeleteFunc(l.ids, func(id int32) bool { return !l.brokers[id].lost })
}
