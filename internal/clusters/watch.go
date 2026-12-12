package clusters

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"koncierge/internal/operations"
	"koncierge/internal/store"
)

// seenJournalBudget bounds one reading of the journal for the follow-up of the restarts.
const seenJournalBudget = 2 * time.Second

// seenWatchOf gives the follow-up of the restarts nobody declared: the captures of the collection, the rhythm in force, and the
// restarts the journal says (broker_restarted) when the log of the metadata is read.
func (c *Cluster) seenWatchOf(st *store.Store) *operations.Watcher {
	return operations.NewWatcher(operations.WatchDeps{
		Cluster: c.Cfg.ID, Store: st, Clock: c.clk,
		Input:  c.operationInput,
		Latest: c.latestCaptureAt,
		Agents: c.agentsAnswering,
		Interval: func() int64 {
			every := everyOr(c.Cfg.Collect.TopologyInterval, 30*time.Second)
			return max(every, c.coll.Health().PacedMs)
		},
		Journal: func(ctx context.Context, since int64) ([]operations.SeenJournal, bool, error) {
			if c.hist == nil || c.runsState() != runsLive {
				return nil, false, nil
			}
			ctx, cancel := context.WithTimeout(ctx, seenJournalBudget)
			defer cancel()
			evs, err := c.eventsOf(ctx, since, c.clk.Now().UnixMilli()+1, store.EventFilter{Types: []string{store.EvBrokerRestarted}})
			if err != nil {
				return nil, true, err
			}
			return seenJournalOf(evs), true, nil
		},
	})
}

// seenJournalOf turns the broker_restarted events into restarts: back at the date of the return, away down_ms before it.
func seenJournalOf(evs []store.Event) []operations.SeenJournal {
	var out []operations.SeenJournal
	for _, e := range evs {
		if e.Type != store.EvBrokerRestarted {
			continue
		}
		b, err := strconv.Atoi(e.Subject)
		if err != nil {
			continue
		}
		var d struct {
			DownMs int64 `json:"down_ms"`
		}
		_ = json.Unmarshal(e.Details, &d)
		back := restartAt(e)
		out = append(out, operations.SeenJournal{Broker: int32(b), Down: back - max(d.DownMs, 0), Back: back})
	}
	return out
}
