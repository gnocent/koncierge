package clusters

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"sync"

	"koncierge/internal/operations"
	"koncierge/internal/store"
)

// stopsMemo keeps what the last capture read of the journal: /live asks at each reading of each screen.
type stopsMemo struct {
	mu sync.Mutex
	at int64
	of func(brokers []int32) *operations.Usual
}

// usualStops gives what is usual for a stop of some brokers, the journal read once by capture: the clean stops of each, those
// of the others when its own say not both durations, the longest among them since they come back together. The answer is nil
// for brokers of which no stop and catching up are known; with no journal, always.
func (c *Cluster) usualStops(ctx context.Context) (func(brokers []int32) *operations.Usual, error) {
	var at int64
	if c.coll != nil {
		at = c.latestCaptureAt()
	}
	m := &c.stops
	m.mu.Lock()
	defer m.mu.Unlock()
	if at > 0 && m.at == at && m.of != nil {
		return m.of, nil
	}
	var events []store.Event
	now := c.clk.Now().UnixMilli()
	if c.hist != nil {
		var err error
		events, err = c.eventsOf(ctx, now-runsWindow.Milliseconds(), now+1, store.EventFilter{Types: []string{store.EvBrokerLeft, store.EvBrokerRestarted}})
		if errors.Is(err, errTooManyEvents) {
			events = nil // too many to read: not known
		} else if err != nil {
			return nil, err
		}
	}
	mine := map[string][]store.Event{}
	for _, e := range events {
		if e.TsHi <= now {
			mine[e.Subject] = append(mine[e.Subject], e)
		}
	}
	// The lines of each broker are made once: those of the others are theirs put together.
	lines := make(map[string][]runLine, len(mine))
	for subject, ev := range mine {
		lines[subject] = seenAt(runLines(ev), now)
	}
	both := func(u *runUsual) bool { return u != nil && u.DownMs > 0 && u.SyncMs > 0 }
	of := func(brokers []int32) *operations.Usual {
		var known []operations.Usual
		for _, b := range brokers {
			subject := strconv.Itoa(int(b))
			u := runUsualOf(lines[subject], "self")
			if !both(u) {
				var others []runLine
				for s, l := range lines {
					if s != subject {
						others = append(others, l...)
					}
				}
				u = runUsualOf(others, "others")
			}
			if both(u) {
				known = append(known, operations.Usual{DownMs: u.DownMs, SyncMs: u.SyncMs})
			}
		}
		return operations.LongestUsual(known)
	}
	m.at, m.of = at, of
	return of, nil
}

// unitBrokers are the brokers of some units, each once.
func unitBrokers(defs []operations.UnitDef) (out []int32) {
	for _, d := range defs {
		out = append(out, d.Brokers...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// ledSince reads from the journal when the brokers stopped since a date led again; nil without a journal.
func (c *Cluster) ledSince(ctx context.Context, from int64) (func(int32, int64) int64, error) {
	if c.hist == nil {
		return nil, nil
	}
	now := c.clk.Now().UnixMilli()
	events, err := c.eventsOf(ctx, from-runsPairSlack, now+1, store.EventFilter{Types: []string{store.EvBrokerLeft, store.EvBrokerRestarted}})
	if errors.Is(err, errTooManyEvents) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	return ledFrom(events, now), nil
}

// ledFrom gives, for a broker stopped at a date, when its first return after it led again; 0 when not seen.
func ledFrom(events []store.Event, now int64) func(int32, int64) int64 {
	mine := map[string][]store.Event{}
	for _, e := range events {
		mine[e.Subject] = append(mine[e.Subject], e)
	}
	return func(b int32, down int64) int64 {
		var back, led int64
		for _, l := range seenAt(runLines(mine[strconv.Itoa(int(b))]), now) {
			if l.BackAt >= down-runsPairSlack && (back == 0 || l.BackAt < back) {
				back, led = l.BackAt, l.LedAt
			}
		}
		return led
	}
}
