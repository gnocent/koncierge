package main

import (
	"context"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/store"
)

// The first reading of the versions of the cluster `upgrade` (v33, lot F3a), written before the server starts: twelve brokers on 3.9 from the start of
// the replay. The replay runs 4,000 times faster than the machine, so a first reading that comes a second late (a loaded machine, thirty clusters opening
// at once) would find the first brokers already on 4.0 and never see 3.9: with this row the history of the climb does not depend on the pace.
const (
	upgradeBrokers = 12
	upgradeLine    = "3.9"
)

func seedUpgrade(ctx context.Context, data, cluster string, now time.Time) error {
	st, err := store.Open(ctx, data, clock.NewManual(now))
	if err != nil {
		return err
	}
	defer st.Close()
	from := now.Add(-26 * time.Hour).UnixMilli() // before the start of the replay (25 h), as a server that had read the cluster since the day before
	for id := int32(1); id <= upgradeBrokers; id++ {
		if err := st.AddRelease(ctx, store.BrokerRelease{Cluster: cluster, Broker: id, From: from, Line: upgradeLine, Source: store.ReleaseFromFeatures}); err != nil {
			return err
		}
	}
	return nil
}
