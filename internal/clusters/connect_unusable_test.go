package clusters

import (
	"testing"

	"koncierge/internal/connect"
	"koncierge/internal/diag"
)

const minute = int64(60 * 1000)

const aclTrace = "org.apache.kafka.common.errors.TopicAuthorizationException: Not authorized to access topics: [orders]\n\tat org.apache.kafka.clients.Foo.bar(Foo.java:1)"

func taskOn(id int, state, worker, trace string) connect.Task {
	return connect.Task{ID: id, State: state, Worker: worker, Trace: trace}
}

func issueKinds(is []diag.Issue) []string {
	out := []string{}
	for _, i := range is {
		out = append(out, i.Kind+" "+i.Subject)
	}
	return out
}

// A worker whose tasks all failed (2 or more) while a connector of them runs elsewhere seems unusable, with the cause when it is
// the same; one task alone, or tasks that fail everywhere, are not a worker in cause.
func TestWorkerUnusableAllFailed(t *testing.T) {
	failed := connect.Failed
	list := []connect.Connector{
		{Name: "a", Tasks: []connect.Task{taskOn(0, failed, "w1:8083", aclTrace), taskOn(1, failed, "w1:8083", aclTrace), taskOn(2, connect.Running, "w2:8083", "")}},
		{Name: "b", Tasks: []connect.Task{taskOn(0, connect.Running, "w2:8083", "")}},
	}
	got := suspectsOf(connectReading{list: list}, nil, 0)
	if s := got["w1:8083"]; s.Reason != "all_failed" || s.Tasks != 2 || s.Cause != "kafka_acl" {
		t.Errorf("all failed: %+v", got)
	}
	if _, ok := got["w2:8083"]; ok {
		t.Errorf("w2 is fine: %+v", got)
	}
	// Everything fails everywhere: not a worker.
	everywhere := []connect.Connector{{Name: "a", Tasks: []connect.Task{taskOn(0, failed, "w1:8083", ""), taskOn(1, failed, "w1:8083", ""), taskOn(2, failed, "w2:8083", "")}}}
	if got := suspectsOf(connectReading{list: everywhere}, nil, 0); len(got) != 0 {
		t.Errorf("everywhere: %+v", got)
	}
	// A single task is not enough.
	one := []connect.Connector{{Name: "a", Tasks: []connect.Task{taskOn(0, failed, "w1:8083", ""), taskOn(1, connect.Running, "w2:8083", "")}}}
	if got := suspectsOf(connectReading{list: one}, nil, 0); len(got) != 0 {
		t.Errorf("one task: %+v", got)
	}
}

// /health: 500 once is nothing, twice is a reason; an address that is no worker (a load balancer) is not a worker; the assignment
// error of a worker is its own reason.
func TestWorkerUnusableHealthAndAssignment(t *testing.T) {
	list := []connect.Connector{{Name: "a", Tasks: []connect.Task{taskOn(0, connect.Running, "w1:8083", ""), taskOn(1, connect.Running, "w2:8083", "")}}}
	rd := connectReading{list: list, health: map[string]addrHealth{
		"http://w1:8083": {State: connect.HealthUnhealthy, Reads: 1},
		"http://lb:80":   {State: connect.HealthUnhealthy, Reads: 5},
	}}
	if got := suspectsOf(rd, nil, 0); len(got) != 0 {
		t.Errorf("once or a balancer: %+v", got)
	}
	rd.health["http://w1:8083"] = addrHealth{State: connect.HealthUnhealthy, Reads: 2}
	if got := suspectsOf(rd, nil, 0); got["w1:8083"].Reason != "unhealthy" || len(got) != 1 {
		t.Errorf("twice: %+v", got)
	}
	rd.health = map[string]addrHealth{"http://w2:8083": {State: connect.HealthStarting, Reads: 3, Since: 0}}
	if got := suspectsOf(rd, nil, 9*minute); len(got) != 0 {
		t.Errorf("starting for 9 min: %+v", got)
	}
	if got := suspectsOf(rd, nil, 10*minute); got["w2:8083"].Reason != "unhealthy" {
		t.Errorf("starting for 10 min: %+v", got)
	}
	g := &workerGroup{Errors: map[string]int{"w1:8083": 1}}
	if got := suspectsOf(connectReading{list: list}, g, 0); got["w1:8083"].Reason != "config_behind" || len(got) != 1 {
		t.Errorf("assignment: %+v", got)
	}
}

