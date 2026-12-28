package history

import (
	"fmt"
	"strings"
	"testing"

	"koncierge/internal/connect"
	"koncierge/internal/store"
)

func conn(name, state string, tasks ...string) connect.Connector {
	cn := connect.Connector{Name: name, Type: connect.Sink, Class: "x.Sink", State: state, Worker: "w1:8083", TypesKnown: true, Config: map[string]string{"tasks.max": "2"}}
	for i, s := range tasks {
		t := connect.Task{ID: i, State: s, Worker: "w1:8083"}
		if s == connect.Failed {
			t.Trace = "org.apache.kafka.connect.errors.ConnectException: boom\n\tat x(Y.java:1)\nCaused by: java.io.IOException: disk"
		}
		cn.Tasks = append(cn.Tasks, t)
	}
	return cn
}

func rd(hi int64) Reading {
	return Reading{Connect: "main", Lo: hi - 30_000, Hi: hi, Wall: hi, Day: "2026-11-02"}
}

// first reads a connector at the very first reading of the cluster.
func first(cn connect.Connector) *Prior {
	r := rd(1000)
	r.First = true
	p, ch := Compare(nil, &cn, r)
	if len(ch) != 0 {
		panic("the first reading wrote events")
	}
	return p
}

func types(ch []Change) string {
	var s []string
	for _, c := range ch {
		s = append(s, c.Type)
	}
	return strings.Join(s, ",")
}

func TestNothingChangesNothingIsWritten(t *testing.T) {
	cn := conn("a", connect.Running, connect.Running, connect.Running)
	p := first(cn)
	next, ch := Compare(p, &cn, rd(31_000))
	if len(ch) != 0 || next.AtMs != 31_000 || next.FirstMs != 1000 || next.Created {
		t.Errorf("%s %+v", types(ch), next)
	}
}

// A connector that is not in the first reading and is in the second was created; one that goes was deleted, with the
// last state known.
func TestACreationAndADeletionAreSeen(t *testing.T) {
	cn := conn("a", connect.Running, connect.Running)
	p, ch := Compare(nil, &cn, rd(31_000))
	if types(ch) != store.EvConnectorCreated || !p.Created || p.FirstMs != 31_000 {
		t.Fatalf("%s %+v", types(ch), p)
	}
	if ch[0].Details["type"] != connect.Sink || ch[0].Details["class"] != "x.Sink" || ch[0].After.State != connect.Running {
		t.Errorf("%+v", ch[0].Details)
	}
	_, ch = Compare(p, nil, rd(61_000))
	if types(ch) != store.EvConnectorDeleted || ch[0].Details["first_ms"] != int64(31_000) || ch[0].Details["group"] != "connect-a" || ch[0].After.State != connect.Running {
		t.Errorf("%s %+v", types(ch), ch)
	}
}

// A failure and a change of worker in one reading are two events with the same after.
func TestAFailureAndAWorkerThatMovedAreTwoEventsWithOneAfter(t *testing.T) {
	was := conn("a", connect.Running, connect.Running, connect.Running)
	p := first(was)
	now := conn("a", connect.Running, connect.Running, connect.Failed)
	now.Worker = "w2:8083"
	_, ch := Compare(p, &now, rd(31_000))
	if types(ch) != "connector.state_changed,connector.failed" {
		t.Fatalf("%s", types(ch))
	}
	if fmt.Sprint(ch[0].After) != fmt.Sprint(ch[1].After) || len(ch[1].After.Tasks) != 2 || ch[1].After.Tasks[1].State != connect.Failed {
		t.Errorf("the afters differ: %+v %+v", ch[0].After, ch[1].After)
	}
	f := ch[1].Details
	if f["failed_tasks"] != 1 || !strings.HasPrefix(fmt.Sprint(f["trace"]), "org.apache.kafka.connect.errors.ConnectException: boom") || f["trace_full"] == "" {
		t.Errorf("the failure: %+v", f)
	}
	if mv := ch[0].Moves; len(mv) != 1 || mv[0].Task != nil || mv[0].WorkerFrom != "w1:8083" || mv[0].WorkerTo != "w2:8083" {
		t.Errorf("the move: %+v", mv)
	}
}

