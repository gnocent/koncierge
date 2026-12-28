package operations

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"koncierge/internal/store"
)

// AroundEvery is the step of the loop that works out what happened near the operations that ended.
const AroundEvery = time.Minute

// AroundGiveUp is how long after its end an operation is still worked out; past it, it stays "not worked out".
const AroundGiveUp = 24 * time.Hour

// aroundMu lets one calculation run at a time, whatever the cluster.
var aroundMu sync.Mutex

// RunAround works out, apart from the steps and out of their lock, what happened near the operations that ended, until ctx ends.
func (r *Runner) RunAround(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-r.d.Clock.After(AroundEvery):
			func() {
				defer func() {
					if p := recover(); p != nil {
						r.d.Log.Error("operations: around broke", "cluster", r.d.Cluster, "panic", p)
					}
				}()
				if err := r.AroundOnce(ctx); err != nil && ctx.Err() == nil {
					r.d.Log.Error("operations: around", "cluster", r.d.Cluster, "err", err)
				}
			}()
		}
	}
}

// AroundOnce goes over the operations of the cluster that ended in the last 24 hours and have no "around" yet. One that is not yet
// due, or whose calculation fails (a deadline included), is left for the next pass. It never takes the lock of the runner: a long
// calculation does not hold back Step nor the alerts.
func (r *Runner) AroundOnce(ctx context.Context) error {
	if r.d.Around == nil {
		return nil
	}
	now := r.d.Clock.Now().UnixMilli()
	ops, err := r.d.Store.OperationsWithoutAround(ctx, now-AroundGiveUp.Milliseconds())
	if err != nil {
		return err
	}
	for _, op := range ops {
		if op.Cluster != r.d.Cluster {
			continue
		}
		a, ready, err := r.aroundLocked(ctx, op, now)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			r.d.Log.Warn("operations: around not worked out, taken up later", "cluster", r.d.Cluster, "operation", op.ID, "err", err)
			continue
		}
		if !ready {
			continue
		}
		raw, err := json.Marshal(a)
		if err != nil {
			return err
		}
		if err := r.d.Store.SetAround(ctx, op.ID, raw); err != nil {
			return err
		}
	}
	return nil
}

// aroundLocked works one calculation out under the global lock, released even if it panics.
func (r *Runner) aroundLocked(ctx context.Context, op store.Operation, now int64) (Around, bool, error) {
	aroundMu.Lock()
	defer aroundMu.Unlock()
	return r.d.Around(ctx, op, now)
}

// ExpectedNow is the number of alerts held back by the operation in progress, as of the last step: those that lasted.
func (r *Runner) ExpectedNow() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.st == nil {
		return 0
	}
	return len(r.st.Held)
}
