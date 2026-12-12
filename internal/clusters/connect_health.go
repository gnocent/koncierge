package clusters

import (
	"context"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"koncierge/internal/connect"
	"koncierge/internal/diag"
)

// What /health of each address says, asked in the background at each reading of Connect (connectEvery), apart from the reading: a
// worker in difficulty answers after 10 s, an address that is silent takes its 15 s, and neither delays what the reading is for. The
// answers wait in the cluster; the reading that succeeds next folds them in (foldHealth), so that the durations are those of the
// readings of Connect (up to okAt) and a Connect that is silent opens nothing.

// healthRound is the answers of the last round that nobody has folded yet, and the guard of one round at a time.
type healthRound struct {
	busy atomic.Bool
	wg   sync.WaitGroup
	mu   sync.Mutex
	raw  []connect.WorkerHealth
}

// start asks each address of the cluster, unless the round before is still going.
func (h *healthRound) start(ctx context.Context, cl *connect.Client) {
	if cl == nil || !h.busy.CompareAndSwap(false, true) {
		return
	}
	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		defer h.busy.Store(false)
		res := cl.Health(ctx)
		h.mu.Lock()
		h.raw = res
		h.mu.Unlock()
	}()
}

// take gives the answers once: a round is counted by one reading only.
func (h *healthRound) take() []connect.WorkerHealth {
	h.mu.Lock()
	defer h.mu.Unlock()
	raw := h.raw
	h.raw = nil
	return raw
}

// addrHealth is what an address said, and for how many readings of Connect in a row it has said it, since when.
type addrHealth struct {
	State   string `json:"state"`
	Status  int    `json:"status,omitempty"`
	Message string `json:"message,omitempty"`
	Reads   int    `json:"reads"`
	Since   int64  `json:"since"`
	// At is the date of the reading of Connect that folded it.
	At int64 `json:"at"`
}

// foldHealth adds the answers of a round to what the readings before said. An address that gave the same state as before goes on
// (Reads+1, the same Since); another state starts again. Addresses that are no longer asked are dropped.
func foldHealth(prev map[string]addrHealth, raw []connect.WorkerHealth, at int64) map[string]addrHealth {
	if raw == nil {
		return prev
	}
	out := make(map[string]addrHealth, len(raw))
	for _, h := range raw {
		a := addrHealth{State: h.State, Status: h.Status, Message: h.Message, Reads: 1, Since: at, At: at}
		if p, ok := prev[h.Address]; ok && p.State == h.State {
			a.Reads, a.Since = p.Reads+1, p.Since
		}
		out[h.Address] = a
	}
	return out
}

// How long a worker must seem unusable, and a worker that starts must take, before it is a problem; the wait of the tasks that no
// worker runs, past the rebalance delay (5 min when the group does not say it), before it is one.
const (
	suspectAfter    = 5 * 60 * 1000
	startingAfter   = 10 * 60 * 1000
	defaultDelayMs  = 5 * 60 * 1000
	unassignedGrace = 60 * 1000
)

// suspect is why a worker seems unusable, since the reading that first showed it.
type suspect struct {
	Reason string `json:"reason"` // all_failed, unhealthy or config_behind
	Cause  string `json:"cause,omitempty"`
	Tasks  int    `json:"tasks,omitempty"`
	Since  int64  `json:"since"`
}

// workerGroupOf gives the group of the workers of a Connect cluster, from the last collection; nil when none is tied to it.
func (c *Cluster) workerGroupOf(rd connectReading) *workerGroup {
	if c.coll == nil {
		return nil
	}
	topo := c.coll.Latest().Topology
	if topo == nil {
		return nil
	}
	loads := workersLoad(rd.list)
	ids := make([]string, len(loads))
	for i, w := range loads {
		ids[i] = w.ID
	}
	g, _ := connectGroupOf(topo.Groups, ids)
	return g
}

// suspectsOf gives, by worker, what is observed now: every task of the worker (2 or more) failed while a connector of those tasks
// runs elsewhere (the cause named when every failure has the same one), /health answers 500 twice in a row (or says it starts for 10
// minutes), the assignment of the worker carries an error. The first that holds is kept.
func suspectsOf(rd connectReading, g *workerGroup, now int64) map[string]suspect {
	out := map[string]suspect{}
	for _, w := range withMembers(workersLoad(rd.list), g) {
		total := 0
		for _, n := range w.Tasks {
			total += n
		}
		switch {
		case total >= 2 && w.Tasks[connect.Failed] == total && failedWhileOthersRun(rd.list, w.ID):
			out[w.ID] = suspect{Reason: "all_failed", Cause: commonCause(rd.list, w.ID), Tasks: total}
			continue
		}
		for addr, h := range rd.health {
			if hostPort(addr) != w.ID {
				continue
			}
			if (h.State == connect.HealthUnhealthy && h.Reads >= 2) || (h.State == connect.HealthStarting && now-h.Since >= startingAfter) {
				out[w.ID] = suspect{Reason: "unhealthy"}
			}
		}
		if _, ok := out[w.ID]; !ok && g != nil && g.Errors[w.ID] != 0 {
			out[w.ID] = suspect{Reason: "config_behind"}
		}
	}
	return out
}