// A failure that follows the return to running by less than 30 minutes is a relapse, and the same trace is told.
func TestARelapseAndTheSameTrace(t *testing.T) {
	p := first(conn("a", connect.Running, connect.Running))
	bad := conn("a", connect.Running, connect.Failed)
	p, ch := Compare(p, &bad, rd(31_000))
	if _, has := ch[0].Details["same_trace"]; has || types(ch) != store.EvConnectorFailed {
		t.Fatalf("the first failure compares with nothing: %+v", ch[0].Details)
	}
	ok := conn("a", connect.Running, connect.Running)
	p, ch = Compare(p, &ok, rd(61_000))
	if types(ch) != store.EvConnectorRecovered || ch[0].Details["failed_for_ms"] != int64(30_000) || p.RecoveredMs != 61_000 {
		t.Fatalf("%s %+v", types(ch), ch[0].Details)
	}
	p, ch = Compare(p, &bad, rd(61_000+6*60_000))
	d := ch[0].Details
	if d["relapse_after_ms"] != int64(6*60_000) || d["same_trace"] != true {
		t.Errorf("the relapse: %+v", d)
	}
	other := bad
	other.Tasks = []connect.Task{{ID: 0, State: connect.Failed, Trace: "java.lang.OutOfMemoryError: heap"}}
	p, _ = Compare(p, &ok, rd(61_000+7*60_000))
	_, ch = Compare(p, &other, rd(61_000+50*60_000))
	if d := ch[0].Details; d["same_trace"] != false {
		t.Errorf("another trace: %+v", d)
	} else if _, late := d["relapse_after_ms"]; late {
		t.Errorf("a failure after 43 minutes is no relapse: %+v", d)
	}
}

// The 49th failure of a day keeps the start of its trace only, and the count starts again the day after.
func TestTheFullTraceIsBoundedByDay(t *testing.T) {
	ok := conn("a", connect.Running, connect.Running)
	bad := conn("a", connect.Running, connect.Failed)
	bad.Tasks[0].Trace = strings.Repeat("é", TraceMax) // 8 Kio
	p := first(ok)
	var ch []Change
	at := int64(31_000)
	for i := range TracesPerDay + 1 {
		p, ch = Compare(p, &bad, rd(at))
		if full, has := ch[0].Details["trace_full"]; has != (i < TracesPerDay) || (has && len(full.(string)) > TraceMax) {
			t.Fatalf("failure %d: full trace %v (%d bytes)", i+1, has, len(fmt.Sprint(full)))
		}
		p, _ = Compare(p, &ok, rd(at+30_000))
		at += 60_000
	}
	next := rd(at)
	next.Day = "2026-11-03"
	_, ch = Compare(p, &bad, next)
	if _, has := ch[0].Details["trace_full"]; !has {
		t.Error("the day after, the count did not start again")
	}
}

func TestAKeyMaskedOnOneSideIsNeitherComparedNorWritten(t *testing.T) {
	was := conn("a", connect.Running, connect.Running)
	was.Config = map[string]string{"batch.size": "10", "db.password": connect.Masked, "url": "jdbc:x://u:" + connect.Masked + "@h", "gone": "1", "token": "abc"}
	p := first(was)
	now := conn("a", connect.Running, connect.Running)
	now.Config = map[string]string{"batch.size": "20", "db.password": connect.Masked, "url": "jdbc:x://u:" + connect.Masked + "@other", "token": connect.Masked, "added": "yes"}
	_, ch := Compare(p, &now, rd(31_000))
	if types(ch) != store.EvConnectorConfigChange {
		t.Fatalf("%s", types(ch))
	}
	d := ch[0].Details
	list := d["changed"].([]keyChange)
	got := fmt.Sprint(list)
	if len(list) != 2 || list[0].Key != "batch.size" || list[0].Before != "10" || list[0].After != "20" || list[1].Key != "token" || !list[1].Masked {
		t.Errorf("changed: %s", got)
	}
	for _, leak := range []string{"abc", "other"} {
		if strings.Contains(fmt.Sprint(d), leak) {
			t.Errorf("%q written: %v", leak, d)
		}
	}
	if fmt.Sprint(d["added"]) != "[added]" || fmt.Sprint(d["removed"]) != "[gone]" {
		t.Errorf("added %v removed %v", d["added"], d["removed"])
	}
}

