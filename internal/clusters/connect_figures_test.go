package clusters

import (
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/connect"
	connectfake "koncierge/internal/connect/fake"
	connecthistory "koncierge/internal/connect/history"
	"koncierge/internal/source"
)

// Failed at the first reading, healed since and failed again: the first reading says nothing of this failure.
func TestAHealedUnitIsNotFailedSinceTheFirstReading(t *testing.T) {
	failed := connecthistory.After{State: connect.Running, Tasks: []connecthistory.TaskAfter{{ID: 0, State: connect.Failed}}}
	healed := connecthistory.After{State: connect.Running, Tasks: []connecthistory.TaskAfter{{ID: 0, State: connect.Running}}}
	row, err := connecthistory.Prior{Name: "a", FirstMs: 10, First: failed, After: healed}.Row("main")
	if err != nil {
		t.Fatal(err)
	}
	it := connectorItem{}
	it.sayFailedSince(row, connect.Connector{State: connect.Running, Tasks: []connect.Task{{ID: 0, State: connect.Failed}}})
	if it.FailedSince != 0 {
		t.Errorf("%+v", it)
	}
}

// Two sinks of one consumer group have one lag, and a group whose commits were not read has none.
func TestTotalsCountAGroupOnce(t *testing.T) {
	lag := int64(5)
	var tot connectTotals
	for _, name := range []string{"a", "b"} {
		tot.add(connectorItem{Name: name, Type: connect.Sink, Group: "shared", Lag: &lag})
	}
	if tot.Lag == nil || *tot.Lag != 5 || tot.LagUnread != 0 {
		t.Errorf("%+v %v", tot, *tot.Lag)
	}
	snap := &collector.Snapshot{
		Topology: &source.Topology{Groups: []source.Group{{Name: "connect-a"}}},
		Offsets:  &source.OffsetsSample{GroupErrors: map[string]string{"connect-a": "GROUP_AUTHORIZATION_FAILED"}},
	}
	if got := sinkLagOf(connectorItem{Group: "connect-a"}, snap, nil); got != nil {
		t.Errorf("not read: %d", *got)
	}
}

// The days followed stop where the events are no longer kept.
func TestRecurrenceStartsNoEarlierThanTheEventsKept(t *testing.T) {
	r := connectOn(t, connectfake.Demo())
	r.c.readConnects(r.ctx, true)
	r.clk.Advance(r.c.Cfg.Retention.EventsKept() + 24*time.Hour)
	var out recurrenceOut
	want := r.clk.Now().Add(-r.c.Cfg.Retention.EventsKept()).UnixMilli()
	if status := r.get("/api/v1/clusters/demo/connect/main/orders-source/recurrence", &out); status != 200 || out.JournalFrom != want {
		t.Errorf("%d: journal from %d, want %d", status, out.JournalFrom, want)
	}
}
