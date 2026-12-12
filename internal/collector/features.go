package collector

import (
	"context"
	"errors"
	"sync"
	"time"
)

// FeaturesEvery is the pace of the reading of the finalized features: they change when
// an operator upgrades the cluster, and a reading costs one request.
const FeaturesEvery = time.Hour

// CollectFeatures has the source read the finalized features of the cluster. The source keeps them
// and the topologies that follow carry them. A cluster that does not answer, refuses the
// request or does not know it leaves what the source kept: nothing is told of it, as the
// features say nothing of the health of the cluster.
//
// Until they have been read once (a Koncierge started while the cluster could not be reached), the
// reading is made again after each topology reading that succeeds (featuresMissing), not an hour
// later: the ELR and the panel of the features wait for them.
func (c *Cluster) CollectFeatures(ctx context.Context) {
	gen, changed := c.begin() // before anything is read: see admit
	if changed {              // nothing is asked of the other cluster
		return
	}
	_, err := c.src.Features(ctx)
	if err == nil {
		// The source keeps them from the moment it reads them, and the topologies that follow carry them: a refusal
		// has it forget them (admit), and they are read again.
		if ok, _ := c.admit(ctx, gen); ok {
			c.featuresRead.Store(true)
		}
		return
	}
	if !errors.Is(ctx.Err(), context.Canceled) {
		c.log.Debug("features", "err", err)
	}
}

// featuresMissing reads the features again when none was ever read and the topology has just been read:
// the cluster answers, so the features may. The pace of the hour starts once they are read.
func (c *Cluster) featuresMissing(ctx context.Context) {
	if c.featuresRead.Load() {
		return
	}
	c.mu.RLock()
	ok := c.health.LastTopologyOK
	c.mu.RUnlock()
	if ok {
		c.guard(ctx, c.CollectFeatures)
	}
}

// startFeaturesLoop reads the features again every FeaturesEvery, until ctx ends (Run reads
// them once before its first topology).
func (c *Cluster) startFeaturesLoop(ctx context.Context, wg *sync.WaitGroup) {
	wg.Go(func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-c.clk.After(FeaturesEvery):
				c.guard(ctx, c.CollectFeatures)
			}
		}
	})
}