// A reading whose types are unknown compares nothing of the configuration and leaves the one kept as it was.
func TestAReadingWithUnknownTypesLeavesTheKeptConfiguration(t *testing.T) {
	was := conn("a", connect.Running, connect.Running)
	p := first(was)
	unknown := conn("a", connect.Running, connect.Running)
	unknown.TypesKnown = false
	unknown.Config = map[string]string{"azblob.account.key": "in the clear", "tasks.max": "9"}
	p2, ch := Compare(p, &unknown, rd(31_000))
	if len(ch) != 0 || fmt.Sprint(p2.Config) != fmt.Sprint(was.Config) {
		t.Errorf("%s %v", types(ch), p2.Config)
	}
	// A connector first seen with unknown types keeps no configuration, and its next known reading is no change.
	fresh, ch := Compare(nil, &unknown, rd(61_000))
	if fresh.ConfigKnown || fresh.Config != nil || len(ch) != 1 {
		t.Fatalf("%+v %s", fresh, types(ch))
	}
	known := conn("a", connect.Running, connect.Running)
	_, ch = Compare(fresh, &known, rd(91_000))
	if len(ch) != 0 {
		t.Errorf("a configuration that was never known changed: %s", types(ch))
	}
}

// The tasks and the states: a pause, a stop, a restart and a task that goes are state changes, and no failure is.
func TestTheMovesOfAConnector(t *testing.T) {
	p := first(conn("a", connect.Running, connect.Running, connect.Running))
	paused := conn("a", connect.Paused, connect.Paused)
	p, ch := Compare(p, &paused, rd(31_000))
	if types(ch) != store.EvConnectorStateChanged {
		t.Fatalf("%s", types(ch))
	}
	m := ch[0].Moves
	if len(m) != 3 || m[0].Task != nil || m[0].To != connect.Paused || *m[1].Task != 0 || *m[2].Task != 1 || m[2].To != "" {
		t.Errorf("%+v", m)
	}
	running := conn("a", "RESTARTING", connect.Paused, connect.Paused)
	_, ch = Compare(p, &running, rd(61_000))
	if len(ch) != 1 || ch[0].Moves[0].From != connect.Paused || ch[0].Moves[0].To != "RESTARTING" || len(ch[0].Moves) != 2 {
		t.Errorf("%+v", ch)
	}
}

func TestAThousandConnectorsAreAThousandChanges(t *testing.T) {
	n := 300
	var all []Change
	for i := range n {
		was := conn(fmt.Sprint("c", i), connect.Running, connect.Running)
		p := first(was)
		now := conn(fmt.Sprint("c", i), connect.Running, connect.Running)
		now.Worker = "w2:8083"
		_, ch := Compare(p, &now, rd(31_000))
		all = append(all, ch...)
	}
	if len(all) != n {
		t.Errorf("%d changes", len(all))
	}
}

// A task that fails while another is already failed is a failure of its own, and a task that runs again while another stays
// failed is a return to running of its own: Monday task 0, Tuesday task 1, then task 1 alone is restarted.
func TestEachTaskFailsAndRecoversOnItsOwn(t *testing.T) {
	const day = int64(86_400_000)
	p := first(conn("a", connect.Running, connect.Running, connect.Running))
	one := conn("a", connect.Running, connect.Failed, connect.Running)
	one.Tasks[0].Trace = "java.lang.OutOfMemoryError: heap"
	p, ch := Compare(p, &one, rd(day))
	if types(ch) != store.EvConnectorFailed || fmt.Sprint(ch[0].Details["tasks"]) != "[map[id:0 trace:java.lang.OutOfMemoryError: heap worker:w1:8083]]" {
		t.Fatalf("monday: %s %+v", types(ch), ch[0].Details)
	}
	both := conn("a", connect.Running, connect.Failed, connect.Failed)
	both.Tasks[0].Trace = "java.lang.OutOfMemoryError: heap"
	p, ch = Compare(p, &both, rd(2*day))
	if types(ch) != store.EvConnectorFailed || len(ch[0].Units) != 1 || ch[0].Units[0] != 1 || ch[0].Details["failed_tasks"] != 1 || ch[0].Details["same_trace"] != false {
		t.Fatalf("tuesday: %s %+v", types(ch), ch[0])
	}
	if !strings.HasPrefix(fmt.Sprint(ch[0].Details["trace"]), "org.apache.kafka.connect.errors.ConnectException") {
		t.Errorf("the trace of the new failure is the one of its task: %v", ch[0].Details["trace"])
	}
	// Task 1 alone runs again: its return is written, task 0 stays failed, and the time is the one of task 1's failure.
	back := conn("a", connect.Running, connect.Failed, connect.Running)
	back.Tasks[0].Trace = "java.lang.OutOfMemoryError: heap"
	p, ch = Compare(p, &back, rd(2*day+3_600_000))
	if types(ch) != store.EvConnectorRecovered || len(ch[0].Units) != 1 || ch[0].Units[0] != 1 || ch[0].Details["failed_for_ms"] != int64(3_600_000) {
		t.Fatalf("restart of task 1: %s %+v", types(ch), ch[0])
	}
	// Task 1 fails again within 30 minutes: a relapse of that task, and nothing is written while nothing changes.
	_, ch = Compare(p, &back, rd(2*day+3_660_000))
	if len(ch) != 0 {
		t.Fatalf("nothing changed: %s", types(ch))
	}
	p, ch = Compare(p, &both, rd(2*day+3_600_000+5*60_000))
	if types(ch) != store.EvConnectorFailed || ch[0].Details["relapse_after_ms"] != int64(5*60_000) {
		t.Errorf("the relapse of task 1: %s %+v", types(ch), ch[0].Details)
	}
	// Task 0 had not recovered: its next return is told with its own duration, not task 1's.
	ok := conn("a", connect.Running, connect.Running, connect.Running)
	_, ch = Compare(p, &ok, rd(3*day))
	if types(ch) != store.EvConnectorRecovered || len(ch[0].Units) != 2 || ch[0].Details["failed_for_ms"] != 2*day {
		t.Errorf("both run again: %s %+v", types(ch), ch[0].Details)
	}
}

