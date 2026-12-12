package clusters

import (
	"context"
	"sync"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// eagerWindow is the period over which the rebalances of a group are counted for the note on its assignor, and eagerKept how
// long the counts of a cluster are kept before they are read again.
const (
	eagerWindow = 24 * time.Hour
	eagerKept   = 5 * time.Minute
)

// eagerMemo keeps the rebalances counted by group over the day before at, for eagerKept.
type eagerMemo struct {
	mu     sync.Mutex
	at     int64
	counts map[string]int
	cut    bool
	err    error // a reading that failed is kept as long as a result: no second try, no second log, in the window
}

// GroupEager is the note on the assignor of a group (K-18): the assignor stops every member at each rebalance and the group
// rebalanced often.
type GroupEager struct {
	Assignor string `json:"assignor"`
	Count    int    `json:"count"`
	Members  int    `json:"members"`
	AtLeast  bool   `json:"at_least,omitempty"`
}

// rebalanceCounts gives the counts of the day before now, from the memo or from the history.
func (c *Cluster) rebalanceCounts(ctx context.Context) (map[string]int, bool, error) {
	if c.hist == nil {
		return nil, false, nil
	}
	m := &c.eager
	m.mu.Lock()
	defer m.mu.Unlock()
	now := c.clk.Now().UnixMilli()
	if (m.counts != nil || m.err != nil) && now-m.at < eagerKept.Milliseconds() {
		return m.counts, m.cut, m.err
	}
	counts, cut, err := c.hist.RebalanceCounts(ctx, now-eagerWindow.Milliseconds(), now)
	if err != nil {
		m.at, m.counts, m.cut, m.err = now, nil, false, err
		return nil, false, err
	}
	m.at, m.counts, m.cut, m.err = now, counts, cut, nil
	return counts, cut, nil
}

// judgeEager is the one judgement of the assignor note, given the counts of the day: the note of a group, nil when it has none.
func judgeEager(g *source.Group, counts map[string]int, cut bool) *GroupEager {
	if !diag.StopsEveryone(g.Type, g.ProtocolType, g.Protocol) || len(g.Members) < diag.EagerMinMembers {
		return nil
	}
	n := counts[g.Name]
	if !diag.EagerNote(true, len(g.Members), n) {
		return nil
	}
	return &GroupEager{Assignor: g.Protocol, Count: n, Members: len(g.Members), AtLeast: cut}
}

// eagerOf gives the note of a group, nil when it has none. Live only: the caller does not ask at a date.
func (c *Cluster) eagerOf(ctx context.Context, g *source.Group) (*GroupEager, error) {
	if !diag.StopsEveryone(g.Type, g.ProtocolType, g.Protocol) || len(g.Members) < diag.EagerMinMembers {
		return nil, nil // the journal is not read for a group that cannot have a note
	}
	counts, cut, err := c.rebalanceCounts(ctx)
	if err != nil {
		return nil, err
	}
	return judgeEager(g, counts, cut), nil
}

// eagerIssue says eager_rebalances for the groups that carry the note of their assignor, by the same judgement as the page of
// a group and the same counts (memo of five minutes): no second reading of the journal in the pass. Live views only. A journal
// that cannot be read leaves the problem out, as it leaves the note out.
func (c *Cluster) eagerIssue(ctx context.Context, in diag.Input) []diag.Issue {
	if in.Topology == nil {
		return nil
	}
	counts, cut, err := c.rebalanceCounts(ctx)
	if err != nil {
		c.log.Warn("clusters: the rebalances of the groups could not be read", "cluster", c.Cfg.ID, "err", err)
		return nil
	}
	var groups []diag.EagerGroup
	for i := range in.Topology.Groups {
		if e := judgeEager(&in.Topology.Groups[i], counts, cut); e != nil {
			groups = append(groups, diag.EagerGroup{Name: in.Topology.Groups[i].Name, Count: e.Count})
		}
	}
	is, ok := diag.EagerIssue(in, groups)
	if !ok {
		return nil
	}
	return []diag.Issue{is}
}

// eagerOrNone is eagerOf for a page: the note is optional, so a journal that cannot be read is logged and the note left out.
func (c *Cluster) eagerOrNone(ctx context.Context, g *source.Group) *GroupEager {
	e, err := c.eagerOf(ctx, g)
	if err != nil {
		c.log.Warn("clusters: the assignor note of a group could not be read", "cluster", c.Cfg.ID, "group", g.Name, "err", err)
		return nil
	}
	return e
}
