package source

import (
	"errors"
	"time"

	"koncierge/internal/kafkaclient"
)

// QuorumLost says that the quorum of the metadata, read before, no longer answers its reading while the
// brokers answer theirs. Kafka itself no longer answers DescribeQuorum once the controllers that remain
// are not the majority: the reading expires, it does not tell "one voter out of three". Live only (not
// part of the answers of the API nor of the history).
type QuorumLost struct {
	// Last is the last quorum that was read, from which the voters and the controllers already silent
	// before the loss are taken.
	Last *Quorum
	// Since is when the readings began to fail (ms), Cycles how many have in a row.
	Since  int64
	Cycles int
	// Err is the last failure (text).
	Err string
}

// The quorum is taken for lost when its reading has failed for quorumLostFor since the first failure,
// in at least quorumLostCycles cycles: a controller that is elected, a reading that expires once, are no
// loss. The time decides, not the count of cycles: a cycle may take a minute while the quorum does not
// answer.
const (
	quorumLostCycles = 2
	quorumLostFor    = 90 * time.Second
)

// quorumWatch is what the source keeps of the readings of the quorum between two cycles. The readings
// are one at a time (Kafka.reading), so it needs no lock.
type quorumWatch struct {
	last     *Quorum   // the last quorum read, nil while none has been
	failedAt time.Time // the first failure of the run that goes on
	cycles   int       // the failures of that run
}

// note takes into account the reading of the quorum of a cycle, whose brokers have answered the metadata,
// and gives QuorumLost when the quorum is lost. err is nil when it was read. Only a request that the brokers
// hold (kafkaclient.ErrQuorumHeld, or any error that is not marked as a quorum not read) is a failure. A
// cluster that never gave a quorum (a right that is missing, ZooKeeper, a first reading) says nothing, and a
// right that is refused is no loss (kafkaclient.ErrNoQuorum): both start over.
func (w *quorumWatch) note(now time.Time, q *Quorum, err error) *QuorumLost {
	switch {
	case err == nil:
		w.last, w.cycles = q, 0
		return nil
	case errors.Is(err, kafkaclient.ErrNoQuorum):
		*w = quorumWatch{}
		return nil
	case errors.Is(err, kafkaclient.ErrNoBroker):
		return nil // no broker was asked: that is no word of the quorum
	case errors.Is(err, kafkaclient.ErrQuorumUnread):
		// A connection that is not made, a handshake refused, a broker out of reach: the quorum was not
		// asked, so it is no word of it either. Only requests that the brokers hold, one reading after the
		// other, are a loss: the run starts over (the last quorum read is kept).
		w.cycles = 0
		return nil
	}
	if w.last == nil {
		return nil
	}
	if w.cycles == 0 {
		w.failedAt = now
	}
	w.cycles++
	if w.cycles < quorumLostCycles || now.Sub(w.failedAt) < quorumLostFor {
		return nil
	}
	return &QuorumLost{Last: w.last, Since: w.failedAt.UnixMilli(), Cycles: w.cycles, Err: err.Error()}
}

// held gives the last quorum read while its reading fails and the loss is not told yet (or is: the diagnosis
// prefers the loss): what is known of the quorum goes on being shown, a controller that was silent stays
// silent in it, until the reading answers again. nil when the reading does not fail.
func (w *quorumWatch) held() *Quorum {
	if w.cycles == 0 {
		return nil
	}
	return w.last
}
