package history

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/connect"
	"koncierge/internal/store"
)

const tgt = "demo/main/orders-sink"

func entry(id, ts int64, actor, action, target string) store.AuditEntry {
	return store.AuditEntry{ID: id, Ts: ts, Actor: actor, Action: action, Target: target}
}

func mv(task *int, from, to string) Move { return Move{Task: task, From: from, To: to} }

func ip(n int) *int { return &n }

// Each line of the table of the gestures explains what it says and nothing else.
func TestEachGestureExplainsItsChange(t *testing.T) {
	failedTask := After{State: connect.Running, Tasks: []TaskAfter{{ID: 0, State: connect.Running}, {ID: 1, State: connect.Failed}}}
	cases := []struct {
		name   string
		action string
		target string
		ch     Change
		by     string
	}{
		{"create", "action.connector.create", tgt, Change{Type: store.EvConnectorCreated}, ByKoncierge},
		{"delete", "action.connector.delete", tgt, Change{Type: store.EvConnectorDeleted}, ByKoncierge},
		{"config", "action.connector.config", tgt, Change{Type: store.EvConnectorConfigChange}, ByKoncierge},
		{"pause", "action.connector.pause", tgt, Change{Type: store.EvConnectorStateChanged, Moves: []Move{mv(nil, "RUNNING", "PAUSED")}}, ByKoncierge},
		{"pause is no resume", "action.connector.pause", tgt, Change{Type: store.EvConnectorStateChanged, Moves: []Move{mv(nil, "PAUSED", "RUNNING")}}, ByOutside},
		{"stop", "action.connector.stop", tgt, Change{Type: store.EvConnectorStateChanged, Moves: []Move{mv(nil, "RUNNING", "STOPPED")}}, ByKoncierge},
		{"resume", "action.connector.resume", tgt, Change{Type: store.EvConnectorStateChanged, Moves: []Move{mv(nil, "STOPPED", "RUNNING")}}, ByKoncierge},
		{"restart sees RESTARTING", "action.connector.restart", tgt, Change{Type: store.EvConnectorStateChanged, Moves: []Move{mv(nil, "RUNNING", "RESTARTING")}}, ByKoncierge},
		{"restart recovers", "action.connector.restart", tgt, Change{Type: store.EvConnectorRecovered}, ByKoncierge},
		{"task restart recovers its task", "action.task.restart", tgt + "/1", Change{Type: store.EvConnectorRecovered, Before: failedTask, Units: []int{1}}, ByKoncierge},
		{"task restart of another task", "action.task.restart", tgt + "/0", Change{Type: store.EvConnectorRecovered, Before: failedTask, Units: []int{1}}, ByNoneSeen},
		{"task restart moves its task", "action.task.restart", tgt + "/0", Change{Type: store.EvConnectorStateChanged, Moves: []Move{mv(ip(0), "RUNNING", "UNASSIGNED")}}, ByKoncierge},
		{"task restart of task 1, move of task 0", "action.task.restart", tgt + "/1", Change{Type: store.EvConnectorStateChanged, Moves: []Move{mv(ip(0), "RUNNING", "UNASSIGNED")}}, ByOutside},
		{"nothing for a failure", "action.connector.restart", tgt, Change{Type: store.EvConnectorFailed}, ByOutside},
		{"a gesture that failed explains nothing", "action.failed.connector.pause", tgt, Change{Type: store.EvConnectorStateChanged, Moves: []Move{mv(nil, "RUNNING", "PAUSED")}}, ByOutside},
		{"no gesture", "", tgt, Change{Type: store.EvConnectorConfigChange}, ByOutside},
		{"no gesture, running again", "", tgt, Change{Type: store.EvConnectorRecovered}, ByNoneSeen},
	}
	for _, c := range cases {
		var entries []store.AuditEntry
		if c.action != "" {
			entries = []store.AuditEntry{entry(7, 1_000_000, "anne", c.action, c.target)}
		}
		got := Attribute(c.ch, tgt, entries, nil, 990_000, 1_010_000)
		if got.By != c.by || (c.by == ByKoncierge && (got.Actor != "anne" || got.AuditID != 7)) {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

// The window is the one of the readings, in the clock of the store; the closest gesture wins.
func TestTheWindowOfAGestureAndTheClosestOne(t *testing.T) {
	ch := Change{Type: store.EvConnectorConfigChange}
	old := entry(1, 900_000, "bob", "action.connector.config", tgt)
	near := entry(2, 1_005_000, "anne", "action.connector.config", tgt)
	mid := entry(3, 1_000_000, "carl", "action.connector.config", tgt)
	if got := Attribute(ch, tgt, []store.AuditEntry{old, mid, near}, nil, 990_000, 1_010_000); got.Actor != "anne" {
		t.Errorf("the closest: %+v", got)
	}
	if got := Attribute(ch, tgt, []store.AuditEntry{old}, nil, 990_000, 1_010_000); got.By != ByOutside {
		t.Errorf("a gesture long before the readings: %+v", got)
	}
	// One minute of slack before the reading before: a gesture made as it began.
	if got := Attribute(ch, tgt, []store.AuditEntry{entry(4, 935_000, "dana", "action.connector.config", tgt)}, nil, 990_000, 1_010_000); got.Actor != "dana" {
		t.Errorf("the slack: %+v", got)
	}
	if got := Attribute(ch, tgt, []store.AuditEntry{entry(5, 1_020_000, "eve", "action.connector.config", tgt)}, nil, 990_000, 1_010_000); got.By != ByOutside {
		t.Errorf("a gesture after the reading: %+v", got)
	}
}

type trail struct {
	list []store.AuditEntry
	err  error
}

// AuditsOnTarget is the store's: the entries of the window on exactly the target or on one of its tasks, newest first.
func (a trail) AuditsOnTarget(_ context.Context, target string, from, to int64, limit int) ([]store.AuditEntry, error) {
	if a.err != nil {
		return nil, a.err
	}
	var out []store.AuditEntry
	for i := len(a.list) - 1; i >= 0; i-- {
		e := a.list[i]
		if e.Ts >= from && e.Ts <= to && (e.Target == target || strings.HasPrefix(e.Target, target+"/")) {
			out = append(out, e)
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// orders-sink is a prefix of orders-sink-v2, and the audit trail that cannot be read says nothing.
func TestAConnectorIsNotTakenForOneWhoseNameStartsLikeIt(t *testing.T) {
	a := trail{list: []store.AuditEntry{
		entry(1, 1_000_000, "anne", "action.connector.config", "demo/main/orders-sink-v2"),
		entry(2, 1_000_000, "bob", "action.connector.config", tgt),
		entry(3, 1_000_000, "carl", "action.task.restart", tgt+"/0"),
	}}
	got, err := Gestures(context.Background(), a, tgt, 0, 2_000_000)
	if err != nil || len(got) != 2 || got[0].ID != 3 || got[1].ID != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	bad := trail{err: errors.New("disk")}
	_, err = Gestures(context.Background(), bad, tgt, 0, 2_000_000)
	if got := Attribute(Change{Type: store.EvConnectorConfigChange}, tgt, nil, err, 0, 2_000_000); got.By != ByUnknown {
		t.Errorf("an audit trail that cannot be read: %+v", got)
	}
	// A cluster whose clock is not the one of the store (a replay): the readings are matched on the clock of the store alone.
	rd := Reading{Connect: "main", Lo: 5, Hi: 35, Wall: 1_010_000}
	_, ch := Compare(first(conn("orders-sink", connect.Running, connect.Running)), &connect.Connector{Name: "orders-sink", State: connect.Paused, Tasks: []connect.Task{{ID: 0, State: connect.Paused}}, Worker: "w1:8083", TypesKnown: true, Config: map[string]string{"tasks.max": "2"}}, rd)
	if len(ch) != 1 {
		t.Fatalf("%+v", ch)
	}
	pause := []store.AuditEntry{entry(9, 1_005_000, "anne", "action.connector.pause", tgt)}
	if got := Attribute(ch[0], tgt, pause, nil, 990_000, rd.Wall); got.By != ByKoncierge || got.AuditID != 9 {
		t.Errorf("a replayed cluster: %+v", got)
	}
}

// Anne pauses at 10:00:00, Bob changes the configuration at 10:00:05: the pause is Anne's, whatever is closer to the reading.
func TestAGestureOfStatePrimesOverTheConfiguration(t *testing.T) {
	pause := Change{Type: store.EvConnectorStateChanged, Moves: []Move{mv(nil, "RUNNING", "PAUSED")}}
	entries := []store.AuditEntry{
		entry(1, 1_000_000, "anne", "action.connector.pause", tgt),
		entry(2, 1_005_000, "bob", "action.connector.config", tgt),
	}
	if got := Attribute(pause, tgt, entries, nil, 990_000, 1_010_000); got.Actor != "anne" || got.AuditID != 1 {
		t.Errorf("the pause: %+v", got)
	}
	// With no gesture of state, the configuration is what restarts the tasks that follow.
	moved := Change{Type: store.EvConnectorStateChanged, Moves: []Move{mv(ip(0), "RUNNING", "UNASSIGNED")}}
	if got := Attribute(moved, tgt, entries, nil, 990_000, 1_010_000); got.Actor != "bob" {
		t.Errorf("the tasks that restart after a configuration: %+v", got)
	}
	// The configuration alone explains its own change, whoever paused.
	if got := Attribute(Change{Type: store.EvConnectorConfigChange}, tgt, entries, nil, 990_000, 1_010_000); got.Actor != "bob" {
		t.Errorf("the change of configuration: %+v", got)
	}
}

// A write whose answer was lost is a possible gesture: it explains as the gesture it was, says so, and is never "outside".
func TestAWriteWhoseAnswerWasLostIsNeverOutside(t *testing.T) {
	lost := entry(3, 1_000_000, "anne", "action.failed.connector.pause", tgt)
	lost.Details = []byte(`{"state":"unknown","error":"no answer"}`)
	refused := entry(4, 1_000_000, "anne", "action.failed.connector.pause", tgt)
	refused.Details = []byte(`{"state":"failed"}`)
	pause := Change{Type: store.EvConnectorStateChanged, Moves: []Move{mv(nil, "RUNNING", "PAUSED")}}
	got := Attribute(pause, tgt, []store.AuditEntry{lost}, nil, 990_000, 1_010_000)
	if got.By != ByKonciergeUnsure || got.Actor != "anne" || got.AuditID != 3 {
		t.Errorf("the lost answer: %+v", got)
	}
	if got := Attribute(pause, tgt, []store.AuditEntry{refused}, nil, 990_000, 1_010_000); got.By != ByOutside {
		t.Errorf("a refused gesture: %+v", got)
	}
	// A gesture that is known to have been made is preferred to one that may have been.
	done := entry(5, 995_000, "bob", "action.connector.pause", tgt)
	if got := Attribute(pause, tgt, []store.AuditEntry{lost, done}, nil, 990_000, 1_010_000); got.By != ByKoncierge || got.Actor != "bob" {
		t.Errorf("a known gesture and a lost answer: %+v", got)
	}
	// It matches by kind: a lost pause is no explanation of a change of configuration.
	if got := Attribute(Change{Type: store.EvConnectorConfigChange}, tgt, []store.AuditEntry{lost}, nil, 990_000, 1_010_000); got.By != ByOutside {
		t.Errorf("another kind: %+v", got)
	}
	d := map[string]any{}
	Author{By: ByKonciergeUnsure, Actor: "anne", AuditID: 3}.Put(d)
	if d["actor"] != "anne" || d["audit_id"] != int64(3) || d["by"] != ByKonciergeUnsure {
		t.Errorf("%v", d)
	}
}

// The audit trail is read in the window only, on the exact target: another connector whose name starts alike does not use the
// quota, and a window that holds more than the quota is said.
func TestTheAuditTrailIsReadInTheWindowOnTheExactTarget(t *testing.T) {
	var list []store.AuditEntry
	for i := range auditScanned + 5 {
		list = append(list, entry(int64(100+i), 1_000_000, "bob", "action.connector.config", tgt+"-v2"))
	}
	list = append(list, entry(1, 1_000_000, "anne", "action.connector.config", tgt), entry(2, 100, "old", "action.connector.config", tgt))
	got, err := Gestures(context.Background(), trail{list: list}, tgt, 900_000, 1_100_000)
	if err != nil || len(got) != 1 || got[0].ID != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	var many []store.AuditEntry
	for i := range auditScanned + 1 {
		many = append(many, entry(int64(i+1), 1_000_000, "anne", "action.task.restart", tgt+"/0"))
	}
	got, err = Gestures(context.Background(), trail{list: many}, tgt, 900_000, 1_100_000)
	if !errors.Is(err, ErrAuditQuota) || len(got) != auditScanned {
		t.Errorf("the quota: %d %v", len(got), err)
	}
	if a := Attribute(Change{Type: store.EvConnectorConfigChange}, tgt, got, err, 990_000, 1_010_000); a.By != ByUnknown {
		t.Errorf("a window cut short says nothing: %+v", a)
	}
}

// A restart of the connector restarts the tasks that its entry names; the instance alone ("tasks": []) leaves them as they were; an
// entry that says nothing is taken to have restarted all; a task restart is its task's; one that failed restarted nothing, but a lost
// answer may have.
func TestWhatARestartRestarted(t *testing.T) {
	all := entry(1, 1, "anne", "action.connector.restart", tgt)
	all.Details = []byte(`{"after":{"tasks":[{"id":0},{"id":1}]}}`)
	alone := entry(2, 1, "anne", "action.connector.restart", tgt)
	alone.Details = []byte(`{"after":{"tasks":[]}}`)
	silent := entry(3, 1, "anne", "action.connector.restart", tgt)
	task := entry(4, 1, "anne", "action.task.restart", tgt+"/1")
	refused := entry(5, 1, "anne", "action.failed.connector.restart", tgt)
	refused.Details = []byte(`{"state":"failed"}`)
	lost := entry(6, 1, "anne", "action.failed.task.restart", tgt+"/0")
	lost.Details = []byte(`{"state":"unknown"}`)
	units := []int{SelfUnit, 0, 1}
	for _, c := range []struct {
		name string
		e    store.AuditEntry
		want []int
	}{{"all", all, []int{SelfUnit, 0, 1}}, {"instance alone", alone, []int{SelfUnit}}, {"silent", silent, []int{SelfUnit, 0, 1}}, {"a task", task, []int{1}},
		{"refused", refused, nil}, {"lost answer", lost, []int{0}}} {
		if got := restartedBy(c.e, tgt, units); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
