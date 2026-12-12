package clusters

import (
	"context"
	"strconv"

	"koncierge/internal/placement"
	"koncierge/internal/store"
)

// destructiveOrigin says whether a job comes, along its chain of undo and retry, from a
// drain or a rebalance, whose gesture asked for a typed number. A link that cannot be found
// takes the safe side: destructive.
func (c *Cluster) destructiveOrigin(ctx context.Context, job store.MoveJob) bool {
	kind, err := c.moves.Origin(ctx, job)
	return err != nil || kind == actDrain || kind == actRebalance
}

// factorBlockers refuses, before any approval, the moves that change the replication factor
// where the job does not come from a job of replication (K-30): the engine would fail them.
// job is the job that an undo takes back, zero for the other kinds.
func (c *Cluster) factorBlockers(ctx context.Context, kind string, job *store.MoveJob, list []placement.Move) []note {
	n := 0
	for _, m := range list {
		if len(m.From) != len(m.To) {
			n++
		}
	}
	if n == 0 || kind == actReplication {
		return nil
	}
	if job != nil {
		if origin, err := c.moves.Origin(ctx, *job); err == nil && origin == actReplication {
			return nil
		}
	}
	return []note{{Code: "rf_change", Detail: strconv.Itoa(n)}}
}
