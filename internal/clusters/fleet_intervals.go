package clusters

import (
	"context"
	"sync"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// The intervals of the problems of a cluster (the history, store/history_issues.go) follow what the pass of the alerts
// finds. The key of an interval is the ID of the problem (diag.Issue.ID: its kind and its principal object, stable from
// one reading to the next), its kind the Kind of the problem. Only the problems count: an upcoming one (ClassRisk) and an
// operation are not written. The level is high, medium or low by the Severity (Severe, Warn, the rest). A cluster that
// is out of reach (StateUnreachable, StateNever) has the single interval unreachableKey, and none other: the problems
// it had are closed. A cluster being read (StateReading) knows nothing yet and changes nothing.

const unreachableKey = "_unreachable"

// unreachableKind is the Kind written for the interval of a cluster that is out of reach.
const unreachableKind = "unreachable"

// replayStep is the cadence, on the clock of a replayed cluster, of the light pass of the intervals.
const replayStep = 10 * time.Minute

// issueTrack is the open intervals of the cluster as the history has them, kept in memory so that a pass where nothing
// changes writes nothing. It is loaded at the first pass.
type issueTrack struct {
	mu     sync.Mutex
	loaded bool
	open   map[string]string // key -> level
}

type issueWant struct{ kind, level string }

func issueLevelOf(is FleetIssue) string {
	switch is.Severity {
	case diag.Severe:
		return store.IssueHigh
	case diag.Warn:
		return store.IssueMedium
	}
	return store.IssueLow
}

// syncIntervals brings the open intervals of the history to the problems of the instant at (Unix ms, the clock of the
// cluster). A fault of the history is left for the next pass.
func (c *Cluster) syncIntervals(ctx context.Context, state string, issues []FleetIssue, at int64) {
	if c.hist == nil || state == StateReading {
		return
	}
	t := &c.ivs
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.loaded && !c.loadIntervals(ctx, t) {
		return
	}
	// A week that began since the intervals were opened: close them at the boundary and reopen them in the new file.
	if c.hist.CarryIssues(ctx, at) != nil {
		return
	}
	want := map[string]issueWant{}
	if state != StateOK {
		want[unreachableKey] = issueWant{unreachableKind, store.IssueUnreachable}
	} else {
		for _, is := range issues {
			if is.Class == ClassProblem {
				want[is.ID] = issueWant{is.Kind, issueLevelOf(is)}
			}
		}
	}
	for key := range t.open {
		if _, ok := want[key]; !ok && c.hist.CloseIssue(ctx, key, at) == nil {
			delete(t.open, key)
		}
	}
	for key, w := range want {
		if t.open[key] != w.level && c.hist.OpenIssue(ctx, key, w.kind, w.level, at) == nil {
			t.open[key] = w.level
		}
	}
}

// loadIntervals reads the intervals left open by the last run, in whichever week file they stand, and closes them at
// the last pass known, so that the stop does not count as a problem: the last capture that read the cluster before the
// start of this run (its clock), or the start itself when there is none. The next pass reopens what is still there. It
// also notes the run for the history (the start of the tracking, or the gap since the last pass known).
func (c *Cluster) loadIntervals(ctx context.Context, t *issueTrack) bool {
	open, err := c.hist.OpenIssues(ctx)
	if err != nil {
		return false
	}
	at := c.startedAt
	last, err := c.hist.CaptureAt(ctx, c.startedAt)
	if err != nil {
		return false
	}
	var lastTS int64
	if last != nil {
		at, lastTS = last.TS, last.TS
	}
	if len(open) > 0 && c.hist.CloseAllOpen(ctx, at) != nil {
		return false
	}
	if c.hist.MarkIssueRun(ctx, lastTS, c.startedAt) != nil {
		return false
	}
	t.open, t.loaded = map[string]string{}, true
	return true
}

// lightPass is the pass of the intervals alone, made during a replay: the diagnosis and the classes, the intervals, and
// nothing else (no memo, no alert, no mail, no export).
func (r *Registry) lightPass(ctx context.Context, c *Cluster) {
	defer func() {
		if p := recover(); p != nil {
			r.log.Error("intervals: the diagnosis broke", "cluster", c.Cfg.ID, "panic", p)
		}
	}()
	hl := c.healthNow()
	topo := c.coll.Latest().Topology
	state, _ := fleetStateOf(hl, topo, topo != nil)
	at := c.clk.Now().UnixMilli()
	var issues []FleetIssue
	if state == StateOK {
		items, _, _, err := c.issuesNow(ctx)
		if err != nil {
			return
		}
		issues, _ = classify(items, at)
	}
	c.syncIntervals(ctx, state, issues, at)
}
