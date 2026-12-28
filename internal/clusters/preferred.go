package clusters

import (
	"context"
	"sync"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// preferredAfter is how long a leader must have been away from its preferred replica, without a break, before it is
// a problem: a restart of a broker puts them there, and the election that follows undoes it. The time is the cluster's
// (a replay counts its own).
const preferredAfter = 10 * time.Minute

// preferredLook is how far back the events are read for the date of a leader that Koncierge sees away for the first time.
const preferredLook = 7 * 24 * time.Hour

// awaySpan is what is known of a leader away from its preferred replica, in ms: since when it is, and when it was first seen
// so with a preferred replica that could take it back. The two differ when that replica was down for an hour: the
// leader left with it, and an election can undo it only from its return on, which is what the ten minutes count from.
type awaySpan struct{ since, seen int64 }

// preferredDates is the span of each partition (source.PartitionKey) whose leader is away from its preferred replica.
type preferredDates struct {
	mu sync.Mutex
	at map[string]awaySpan
}

// keep gives the span of each partition of keys: the one it had, else from the event that moved it (found, called for the new
// ones only), else from now. A partition that is no longer away is forgotten, so that one that is back in place and leaves again starts anew.
func (d *preferredDates) keep(keys []string, now int64, found func(fresh []string) map[string]int64) map[string]awaySpan {
	d.mu.Lock()
	defer d.mu.Unlock()
	var fresh []string
	for _, k := range keys {
		if _, ok := d.at[k]; !ok {
			fresh = append(fresh, k)
		}
	}
	var ev map[string]int64
	if len(fresh) > 0 && found != nil {
		ev = found(fresh)
	}
	next := make(map[string]awaySpan, len(keys))
	for _, k := range keys {
		switch at, ok := d.at[k]; {
		case ok:
			next[k] = at
		case ev[k] > 0 && ev[k] <= now:
			next[k] = awaySpan{since: ev[k], seen: now}
		default:
			next[k] = awaySpan{since: now, seen: now}
		}
	}
	d.at = next
	return next
}

// preferredIssue says leaders_not_preferred for the partitions that have been away for preferredAfter: each has its own date, from
// the event leader_changed that moved it or else the first pass that saw it, so that the problem dates from the oldest of them and
// a second broker restarted later does not make it younger. Live views only: it is called with the problems of now.
func (c *Cluster) preferredIssue(ctx context.Context, in diag.Input) []diag.Issue {
	is, ok := diag.PreferredIssue(in)
	now := c.clk.Now().UnixMilli()
	if !ok {
		c.preferredAt.keep(nil, now, nil)
		return nil
	}
	dates := c.preferredAt.keep(diag.PreferredAway(in), now, func(fresh []string) map[string]int64 { return c.leaderMoves(ctx, fresh, now) })
	old := func(key string) bool {
		at, ok := dates[key]
		return ok && now-at.seen >= preferredAfter.Milliseconds()
	}
	since := int64(0)
	for key, at := range dates {
		if old(key) && (since == 0 || at.since < since) {
			since = at.since
		}
	}
	// The brokers and the items name the partitions that count, not those that a restart moved a minute ago.
	is, ok = diag.PreferredIssueOf(in, old)
	if !ok {
		return nil
	}
	is.Since = since
	return []diag.Issue{is}
}

// leaderMoves gives, for the partitions of keys, the date of their last leader_changed in the history, absent for those it does not hold.
func (c *Cluster) leaderMoves(ctx context.Context, keys []string, now int64) map[string]int64 {
	if c.hist == nil {
		return nil
	}
	want := make(map[string]bool, len(keys))
	for _, k := range keys {
		want[k] = true
	}
	evs, _, err := c.recentEvents(ctx, now-preferredLook.Milliseconds(), now, store.EventFilter{Types: []string{store.EvLeaderChanged}})
	if err != nil {
		return nil
	}
	out := map[string]int64{}
	for _, e := range evs { // newest first
		if _, seen := out[e.Subject]; !seen && want[e.Subject] {
			out[e.Subject] = e.TsHi
		}
	}
	return out
}
