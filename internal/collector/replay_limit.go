package collector

import (
	"context"
	"sync"
	"time"
)

// replayAhead is how far, in shown time, a replaying clock may go past the oldest of the last readings of the topology and of the offsets:
// the series that the rules and the curves replay are written by these two loops, and a slice of the replay that none of them read stays empty.
const replayAhead = 10 * time.Minute

// capper is a clock that can be held at a ceiling while it replays the past (clock.Scaled).
type capper interface{ Cap(time.Time) }

// readMark is the shown time of the last start and of the last end of the reads of one loop.
type readMark struct{ last, end time.Time }

// replayCap keeps the marks of the two loops that write the series.
type replayCap struct {
	mu            sync.Mutex
	topo, offsets readMark
}

// start notes the readings made before the loops: they are the first ones of both.
func (r *replayCap) start(now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.topo = readMark{last: now, end: now}
	r.offsets = readMark{last: now, end: now}
}

// capped wraps one turn of a loop: on a clock that replays the past, a loop that finds the shown time of its last reading waits (the clock is
// held at its ceiling: a second reading would write the same point twice); the end of its turn raises the ceiling. Any other clock: f as it is.
func (c *Cluster) capped(m *readMark, f func(context.Context)) func(context.Context) {
	cp, ok := c.clk.(capper)
	if !ok {
		return f
	}
	return func(ctx context.Context) {
		r := &c.replayCap
		r.mu.Lock()
		now := c.clk.Now()
		if !m.last.IsZero() && now.Equal(m.last) {
			r.mu.Unlock()
			return
		}
		m.last = now
		r.mu.Unlock()
		f(ctx)
		r.mu.Lock()
		m.end = c.clk.Now()
		oldest := r.topo.end
		if r.offsets.end.Before(oldest) {
			oldest = r.offsets.end
		}
		r.mu.Unlock()
		if !oldest.IsZero() {
			cp.Cap(oldest.Add(replayAhead))
		}
	}
}