// A task that failed within 30 minutes of another task's return to running is not a relapse of the connector: it is one failure.
func TestAFailureOfAnotherTaskIsNoRelapse(t *testing.T) {
	p := first(conn("a", connect.Running, connect.Running, connect.Running))
	bad := conn("a", connect.Running, connect.Failed, connect.Running)
	p, _ = Compare(p, &bad, rd(31_000))
	ok := conn("a", connect.Running, connect.Running, connect.Running)
	p, _ = Compare(p, &ok, rd(61_000))
	other := conn("a", connect.Running, connect.Running, connect.Failed)
	_, ch := Compare(p, &other, rd(91_000))
	if _, has := ch[0].Details["relapse_after_ms"]; has {
		t.Errorf("another task is no relapse: %+v", ch[0].Details)
	}
}

// A trace that is cut says so, with the size of the whole.
func TestACutTraceSaysItsSize(t *testing.T) {
	bad := conn("a", connect.Running, connect.Failed)
	bad.Tasks[0].Trace = strings.Repeat("x", TraceMax+777)
	_, ch := Compare(first(conn("a", connect.Running, connect.Running)), &bad, rd(31_000))
	d := ch[0].Details
	if len(d["trace_full"].(string)) != TraceMax || d["trace_size"] != TraceMax+777 {
		t.Errorf("%d bytes kept, size %v", len(d["trace_full"].(string)), d["trace_size"])
	}
	small := conn("a", connect.Running, connect.Failed)
	_, ch = Compare(first(conn("a", connect.Running, connect.Running)), &small, rd(31_000))
	if _, has := ch[0].Details["trace_size"]; has {
		t.Error("a trace that is whole says it was cut")
	}
}

// A failure found after a gap of 6 h dates only the reading that saw it: it is told as found after a gap, and the mark
// kept says so; after a normal interval it is not.
func TestAFailureFoundAfterAGapIsOnlyABound(t *testing.T) {
	was := conn("a", connect.Running, connect.Running, connect.Running)
	p := first(was)
	now := conn("a", connect.Running, connect.Running, connect.Failed)
	late := Reading{Connect: "main", Lo: 1000, Hi: 1000 + 6*3600_000, Wall: 1000 + 6*3600_000, Day: "2026-11-02"}
	next, ch := Compare(p, &now, late)
	if len(ch) != 1 || ch[0].Details["after_gap"] != true || !next.FailedGap[1] || next.FailedAt[1] != late.Hi {
		t.Fatalf("%+v %+v", ch, next)
	}
	p2 := first(was)
	next, ch = Compare(p2, &now, rd(31_000))
	if len(ch) != 1 || ch[0].Details["after_gap"] != nil || len(next.FailedGap) != 0 {
		t.Fatalf("%+v %+v", ch, next)
	}
}
