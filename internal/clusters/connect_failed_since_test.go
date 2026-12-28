package clusters

import (
	"context"
	"testing"
	"time"

	connectfake "koncierge/internal/connect/fake"
)

func (r *rig) connectorOf(name string) (connectorItem, connectorOut) {
	r.t.Helper()
	var d connectorOut
	if status := r.get("/api/v1/clusters/demo/connect/main/"+name, &d); status != 200 {
		r.t.Fatalf("detail %s: %d", name, status)
	}
	for _, it := range r.connectList("").Items {
		if it.Name == name {
			return it, d
		}
	}
	r.t.Fatalf("%s is not listed", name)
	return connectorItem{}, d
}

// The date of a failure is the one of the marks: a Koncierge that restarts still has it.
func TestFailedSinceSurvivesARestart(t *testing.T) {
	f := connectfake.Demo()
	f.Heal("audit-sink")
	r := connectOn(t, f)
	r.c.readConnects(r.ctx, true)
	if it, _ := r.connectorOf("audit-sink"); it.FailedSince != 0 || len(it.TaskList) != 2 {
		t.Fatalf("not failed: %+v", it)
	}
	f.FailTask("audit-sink", 1, connectfake.FailedTrace)
	r.readAfter(31 * time.Second)
	seen := r.clk.Now().UnixMilli()
	r.c.openJournals(r.clk)
	r.readAfter(time.Minute)
	it, d := r.connectorOf("audit-sink")
	if it.FailedSince != seen || it.FailedSinceAtLeast || d.FailedSince != seen {
		t.Errorf("since %d, item %d, detail %d", seen, it.FailedSince, d.FailedSince)
	}
	if it.TaskList[0].FailedSince != 0 || it.TaskList[1].FailedSince != seen || d.Tasks[1].FailedSince != seen || d.Tasks[0].FailedSince != 0 {
		t.Errorf("tasks: %+v / %+v", it.TaskList, d.Tasks)
	}
}

func TestFailedAtTheFirstReadingSaysAtLeast(t *testing.T) {
	r := connectOn(t, connectfake.Demo())
	r.c.readConnects(r.ctx, true)
	first := r.clk.Now().UnixMilli()
	r.readAfter(time.Minute)
	it, d := r.connectorOf("audit-sink")
	if it.FailedSince != first || !it.FailedSinceAtLeast || d.FailedSince != first || !d.FailedSinceAtLeast {
		t.Errorf("first %d: item %d %v, detail %d %v", first, it.FailedSince, it.FailedSinceAtLeast, d.FailedSince, d.FailedSinceAtLeast)
	}
}

func TestDetailCountsItsFailures(t *testing.T) {
	r := connectOn(t, connectfake.Demo())
	r.c.readConnects(r.ctx, true)
	for range 2 {
		if _, err := r.c.History().RecordEvent(context.Background(), "connector.failed", "warn", "main/orders-source", 0, map[string]any{"connector": "orders-source"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, d := r.connectorOf("orders-source"); d.Failures7d != 2 {
		t.Errorf("failures_7d: %d", d.Failures7d)
	}
}
