package clusters

import (
	"time"

	"koncierge/internal/diag"
)

// preferredAfter is how long the leaders must have been away from their preferred replica, without a break, before it
// is a problem: a restart of a broker puts them there, and the election that follows undoes it. The time is the cluster's
// (a replay counts its own).
const preferredAfter = 10 * time.Minute

// preferredIssue says leaders_not_preferred once the gap has lasted preferredAfter. The first pass that sees a gap
// notes the instant (the cluster's), a pass that sees none forgets it, so that a gap that is closed and opens again
// starts anew. Live views only: it is called with the problems of now.
func (c *Cluster) preferredIssue(in diag.Input) []diag.Issue {
	is, ok := diag.PreferredIssue(in)
	now := c.clk.Now().UnixMilli()
	if !ok {
		c.preferredSince.Store(0)
		return nil
	}
	c.preferredSince.CompareAndSwap(0, now)
	since := c.preferredSince.Load()
	if now-since < preferredAfter.Milliseconds() {
		return nil
	}
	is.Since = since
	return []diag.Issue{is}
}