// failedWhileOthersRun says whether a connector that has tasks on the worker has one running on another worker.
func failedWhileOthersRun(list []connect.Connector, id string) bool {
	for _, cn := range list {
		on := false
		for _, t := range cn.Tasks {
			on = on || t.Worker == id
		}
		if !on {
			continue
		}
		for _, t := range cn.Tasks {
			if t.Worker != id && t.State == connect.Running {
				return true
			}
		}
	}
	return false
}

// commonCause is the code that every trace of the tasks of the worker gives, "" when they differ or one has none.
func commonCause(list []connect.Connector, id string) string {
	code := ""
	for _, cn := range list {
		for _, t := range cn.Tasks {
			if t.Worker != id {
				continue
			}
			cs := connect.Classify(t.Trace)
			if len(cs) == 0 || (code != "" && cs[0].Code != code) {
				return ""
			}
			code = cs[0].Code
		}
	}
	return code
}

// foldSuspects keeps the date a reason first held, from the readings that succeeded.
func foldSuspects(prev map[string]suspect, rd connectReading, g *workerGroup, now int64) map[string]suspect {
	out := suspectsOf(rd, g, now)
	for id, s := range out {
		s.Since = now
		if p, ok := prev[id]; ok && p.Reason == s.Reason {
			s.Since = p.Since
		}
		out[id] = s
	}
	return out
}

// foldUnassigned gives since when tasks have been unassigned (0 for none), and whether that is "at least": the first reading of
// Koncierge already showed them.
func foldUnassigned(prev, next connectReading, now int64) (int64, bool) {
	switch {
	case unassignedTasks(next.list) == 0:
		return 0, false
	case prev.unassignedSince != 0:
		return prev.unassignedSince, prev.unassignedAtLeast
	}
	return now, !prev.ok
}

// foldUnassignedDelay gives the rebalance delay that the wait of the unassigned tasks is judged against: the largest one the group
// announced (else 5 min) at a reading that succeeded since they were first seen, 0 for none unassigned. It is frozen in the reading,
// so a group read later by the collection cannot judge a wait that Connect's silence has left where it was.
func foldUnassignedDelay(prev, next connectReading, g *workerGroup) int64 {
	if next.unassignedSince == 0 {
		return 0
	}
	delay := int64(defaultDelayMs)
	if g != nil && g.DelayRead {
		delay = g.DelayMs
	}
	if prev.unassignedSince == next.unassignedSince {
		return max(prev.unassignedDelay, delay)
	}
	return delay
}

// foldUnassignedDue gives the date up to which the wait of the unassigned tasks is normal: the largest one of the readings that
// succeeded since they were first seen, 0 for none unassigned. The delay a group announces is what is left to wait, so it is counted
// from the reading (now + delay); a group not read gives the default delay from the first sight. A delay announced as 0 is a date
// (now), not an unknown one. It is frozen in the reading, so a group read later by the collection cannot judge a wait that Connect's
// silence has left where it was.
func foldUnassignedDue(prev, next connectReading, g *workerGroup, now int64) int64 {
	if next.unassignedSince == 0 {
		return 0
	}
	due := next.unassignedSince + defaultDelayMs
	if g != nil && g.DelayRead {
		due = now + g.DelayMs
	}
	if prev.unassignedSince == next.unassignedSince && prev.unassignedDue != 0 {
		return max(prev.unassignedDue, due)
	}
	return due
}

// unassignedBlocked says whether the tasks have waited past the frozen due date (else the frozen delay) and one more minute. The wait is counted up
// to okAt, the last reading that succeeded, never to now.
func unassignedBlocked(rd connectReading) bool {
	if rd.unassignedSince == 0 {
		return false
	}
	if rd.unassignedDue != 0 {
		return rd.okAt > rd.unassignedDue+unassignedGrace
	}
	delay := rd.unassignedDelay
	if delay == 0 {
		delay = defaultDelayMs
	}
	return rd.okAt-rd.unassignedSince > delay+unassignedGrace
}

// workerIssues gives the problems of the workers of a Connect cluster: a worker that seems unusable for 5 minutes, tasks that
// nobody took past the rebalance delay. Durations stop at okAt: a Connect that is silent opens nothing, what was open stays.
func workerIssues(name string, rd connectReading) []diag.Issue {
	var out []diag.Issue
	ids := make([]string, 0, len(rd.suspects))
	for id := range rd.suspects {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		s := rd.suspects[id]
		if rd.okAt-s.Since < suspectAfter {
			continue
		}
		subject := name + "/" + id
		out = append(out, diag.Issue{ID: diag.KindConnectWorkerUnusable + ":" + subject, Kind: diag.KindConnectWorkerUnusable, Severity: diag.Warn,
			Subject: subject, Counts: diag.Counts{FailedTasks: s.Tasks}, Total: 1, Detail: strings.TrimSuffix(s.Reason+":"+s.Cause, ":"), Since: s.Since, Cause: s.Cause})
	}
	if unassignedBlocked(rd) {
		n := unassignedTasks(rd.list)
		out = append(out, diag.Issue{ID: diag.KindConnectTasksUnassigned + ":" + name, Kind: diag.KindConnectTasksUnassigned, Severity: diag.Warn,
			Subject: name, Total: n, Since: rd.unassignedSince})
	}
	return out
}
