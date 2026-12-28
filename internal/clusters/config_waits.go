package clusters

import (
	"context"
	"strconv"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// configPast reads what dates the settings of the brokers over the window of the runs: the rows of the history, and the
// last start of each broker that is known.
func (c *Cluster) configPast(ctx context.Context, at int64) ([]diag.ConfigRow, map[int32]int64, error) {
	from := at - runsWindow.Milliseconds()
	kept, err := c.hist.BrokerConfigs(ctx, from, at)
	if err != nil {
		return nil, nil, err
	}
	events, err := c.eventsOf(ctx, from, at, store.EventFilter{Types: []string{store.EvBrokerRestarted}})
	if err != nil {
		return nil, nil, err
	}
	started := map[int32]int64{}
	for _, e := range events {
		if id, err := strconv.ParseInt(e.Subject, 10, 32); err == nil && e.TsHi <= at {
			started[int32(id)] = max(started[int32(id)], restartAt(e))
		}
	}
	rows := make([]diag.ConfigRow, len(kept))
	for i, r := range kept {
		rows[i] = diag.ConfigRow(r)
	}
	return rows, started, nil
}
