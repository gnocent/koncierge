package collector

import (
	"context"
	"errors"
	"slices"
	"strings"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

// tracker is the follow of the clients of the cluster, made at the first use: its start is the instant of the first call, so
// the window without "gone" runs from the start of the collection. The caller holds clientMu.
func (c *Cluster) tracker() *ClientTracker {
	if c.clients == nil {
		c.clients = NewClientTracker(c.clk.Now().UnixMilli())
		c.clients.muteAfter = max(clientGapMin, 4*c.cfg.Collect.TopologyInterval.Milliseconds())
	}
	return c.clients
}

// readClients picks up the rows of the last run, moved on by the time the collection was stopped (store.LoadClientSeen). Without
// them everything is learned without a word: the safe side.
func (c *Cluster) readClients(ctx context.Context) {
	rows, err := c.hist.LoadClientSeen(ctx)
	if err != nil {
		c.log.Warn("client names not read", "err", err)
		c.clientMu.Lock()
		c.clientsLost = true
		c.clientMu.Unlock()
		return
	}
	c.clientMu.Lock()
	c.clientsLost = false
	c.tracker().Load(rows)
	c.tracker().Resume(c.clk.Now().UnixMilli())
	c.clientMu.Unlock()
}

// observeClients gives the tracker the groups of a capture. A group not described (refused), not read (coordinator) or absent
// from the list is time not observed. It returns what changed in the groups.
func (c *Cluster) observeClients(t *source.Topology) []ClientDelta {
	seen := make([]GroupSeen, 0, len(t.Groups))
	for i := range t.Groups {
		g := &t.Groups[i]
		gs := GroupSeen{Name: g.Name, Read: !g.Undescribed && !t.OffsetsLeaderLost(g.Name)}
		for _, m := range g.Members {
			gs.Members = append(gs.Members, MemberSeen{ClientID: m.ClientID, Host: strings.TrimPrefix(m.ClientHost, "/")})
		}
		seen = append(seen, gs)
	}
	c.clientMu.Lock()
	defer c.clientMu.Unlock()
	deltas := c.tracker().Observe(t.At, seen)
	for _, d := range deltas {
		c.clientEvents = append(c.clientEvents, store.ClientChange{At: t.At, LastReadMs: d.LastReadMs, OneReading: d.OneReading, Group: d.Group, New: d.New, Gone: d.Gone, NewTotal: d.NewTotal, GoneTotal: d.GoneTotal, GoneMinMs: d.GoneMinMs, GoneMaxMs: d.GoneMaxMs})
	}
	return deltas
}

// clientChangesFor gives the changes not yet written with a capture, and the call that takes them for good once the capture is
// stored: a capture that fails leaves them for the next one, and one is never written twice.
func (c *Cluster) clientChangesFor() ([]store.ClientChange, func()) {
	c.clientMu.Lock()
	taken := slices.Clone(c.clientEvents)
	c.clientMu.Unlock()
	return taken, func() {
		c.clientMu.Lock()
		defer c.clientMu.Unlock()
		c.clientEvents = slices.Delete(c.clientEvents, 0, min(len(taken), len(c.clientEvents)))
	}
}

// flushUrgentClients writes the rows that go with the event just stored (see ClientTracker.Urgent). A failure leaves them for
// the due date.
func (c *Cluster) flushUrgentClients(ctx context.Context) {
	if c.putClients == nil {
		return
	}
	c.clientWrite.Lock()
	defer c.clientWrite.Unlock()
	c.clientMu.Lock()
	if c.clientsLost {
		c.clientMu.Unlock()
		return
	}
	rows := c.tracker().Urgent()
	c.clientMu.Unlock()
	if len(rows) == 0 {
		return
	}
	if err := c.putClients(ctx, append(rows, store.ClientSeen{Kind: store.ClientKindUrgent}), nil); err != nil {
		if !errors.Is(err, store.ErrSuspended) {
			c.log.Error("put client names", "err", err)
		}
		return
	}
	c.clientMu.Lock()
	c.tracker().Written(rows)
	c.clientMu.Unlock()
}

// flushClients writes the rows that changed, and the instant of the write, in one transaction, at the marks' due date. The
// instant is renewed even when no row changed: a stop is then counted from it. It holds no lock while it writes.
func (c *Cluster) flushClients(ctx context.Context) error {
	if c.putClients == nil {
		return nil
	}
	c.clientWrite.Lock()
	defer c.clientWrite.Unlock()
	c.clientMu.Lock()
	if c.clientsLost {
		c.clientMu.Unlock()
		return nil
	}
	gone := c.tracker().Forget(c.clk.Now().UnixMilli())
	rows := c.tracker().Dirty()
	if at := c.tracker().lastAt; at > 0 {
		rows = append(rows, store.ClientSeen{Kind: store.ClientKindSaved, LastMs: at}) // a stop is counted from the last reading
	}
	c.clientMu.Unlock()
	if err := c.putClients(ctx, rows, gone); err != nil {
		return err
	}
	c.clientMu.Lock()
	c.tracker().Written(rows)
	c.clientMu.Unlock()
	return nil
}

// flushClientsLogged is flushClients with the handling of a failure of the flush: a suspended history is not a failure.
func (c *Cluster) flushClientsLogged(ctx context.Context, failed *error) {
	if err := c.flushClients(ctx); err != nil {
		if errors.Is(err, store.ErrSuspended) {
			if *failed == nil {
				*failed = err
			}
			return
		}
		c.log.Error("put client names", "err", err)
		*failed = err
	}
}
