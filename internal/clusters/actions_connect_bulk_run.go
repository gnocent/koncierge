package clusters

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"koncierge/internal/connect"
)

// bulkWorkers is how many connectors of a bulk are acted on at once.
const bulkWorkers = 8

// The outcome of a connector in the result of a bulk.
const (
	outcomeDone    = "done"    // Connect took it
	outcomeRefused = "refused" // Connect refused it, or could not be asked: nothing was changed
	outcomeUnknown = "unknown" // it was sent, and the answer was lost: it may have been applied
	outcomeSkipped = "skipped" // the connector is no longer one that the operation concerns
)

// bulkOutcome is what became of one connector.
type bulkOutcome struct {
	Connector string `json:"connector"`
	Outcome   string `json:"outcome"`
	// Reason is, for a skipped one, why (as in the plan); for a refused one, the class of the refusal (rebalancing, unreachable, error).
	Reason string `json:"reason,omitempty"`
	// Status is the HTTP status of a refusal, when there was one.
	Status int `json:"status,omitempty"`
	// State is the state read at the end.
	State string `json:"state,omitempty"`
}

// bulkResult is what the execution answers, and what the entry of the bulk keeps.
type bulkResult struct {
	Connect string        `json:"connect"`
	Op      string        `json:"op"`
	Items   []bulkOutcome `json:"items"`
	Done    int           `json:"done"`
	Refused int           `json:"refused"`
	Unknown int           `json:"unknown"`
	Skipped int           `json:"skipped"`
}

// bulkDo sends the operation for one connector.
func bulkDo(ctx context.Context, cc *connectCluster, op, name string) error {
	switch op {
	case bulkPause:
		return cc.client.Pause(ctx, name)
	case bulkResume:
		return cc.client.Resume(ctx, name)
	case bulkStop:
		return cc.client.Stop(ctx, name)
	}
	return cc.client.Restart(ctx, name, true, true)
}

// runBulk acts on the connectors of the plan, a few at a time. Each is read again at Connect just before its turn, and the one that the
// operation no longer concerns is skipped. For each one it acted on, the entry of the audit trail is written right after the gesture and
// before the mark that tells the history of the connector that Koncierge is acting is let go (connecthistory.GestureSettle is short: an
// entry written at the end of a long bulk would make the connectors of its start look changed from outside). Nothing is sent again.
// The 30 seconds of a request do not cut a bulk: it runs apart from the request (a client that leaves does not stop it), each connector
// has the budget of an action, and the whole is bounded by that budget for each round of workers. A connector that was not sent before
// that end is told interrupted, with no entry of failure: nothing was done to it.
func runBulk(ctx context.Context, c *Cluster, cc *connectCluster, p *prepared, entry int64, b actionBody, plan bulkView) (any, error) {
	base := context.WithoutCancel(ctx)
	ctx, stop := context.WithTimeout(base, actionBudget*time.Duration((len(plan.Items)+bulkWorkers-1)/bulkWorkers))
	defer stop()
	names := make([]string, len(plan.Items))
	for i, it := range plan.Items {
		names[i] = it.Connector
	}
	outcomes := make([]bulkOutcome, len(names))
	var cursor atomic.Int64
	var wg sync.WaitGroup
	for range min(bulkWorkers, len(names)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				k := int(cursor.Add(1)) - 1
				if k >= len(names) {
					return
				}
				outcomes[k] = bulkOne(ctx, c, cc, p, entry, b, names[k])
			}
		}()
	}
	wg.Wait()
	res := bulkResult{Connect: b.Connect, Op: b.Op, Items: outcomes}
	for _, o := range outcomes {
		switch o.Outcome {
		case outcomeDone:
			res.Done++
		case outcomeRefused:
			res.Refused++
		case outcomeUnknown:
			res.Unknown++
		default:
			res.Skipped++
		}
	}
	// One last reading, for the screens and the problems, and the state of each connector as it is then.
	rctx, cancel := context.WithTimeout(base, connectSettle)
	defer cancel()
	c.refreshConnect(rctx, cc, true)
	if rd := cc.snapshot(); rd.err == nil {
		for i := range res.Items {
			for _, cn := range rd.list {
				if cn.Name == res.Items[i].Connector {
					res.Items[i].State = cn.State
				}
			}
		}
	}
	return res, nil
}

// bulkOne reads one connector, acts on it if the operation still concerns it, and writes its entry.
func bulkOne(ctx context.Context, c *Cluster, cc *connectCluster, p *prepared, entry int64, b actionBody, name string) bulkOutcome {
	out := bulkOutcome{Connector: name}
	if ctx.Err() != nil {
		out.Outcome, out.Reason = outcomeSkipped, "interrupted"
		return out
	}
	ctx, cancelOne := context.WithTimeout(ctx, actionBudget)
	defer cancelOne()
	target := c.Cfg.ID + "/" + b.Connect + "/" + name
	kind := bulkKind(b.Op)
	details := func(before, after connectView) map[string]any {
		d := map[string]any{"before": before, "after": after, "bulk": entry}
		if b.Op == bulkRestartFailed {
			d["include_tasks"], d["only_failed"] = true, true
		}
		return d
	}
	fail := func(err error, before connectView, state string) {
		d := details(before, before)
		d["error"], d["state"] = err.Error(), state
		p.child("action.failed."+kind, target, d)
	}
	cn, err := cc.client.Connector(ctx, name)
	if err != nil {
		if connect.NotFound(err) {
			out.Outcome, out.Reason = outcomeSkipped, "unknown_connector"
			return out
		}
		out.Outcome, out.Reason = outcomeRefused, refusalClass(err)
		out.Status = refusalStatus(err)
		fail(err, connectView{Connect: b.Connect, Connector: name}, "failed")
		return out
	}
	before, after, skip := bulkMove(b.Op, b.Connect, cn)
	if skip != "" {
		out.Outcome, out.Reason = outcomeSkipped, skip
		return out
	}
	if ctx.Err() != nil {
		out.Outcome, out.Reason = outcomeSkipped, "interrupted"
		return out
	}
	release := cc.gesture(name)
	defer release()
	err = bulkDo(ctx, cc, b.Op, name)
	switch {
	case err == nil:
		out.Outcome = outcomeDone
		p.child("action."+kind, target, func() map[string]any { d := details(before, after); d["state"] = "done"; return d }())
	case connect.StateUnknown(err):
		out.Outcome = outcomeUnknown
		fail(err, before, "unknown")
	default:
		out.Outcome, out.Reason, out.Status = outcomeRefused, refusalClass(err), refusalStatus(err)
		fail(err, before, "failed")
	}
	return out
}

// refusalClass words why Connect did not take a gesture: rebalancing (409), unreachable, or another error.
func refusalClass(err error) string {
	if r := refusalStatus(err); r == 409 {
		return "rebalancing"
	}
	if connect.Unreachable(err) {
		return "unreachable"
	}
	return "error"
}

func refusalStatus(err error) int {
	var e *connect.Error
	if errors.As(err, &e) {
		return e.Status
	}
	return 0
}
