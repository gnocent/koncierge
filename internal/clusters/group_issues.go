package clusters

import (
	"sync"
	"time"

	"koncierge/internal/diag"
)

// unbalancedAfter is how long a group must have been unbalanced (or with a member that has no partition) without a break, in
// the readings of the collection, before it is a problem: a rebalance or a burst of traffic is not one. The time is the cluster's.
const unbalancedAfter = 30 * time.Minute

// unbalancedWatch notes since when each group is held unbalanced; a pass that finds the group otherwise forgets it.
type unbalancedWatch struct {
	mu     sync.Mutex
	groups map[string]*diag.UnbalancedGroup
}

// observe takes the balance of the groups at the date now and gives those held for unbalancedAfter. The cause is the last
// one read. A group that the reading could not read (unread, may be nil) keeps what it had: an incomplete reading says
// nothing of its balance.
func (w *unbalancedWatch) observe(now int64, current map[string]diag.Balance, unread func(string) bool) []diag.UnbalancedGroup {
	w.mu.Lock()
	defer w.mu.Unlock()
	next := make(map[string]*diag.UnbalancedGroup, len(current))
	var due []diag.UnbalancedGroup
	keep := func(name string) bool {
		g := w.groups[name]
		if g == nil || unread == nil || !unread(name) {
			return false
		}
		next[name] = g
		if now-g.Since >= unbalancedAfter.Milliseconds() {
			due = append(due, *g)
		}
		return true
	}
	for name, b := range current {
		if keep(name) {
			continue
		}
		g := w.groups[name]
		held := g != nil && g.Cause != "idle" && b.State == diag.BalanceBalanced && b.WorstX != nil && *b.WorstX >= diag.BalanceExitX
		if b.State != diag.BalanceUnbalanced && b.State != diag.BalanceIdle && !held {
			continue
		}
		if g == nil {
			g = &diag.UnbalancedGroup{Name: name, Since: now}
		}
		if !held {
			g.X, g.Cause = b.WorstX, b.Cause
		}
		if b.State == diag.BalanceIdle {
			g.Cause = "idle"
		}
		next[name] = g
		if now-g.Since >= unbalancedAfter.Milliseconds() {
			due = append(due, *g)
		}
	}
	for name := range w.groups { // a group gone from the reading, because it was not read
		if _, in := current[name]; !in {
			keep(name)
		}
	}
	w.groups = next
	return due
}

// unbalancedIssue says members_unbalanced for the groups held unbalanced for unbalancedAfter. Live views only: it is called
// with the problems of now.
func (c *Cluster) unbalancedIssue(v *view, in diag.Input) []diag.Issue {
	if in.Topology == nil {
		return nil
	}
	rate := v.partitionRate()
	current := make(map[string]diag.Balance)
	for i := range in.Topology.Groups {
		g := &in.Topology.Groups[i]
		current[g.Name] = diag.MemberBalance(g, rate)
	}
	is, ok := diag.UnbalancedIssue(in, c.unbalanced.observe(c.clk.Now().UnixMilli(), current, in.Topology.GroupUnread))
	if !ok {
		return nil
	}
	return []diag.Issue{is}
}
