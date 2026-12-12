package clusters

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/store"
)

// The loop that puts the temporary log levels back (the attempt at one line is revertConnectLog). It is apart from the reading of
// Connect: that one keeps 25 s of a step of 30, and a return inside it would delay it and write a gap in the journal. Nothing is kept
// in memory: the lines are in the base, so a restart loses none.

// connectLogGiveUp is how long after the due date the attempts go on; then the line fails and the button is left.
const connectLogGiveUp = 24 * time.Hour

// connectLogRound bounds the attempts of one turn on one Connect cluster, all its calls together (as connectRound for a reading).
const connectLogRound = connectRound

// followConnectLogs starts the loop of each Connect cluster of a cluster (one thread each: a slow Connect delays neither the others
// nor the reading), once the lines of what is no longer configured have been closed.
func (r *Registry) followConnectLogs(ctx context.Context, wg *sync.WaitGroup) {
	if r.approvals == nil {
		return
	}
	r.abandonOrphanLogs(ctx)
	for _, c := range r.list {
		for _, cc := range c.connects {
			wg.Add(1)
			go func(c *Cluster, name string) {
				defer wg.Done()
				r.followConnectLog(ctx, c, name)
			}(c, cc.cfg.Name)
		}
	}
}

// followConnectLog makes a turn now (a restart finds the lines whose date went by), then at each step of the reading, until ctx ends.
func (r *Registry) followConnectLog(ctx context.Context, c *Cluster, connect string) {
	for {
		func() {
			defer func() {
				if p := recover(); p != nil {
					r.log.Error("connect log: the return broke", "cluster", c.Cfg.ID, "connect", connect, "panic", p)
				}
			}()
			r.connectLogTurn(ctx, c, connect)
		}()
		select {
		case <-ctx.Done():
			return
		case <-c.connectWait():
		}
	}
}

// connectLogTurn makes one attempt at each line of a Connect cluster that is due, within connectLogRound.
func (r *Registry) connectLogTurn(ctx context.Context, c *Cluster, connect string) {
	st := r.approvals
	ctx, cancel := context.WithTimeout(ctx, connectLogRound)
	defer cancel()
	lines, err := st.ConnectLogsNotRendered(ctx, c.Cfg.ID, connect, "")
	if err != nil {
		if ctx.Err() == nil {
			r.log.Error("connect log: the lines cannot be read", "cluster", c.Cfg.ID, "err", err)
		}
		return
	}
	now := c.clk.Now().UnixMilli()
	for _, l := range lines {
		if ctx.Err() != nil {
			return
		}
		// changed and failed wait for a person; the others wait for their date.
		if (l.State != store.ConnectLogPreparing && l.State != store.ConnectLogRunning) || now < l.DueMs {
			continue
		}
		final := now > l.DueMs+connectLogGiveUp.Milliseconds()
		state, why, err := c.revertConnectLog(ctx, st, l, final, c.writeGuard)
		if state == revertWaits && why == waitJournal {
			c.logWaits.Store(l.ID, why)
		} else {
			c.logWaits.Delete(l.ID)
		}
		if err != nil && ctx.Err() == nil {
			r.log.Warn("connect log: the return of a level did not end", "cluster", c.Cfg.ID, "connect", connect, "logger", l.Logger, "state", state, "why", why, "err", err)
		}
	}
}

// abandonOrphanLogs ends the lines of a cluster that is no longer configured, or of a Connect cluster that its cluster no longer
// declares: nothing is left to write to. (A change of the addresses is judged by the attempt, against the line.)
func (r *Registry) abandonOrphanLogs(ctx context.Context) {
	st := r.approvals
	lines, err := st.ConnectLogsNotRendered(ctx, "", "", "")
	if err != nil {
		r.log.Error("connect log: the lines cannot be read", "err", err)
		return
	}
	for _, l := range lines {
		if l.State != store.ConnectLogPreparing && l.State != store.ConnectLogRunning {
			continue
		}
		// Judged on the configuration, not on what is open: a cluster that did not open at this start keeps its line, which waits.
		if c, ok := r.Get(l.Cluster); ok && slices.ContainsFunc(c.Cfg.Connect, func(x config.Connect) bool { return x.Name == l.Connect }) {
			continue
		}
		// The entry is finished first: a line ended with its entry left "started" would never be told. An entry that cannot be
		// finished leaves the line as it is, and the next start tries again.
		l.State, l.EndedMs, l.Error = store.ConnectLogAbandoned, r.clk.Now().UnixMilli(), errClusterGone
		if l.RevertAudit != 0 {
			if err := st.AuditFinish(ctx, l.RevertAudit, "action.failed."+actConnectorLog, map[string]any{"state": l.State, "error": l.Error}); err != nil && !errors.Is(err, store.ErrNotFound) {
				r.log.Error("connect log: the entry of a line cannot be finished", "id", l.ID, "err", err)
				continue
			}
		}
		if err := st.UpdateConnectLog(ctx, l); err != nil {
			r.log.Error("connect log: a line cannot be ended", "id", l.ID, "err", err)
		}
	}
}