// The 5 minutes are counted up to okAt: a Connect silent for 20 minutes opens nothing, and what was open stays.
func TestWorkerUnusableDurationStopsAtOkAt(t *testing.T) {
	list := []connect.Connector{{Name: "a", Tasks: []connect.Task{taskOn(0, connect.Running, "w1:8083", ""), taskOn(1, connect.Running, "w2:8083", "")}}}
	g := &workerGroup{Errors: map[string]int{"w1:8083": 1}}
	rd := connectReading{list: list, ok: true}
	rd.suspects = foldSuspects(nil, rd, g, 0)
	rd.okAt = 4 * minute
	if is := workerIssues("main", rd); len(is) != 0 {
		t.Errorf("4 min: %v", issueKinds(is))
	}
	rd.suspects = foldSuspects(rd.suspects, rd, g, 4*minute)
	if rd.suspects["w1:8083"].Since != 0 {
		t.Errorf("since moved: %+v", rd.suspects)
	}
	// Silence: nothing is folded, okAt does not advance, however late it is now: still nothing opens.
	if is := workerIssues("main", rd); len(is) != 0 {
		t.Errorf("silence: %v", issueKinds(is))
	}
	rd.okAt = 5 * minute
	is := workerIssues("main", rd)
	if len(is) != 1 || is[0].Kind != diag.KindConnectWorkerUnusable || is[0].Subject != "main/w1:8083" || is[0].Detail != "config_behind" || is[0].Severity != diag.Warn {
		t.Fatalf("5 min: %+v", is)
	}
	// Connect goes silent now: the problem stays, as the last reading left it.
	if is := workerIssues("main", rd); len(is) != 1 {
		t.Errorf("stays: %v", issueKinds(is))
	}
}

// Tasks unassigned: waiting is normal until the delay of the group (5 min without one) and a minute; the wait is counted to okAt;
// seen at the first reading of Koncierge, it is "at least".
func TestTasksUnassignedWaitThenBlock(t *testing.T) {
	list := []connect.Connector{{Name: "a", Tasks: []connect.Task{taskOn(0, connect.Unassigned, "", ""), taskOn(1, connect.Running, "w1:8083", "")}}}
	first := connectReading{}
	rd := connectReading{list: list, ok: true}
	rd.unassignedSince, rd.unassignedAtLeast = foldUnassigned(first, rd, 10*minute)
	if rd.unassignedSince != 10*minute || !rd.unassignedAtLeast {
		t.Fatalf("first: %d %v", rd.unassignedSince, rd.unassignedAtLeast)
	}
	again := connectReading{list: list, ok: true, unassignedSince: 10 * minute}
	if s, atLeast := foldUnassigned(again, rd, 14*minute); s != 10*minute || atLeast {
		t.Errorf("kept: %d %v", s, atLeast)
	}
	rd.okAt = 10*minute + 6*minute
	if is := workerIssues("main", rd); len(is) != 0 {
		t.Errorf("6 min, delay 5 + 1: %v", issueKinds(is))
	}
	rd.okAt = 10*minute + 6*minute + 1
	is := workerIssues("main", rd)
	if len(is) != 1 || is[0].Kind != diag.KindConnectTasksUnassigned || is[0].Subject != "main" || is[0].Total != 1 {
		t.Fatalf("blocked: %+v", is)
	}
	// The group announces 20 s: the wait is over past 1 min 20 s.
	// The delay is the one frozen at the readings that succeeded.
	rd.unassignedDelay = 20000
	rd.okAt = 10*minute + 2*minute
	if is := workerIssues("main", rd); len(is) != 1 {
		t.Errorf("delay read: %v", issueKinds(is))
	}
	// All assigned again: since is cleared.
	rd.list[0].Tasks[0] = taskOn(0, connect.Running, "w2:8083", "")
	if s, _ := foldUnassigned(rd, rd, 20*minute); s != 0 {
		t.Errorf("cleared: %d", s)
	}
}

// The group is read by the collection, not by the reading of Connect: a delay announced after the last reading that succeeded
// does not judge a wait that was counted up to that reading.
func TestTasksUnassignedDelayIsFrozenAtTheReading(t *testing.T) {
	list := []connect.Connector{{Name: "a", Tasks: []connect.Task{taskOn(0, connect.Unassigned, "", "")}}}
	first := connectReading{list: list, ok: true, unassignedSince: 10 * minute}
	first.unassignedDelay = foldUnassignedDelay(connectReading{}, first, nil) // group not known: 5 min
	next := first
	next.unassignedDelay = foldUnassignedDelay(first, next, &workerGroup{DelayMs: 20000, DelayRead: true})
	if next.unassignedDelay != defaultDelayMs {
		t.Fatalf("delay %d, want the largest seen (%d)", next.unassignedDelay, defaultDelayMs)
	}
	next.okAt = 10*minute + 2*minute // Connect silent since: 2 min of wait
	if is := workerIssues("main", next); len(is) != 0 {
		t.Errorf("a 20 s group read later judged a frozen wait: %v", issueKinds(is))
	}
	if unassignedBlocked(next) {
		t.Error("blocked on the route")
	}
	// A new episode starts again from the delay of its first reading.
	if d := foldUnassignedDelay(next, connectReading{unassignedSince: 40 * minute}, &workerGroup{DelayMs: 20000, DelayRead: true}); d != 20000 {
		t.Errorf("new episode delay %d", d)
	}
}
