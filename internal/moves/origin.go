package moves

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"koncierge/internal/store"
)

// The kinds of job that carry a replication factor, and those that hand back or redo another job.
const (
	kindReplication = "placement.replication"
	kindUndo        = "placement.undo"
	kindRetry       = "placement.retry"
)

// ReasonFactor is the failure of a partition whose move would change the replication factor
// where the job does not come from a job of replication.
const ReasonFactor = "rf_change"

// Origin gives the kind of the job a chain of undo and retry comes from: the job itself when
// it is neither (its target, job:<n>, names the job it hands back or redoes). Ids go down
// along the chain, so it ends. A link that cannot be found is an error: the caller takes the
// safe side (no change of factor, a destructive gesture).
func Origin(ctx context.Context, st *store.Store, cluster string, job store.MoveJob) (string, error) {
	for {
		if job.Kind != kindUndo && job.Kind != kindRetry {
			return job.Kind, nil
		}
		n, err := strconv.ParseInt(strings.TrimPrefix(job.Target, "job:"), 10, 64)
		if err != nil || !strings.HasPrefix(job.Target, "job:") || n >= job.ID {
			return "", errors.New("moves: the job " + strconv.FormatInt(job.ID, 10) + " has no origin")
		}
		if job, err = st.MoveJobByID(ctx, cluster, n); err != nil {
			return "", err
		}
	}
}

// factorAllowed says whether the moves of a job may change the replication factor: only those
// of a job of replication, or of what undoes or retries one.
func (r *Runner) factorAllowed(ctx context.Context, job *store.MoveJob) bool {
	kind, err := Origin(ctx, r.st, r.cluster, *job)
	return err == nil && kind == kindReplication
}

func resizes(it store.MoveItem) bool { return len(it.After) != len(it.Before) }

// Origin gives the kind a chain of undo and retry comes from, as the package function does.
func (r *Runner) Origin(ctx context.Context, job store.MoveJob) (string, error) {
	return Origin(ctx, r.st, r.cluster, job)
}
