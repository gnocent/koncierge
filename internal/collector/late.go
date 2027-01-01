package collector

import (
	"context"
	"time"

	"koncierge/internal/source"
)

// A reading served by a broker that lags gives, for a partition, a leader epoch smaller than the one the history
// holds. Written as it is, it makes false changes of leader and of ISR, and the next reading, which is right, makes
// the inverse ones. freshen asks the other brokers again (a few, one after the other) when an epoch goes back, and
// keeps the first answer that goes back for none. If none does better, the reading is taken as it is, with a warning:
// all the brokers agreeing on a smaller epoch is a real step back (metadata restored), and holding it off would freeze
// the history for good. topo.ReadBy stays the first broker: the second opinion of judgeReading must not ask it again.
//
// Limit: a lag that touches the ISR alone, with no epoch of the cluster changed, is not seen; what Kafka answers
// of a partition gives only the epoch of its leader.

// lateReadTimeout bounds each broker asked again by freshen.
const lateReadTimeout = 10 * time.Second

// A Rereader can read the structure of the topics again from brokers other than the one that served topo
// (source.Kafka). fresh says whether a candidate reading is good enough. A source that has none (the simulator) keeps
// its reading.
type Rereader interface {
	ReadAgain(ctx context.Context, topo *source.Topology, fresh func(*source.Topology) (bool, error)) (broker int32, ok bool, err error)
}

func (c *Cluster) freshen(ctx, cycle context.Context, topo *source.Topology) {
	rr, ok := c.src.(Rereader)
	if !ok || c.hist == nil {
		return
	}
	behind, err := c.hist.Behind(ctx, topo)
	if err != nil {
		c.log.Warn("late reading: history", "err", err)
		return
	}
	if behind == 0 {
		return
	}
	octx, cancel := opinionContext(ctx, cycle)
	defer cancel()
	octx = source.WithReadTimeout(octx, lateReadTimeout)
	broker, ok, err := rr.ReadAgain(octx, topo, func(cp *source.Topology) (bool, error) {
		n, err := c.hist.Behind(ctx, cp)
		return n == 0, err
	})
	switch {
	case ok:
		c.log.Info("late reading read again", "behind", behind, "broker", broker)
	case err != nil:
		c.log.Warn("late reading: no broker answered, taken as it is", "behind", behind, "err", err)
	default:
		c.log.Warn("late reading: no broker does better, taken as it is", "behind", behind)
	}
}
