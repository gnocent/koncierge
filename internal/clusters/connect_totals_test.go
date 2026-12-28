package clusters

import (
	"encoding/json"
	"reflect"
	"testing"

	"koncierge/internal/connect"
	connectfake "koncierge/internal/connect/fake"
	"koncierge/internal/source"
)

// The figures of the header never move with what the list is asked to keep.
func TestTotalsIgnoreFiltersSortAndPage(t *testing.T) {
	r := connectSimRig(t)
	r.c.ReadConnectNow(r.ctx)
	all := r.connectList("")
	got := all.Totals
	tasks, running := 0, 0
	for _, it := range all.Items {
		tasks += len(it.TaskList)
		running += it.TaskStates[connect.Running]
	}
	if got.Connectors != 4 || got.Tasks != tasks || got.TasksRunning != running || got.Workers == 0 || got.WorkersFailed == 0 {
		t.Errorf("totals: %+v", got)
	}
	if f := got.Failed; f == nil || f.N != 1 || f.Name != "audit-sink" || f.Since == 0 || !f.SinceAtLeast {
		t.Errorf("failed: %+v", got.Failed)
	}
	if got.Lag == nil || (got.Worst == nil) != (*got.Lag == 0) {
		t.Errorf("lag: %v worst %+v", got.Lag, got.Worst)
	}
	for _, q := range []string{"?q=orders-source", "?state=PAUSED", "?type=source", "?connect=none", "?sort=name", "?limit=1&offset=2", "?topic=none"} {
		if other := r.connectList(q).Totals; !reflect.DeepEqual(other, got) {
			a, _ := json.Marshal(other)
			b, _ := json.Marshal(got)
			t.Errorf("%s: %s, not %s", q, a, b)
		}
	}
}

// The lag adds up what is known and counts what is not; the worst sink and the oldest dated failure are named.
func TestTotalsNameTheWorstAndTheOldest(t *testing.T) {
	lag := func(n int64) *int64 { return &n }
	var tot connectTotals
	for _, it := range []connectorItem{
		{Name: "unread", Type: connect.Sink, Health: healthFailed},
		{Name: "small", Type: connect.Sink, Lag: lag(3), Health: healthFailed, FailedSince: 20},
		{Name: "large", Type: connect.Sink, Lag: lag(7), Health: healthFailed, FailedSince: 10, FailedSinceAtLeast: true},
		{Name: "source", Type: connect.Source, Health: healthPaused},
	} {
		tot.add(it)
	}
	if tot.Lag == nil || *tot.Lag != 10 || tot.LagUnread != 1 || tot.Worst == nil || tot.Worst.Name != "large" || tot.Paused != 1 {
		t.Errorf("%+v %+v", tot, tot.Worst)
	}
	if f := tot.Failed; f == nil || f.N != 3 || f.Name != "large" || f.Since != 10 || !f.SinceAtLeast {
		t.Errorf("failed: %+v", f)
	}
}

// A worker of the group that runs nothing is counted, and is not one with a failed task.
func TestTotalsCountAWorkerWithoutTask(t *testing.T) {
	list := []connect.Connector{{Name: "a", Worker: "w1:8083", Tasks: []connect.Task{{ID: 0, State: connect.Failed, Worker: "w1:8083"}}}}
	grp := source.Group{Name: "connect-main", ProtocolType: protocolTypeConnect, Members: []source.Member{
		workerMember("m1", "http://w1:8083/", "m1", 0, 0),
		workerMember("m2", "http://w0:8083/", "m1", 0, 7),
	}}
	var tot connectTotals
	tot.addWorkers([]source.Group{grp}, list)
	if tot.Workers != 2 || tot.WorkersFailed != 1 {
		t.Errorf("%+v", tot)
	}
}

// A day read without a failure is a day followed: the recurrences start at the first reading.
func TestRecurrenceStartsAtTheFirstReading(t *testing.T) {
	r := connectOn(t, connectfake.Demo())
	r.c.readConnects(r.ctx, true)
	first := r.clk.Now().UnixMilli()
	var out recurrenceOut
	if status := r.get("/api/v1/clusters/demo/connect/main/orders-source/recurrence", &out); status != 200 || out.JournalFrom != first {
		t.Errorf("%d: journal from %d, first reading %d", status, out.JournalFrom, first)
	}
}

// A connector said running that has no task is not one that runs well: it is counted over all, not over a page.
func TestTotalsCountRunningConnectorsWithNoTask(t *testing.T) {
	var tot connectTotals
	for _, it := range []connectorItem{
		{Name: "empty", State: connect.Running, Health: healthOther},
		{Name: "stopped", State: connect.Stopped, Health: healthOther},
		{Name: "lost", State: connect.Running, Health: healthOther, TaskList: []connectItemTask{{ID: 0, State: connect.Unassigned}}},
	} {
		tot.add(it)
	}
	if tot.NoTask != 1 {
		t.Errorf("%d", tot.NoTask)
	}
}
