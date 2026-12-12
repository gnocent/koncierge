package clusters

import (
	"context"
	"errors"

	"koncierge/internal/clock"
	connecthistory "koncierge/internal/connect/history"
	"koncierge/internal/store"
)

// openJournals gives each Connect cluster of the cluster the journal of its history. wall is the clock of the store,
// which dates the audit trail: the one the journal matches a change to a gesture by (the clock of the cluster is a
// replay's own).
func (c *Cluster) openJournals(wall clock.Clock) {
	for _, cc := range c.connects {
		cc.jnl = &connecthistory.Journal{
			Cluster: c.Cfg.ID, Connect: cc.cfg.Name, Sink: c.hist,
			Wall: func() int64 { return wall.Now().UnixMilli() },
			Zone: c.usualLocation,
			Replaying: func() bool {
				r, ok := c.clk.(interface{ CaughtUp() bool })
				return ok && !r.CaughtUp()
			},
			Audits: func() connecthistory.Audits {
				if t := c.audits.Load(); t != nil {
					return t.Audits
				}
				return nil
			},
		}
	}
}

// journalConnect keeps the history of the connectors of a Connect cluster as it was just read: what changed since
// the reading before goes into the journal, and a reading that failed is kept for the gap it may make. While the
// state of the cluster changes the history is suspended and writes nothing (store.ErrSuspended).
func (c *Cluster) journalConnect(ctx context.Context, cc *connectCluster, rd connectReading) {
	if cc.jnl == nil {
		return
	}
	if rd.err != nil {
		cc.jnl.Down(ctx, rd.at, rd.err)
		return
	}
	if err := cc.jnl.Observe(ctx, rd.okAt, rd.list); err != nil && ctx.Err() == nil && !errors.Is(err, store.ErrSuspended) {
		c.log.Error("connect: the journal", "cluster", c.Cfg.ID, "connect", cc.cfg.Name, "err", err)
	}
}

// connectGesture says that Koncierge is acting on a connector of a Connect cluster, until the func it returns is
// called: its history is left to the first reading after the gesture (see connecthistory.Journal.Gesture).
func (cc *connectCluster) gesture(connector string) func() {
	if cc.jnl == nil {
		return func() {}
	}
	return cc.jnl.Gesture(connector)
}
