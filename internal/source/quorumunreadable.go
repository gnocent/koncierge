package source

import (
	"errors"

	"koncierge/internal/kafkaclient"
)

// QuorumUnreadable says that the quorum of a KRaft cluster has not been read for quorumUnreadCycles cycles of the topology
// in a row (at the first one when the cluster refuses the request): the controllers are then not watched (no controller_lost, no silent voter), and the diagnosis says so. It is
// raised only with a proof that the cluster is KRaft; without one, a quorum that is not read is the ordinary state of a
// ZooKeeper cluster. Live only (not part of the answers of the API nor of the history).
type QuorumUnreadable struct {
	// Cycles is how many cycles in a row have not read it.
	Cycles int
	// Denied says that the cluster refuses DescribeQuorum for the right Describe on the cluster (the last reading said it);
	// false when the cause is another, or not known.
	Denied bool
}

// quorumUnreadCycles is how many cycles of the topology without a reading of the quorum make it unreadable, when the
// cause is not a refusal (which says it at the first): one failure is a controller that is elected, a connection that is
// made.
const quorumUnreadCycles = 3

// quorumRead is what the source keeps of the cycles that did not read the quorum, between two cycles. The readings are
// one at a time (Kafka.reading), so it needs no lock.
type quorumRead struct {
	seen   bool // a quorum was read since the start (or since the cluster changed)
	cycles int  // the cycles in a row that did not read it
}

// note takes into account the reading of the quorum of a cycle (q when err is nil) and gives QuorumUnreadable once the
// quorum is not read and the cluster is shown KRaft: by a refusal of DescribeQuorum (a cluster that refuses the request
// knows it, and a refusal is no passing failure: it counts from the first cycle), by a quorum read before, or by its metadata.version (4.0 and later have no ZooKeeper). features are those of
// the cluster as last read, nil when they were not.
func (w *quorumRead) note(q *Quorum, err error, features *kafkaclient.Features) *QuorumUnreadable {
	denied := errors.Is(err, kafkaclient.ErrQuorumDenied)
	switch {
	case err == nil:
		w.seen, w.cycles = true, 0
		return nil
	case errors.Is(err, kafkaclient.ErrNoQuorum) && !denied:
		w.cycles = 0 // the brokers do not know the request: ZooKeeper, or a platform without KRaft
		return nil
	case errors.Is(err, kafkaclient.ErrNoBroker):
		return nil // no broker was asked: that is no word of the quorum, nor a cycle that did not read it
	case errors.Is(err, kafkaclient.ErrQuorumHeld) && w.seen:
		w.cycles = 0 // read before, now held by the controllers: QuorumLost says it, in its own time
		return nil
	}
	w.cycles++
	// A refusal proves at once that the cluster is KRaft and that the quorum is not read: it waits for no other cycle. Any
	// other cause waits for quorumUnreadCycles, and for a proof of KRaft.
	if !denied && (w.cycles < quorumUnreadCycles || !(w.seen || features.AtLeast(kafkaclient.MetadataVersionFeature, kafkaclient.MetadataVersion40))) {
		return nil
	}
	return &QuorumUnreadable{Cycles: w.cycles, Denied: denied}
}
