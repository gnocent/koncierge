package clusters

import (
	"context"
	"fmt"
	"net/http"

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/source"
)

// computesOnTheWholeCluster says that the plan of an action is computed on all the partitions, or all the groups, of
// the cluster, whatever it names: a reading that lacks a part of them gives a plan that is wrong and looks right (a
// drain that does not move what it did not see, a cleaning that keeps a group it should not). Every other kind reads
// the objects it names, or none: a topic that the reading lacks is refused there on its own (unknown topic).
//   - placement.move, drain, replication, rebalance and undo: the destinations are chosen against the placement of
//     every partition of the cluster (placementOf, which planMoves builds whatever it moves), a move of one topic
//     included;
//   - placement.leaders: an election of the cluster, or one that balances the leaders; the election of a named topic
//     reads that topic only, and is left out;
//   - offsets.clean: it keeps one group per topic out of all the groups.
//
// The other offsets actions name their groups (and the ACLs and quotas their principals): they are not listed.
func computesOnTheWholeCluster(b actionBody) bool {
	switch b.Kind {
	case actMove, actDrain, actReplication, actRebalance, actUndo, actRetry, actOffsetsClean:
		return true
	case actLeaders:
		return b.Topic == "" || b.Balance
	}
	return false
}

// readingIncompleteError is the refusal of an action that computes on the whole cluster while the reading of it lags
// behind the other brokers: it says what the reading lacks, and what to do.
func readingIncompleteError(c *Cluster, ri *collector.ReadingIncomplete) error {
	lack := ""
	switch {
	case ri.Partitions > 0 && ri.Topics > 0:
		lack = fmt.Sprintf(": it lacks %d partitions of %d topics", ri.Partitions, ri.Topics)
	case ri.Partitions > 0:
		lack = fmt.Sprintf(": it lacks %d partitions", ri.Partitions)
	}
	if ri.Broker == nil {
		// The doubt: nothing says that a broker lags, only that the reading could not be compared (the brokers
		// asked did not answer in the time of the action).
		return api.Error(http.StatusConflict, "reading_incomplete", fmt.Sprintf(
			"the reading of %s could not be confirmed%s: the other brokers asked what the cluster holds did not answer in time, and a plan computed on a reading that cannot be compared could be wrong. Try again in a moment",
			c.Cfg.ID, lack))
	}
	known := fmt.Sprintf(", which broker %d still holds", *ri.Broker)
	return api.Error(http.StatusConflict, "reading_incomplete", fmt.Sprintf(
		"the reading of %s is incomplete%s%s: a broker that lags behind the others served it, and a plan computed on it would be wrong. Wait for the lagging broker to catch up, then try again",
		c.Cfg.ID, lack, known))
}

// incompleteNow refuses while the collector says its last reading incomplete: no reading is made for it.
func (c *Cluster) incompleteNow() error {
	if c.coll == nil {
		return nil
	}
	if ri := c.coll.Health().ReadingIncomplete; ri != nil {
		return readingIncompleteError(c, ri)
	}
	return nil
}

// incompleteBy judges the topology that was just read for an action, which may have fallen on a broker that lags
// while the last collection was good, as the collector will judge it at its next cycle (it asks other brokers when it
// must, and changes nothing of what the collector holds).
func (c *Cluster) incompleteBy(ctx context.Context, topo *source.Topology) error {
	if c.coll == nil || topo == nil {
		return nil
	}
	if ri := c.coll.IncompleteBy(ctx, topo); ri != nil {
		return readingIncompleteError(c, ri)
	}
	return nil
}
