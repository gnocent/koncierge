package collector

import (
	"context"
	"maps"
	"time"

	"koncierge/internal/diag"
)

// activeGrain is the least change of the date of a group that is written again: a group that advances at each reading
// moves its date every 15 s, and a date known to the hour is enough to count days.
const activeGrain = 3_600_000

// noteActive dates the group: its first sight (at, ms) when it has none, then the last advance (ms, 0 for none) when it
// is later. Together they are the date from which a group that nobody reads is "stopped for N days"; it is kept
// across restarts (flushActive), so that a group that was dead before a restart is not new after it, and a group never
// seen to advance is abandoned N days after its first sight. The caller holds bufMu.
func (c *Cluster) noteActive(group string, at, advance int64) {
	cur, known := c.activeAt[group]
	if !known {
		cur = at
	}
	c.activeAt[group] = max(cur, advance)
}

// ActiveDates gives the date of each group as it is today, for the judgement of a past date: a group that has not
// advanced since before that date had already stopped then.
func (c *Cluster) ActiveDates() map[string]diag.Activity {
	c.bufMu.RLock()
	defer c.bufMu.RUnlock()
	out := make(map[string]diag.Activity, len(c.activeAt))
	for group, at := range c.activeAt {
		out[group] = diag.Activity{ActiveAt: at}
	}
	return out
}

// forgetActive drops the groups that no pair follows any more (a group deleted, or that Kafka forgot). A group that
// could not be read at this sample (unread: a refusal by the ACLs, a coordinator that did not answer) is not gone, and
// keeps its date, which is all that is known of it: what proves a group gone is the list of the groups, whole, and not
// the lack of any error for the others. The caller holds bufMu, after a complete reading of the groups.
func (c *Cluster) forgetActive(unread map[string]string) {
	followed := make(map[string]bool, len(c.activeAt))
	for group := range unread {
		followed[group] = true
	}
	for key := range c.lags {
		group, _ := splitPair(key)
		followed[group] = true
	}
	for group := range c.activeAt {
		if !followed[group] {
			delete(c.activeAt, group)
		}
	}
}

// readActive picks up the dates of the last run. Without them every group is new, which sets none aside for a while:
// the safe side.
func (c *Cluster) readActive(ctx context.Context) {
	at, err := c.hist.GroupActive(ctx)
	if err != nil {
		c.log.Warn("group dates not read", "err", err)
		return
	}
	c.bufMu.Lock()
	maps.Copy(c.activeAt, at)
	c.bufMu.Unlock()
	c.activeSaved = at
}

// flushActive writes the dates of the groups, when one changed by more than activeGrain, a group came or went, or the
// last write is older than half of it. The history keeps the instant of each write, and at a restart moves the dates
// forward by the time since (store.GroupActive): the days that Koncierge did not observe do not count, so that instant
// must follow the run. It holds no lock while it writes.
func (c *Cluster) flushActive(ctx context.Context) error {
	if c.putActive == nil {
		return nil
	}
	c.bufMu.RLock()
	now := maps.Clone(c.activeAt)
	c.bufMu.RUnlock()
	at := c.clk.Now()
	changed := len(now) != len(c.activeSaved) || at.Sub(c.activeWritten) >= activeGrain*time.Millisecond/2
	for group, at := range now {
		if saved, ok := c.activeSaved[group]; !ok || at-saved >= activeGrain {
			changed = true
			break
		}
	}
	if !changed {
		return nil
	}
	if err := c.putActive(ctx, now); err != nil {
		return err
	}
	c.activeSaved, c.activeWritten = now, at
	return nil
}
