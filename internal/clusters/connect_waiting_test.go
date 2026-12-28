package clusters

import (
	"testing"

	"koncierge/internal/connect"
	connecthistory "koncierge/internal/connect/history"
)

// A connector or a task that waits for a worker or restarts is counted apart; a stopped one is not.
func TestTotalsCountWhatWaits(t *testing.T) {
	var tot connectTotals
	for _, it := range []connectorItem{
		{Name: "lost", State: connect.Running, Health: healthOther, TaskStates: map[string]int{connect.Unassigned: 2, "RESTARTING": 1}},
		{Name: "again", State: connect.Running, Health: healthOther, TaskStates: map[string]int{"RESTARTING": 1}},
		{Name: "stopped", State: connect.Stopped, Health: healthOther},
	} {
		tot.add(it)
	}
	if tot.Unassigned != 1 || tot.Restarting != 1 || tot.TasksUnassigned != 2 || tot.TasksRestarting != 2 {
		t.Errorf("%+v", tot)
	}
}

// The oldest failure is named with its cause and its task.
func TestTotalsGiveTheCauseOfTheFailed(t *testing.T) {
	var tot connectTotals
	tot.add(connectorItem{Name: "a", Health: healthFailed, CauseText: "no bucket", TaskList: []connectItemTask{{ID: 0, State: connect.Running}, {ID: 3, State: connect.Failed}}})
	if f := tot.Failed; f == nil || f.CauseText != "no bucket" || f.Task == nil || *f.Task != 3 {
		t.Errorf("%+v", tot.Failed)
	}
}

// The age is the worst over the sinks, not that of the one with the most messages.
func TestTotalsKeepTheWorstAge(t *testing.T) {
	ms := func(n int64) *int64 { return &n }
	var tot connectTotals
	for _, age := range []*int64{ms(1000), ms(10_800_000), nil, ms(0)} {
		tot.addBehind(age)
	}
	if tot.BehindMs == nil || *tot.BehindMs != 10_800_000 {
		t.Errorf("%v", tot.BehindMs)
	}
}

// A stretch where the connector runs but a task waits is not one where it runs.
func TestWeekTellsAWaitingTask(t *testing.T) {
	got := weekSegments([]connectSegment{
		{From: 0, To: 1, Kind: "state", State: connect.Running, Tasks: []connecthistory.TaskAfter{{State: connect.Running}}},
		{From: 1, To: 2, Kind: "state", State: connect.Running, Tasks: []connecthistory.TaskAfter{{State: "RESTARTING"}, {State: connect.Unassigned}}},
		{From: 2, To: 3, Kind: "state", State: connect.Running, Tasks: []connecthistory.TaskAfter{{State: "RESTARTING"}}},
	})
	if len(got) != 3 || got[1].State != connect.Unassigned || got[2].State != "RESTARTING" {
		t.Errorf("%+v", got)
	}
}

// Unread messages of no known age are told with the sinks whose lag is not known.
func TestTotalsCountTheUndatedSinks(t *testing.T) {
	lag := func(n int64) *int64 { return &n }
	var tot connectTotals
	for _, it := range []connectorItem{
		{Name: "undated", Type: connect.Sink, Group: "g1", Lag: lag(50_000), Health: healthRunning},
		{Name: "twin", Type: connect.Sink, Group: "g1", Lag: lag(50_000), Health: healthRunning},
		{Name: "empty", Type: connect.Sink, Group: "g2", Lag: lag(0), Health: healthRunning},
	} {
		tot.add(it)
	}
	tot.addAge("g1", nil)
	tot.addAge("g2", nil)
	if tot.LagUnread != 2 {
		t.Errorf("unread: %d", tot.LagUnread)
	}
}

// A paused or stopped sink is not late; one that shares its group with a running sink still is.
func TestTotalsJudgeTheSinksThatRun(t *testing.T) {
	n, ms := int64(10), int64(7_200_000)
	var tot connectTotals
	for _, it := range []connectorItem{
		{Name: "paused", Type: connect.Sink, Group: "g1", Lag: &n, State: connect.Paused, Health: healthPaused},
		{Name: "stopped", Type: connect.Sink, Group: "g2", Lag: &n, State: connect.Stopped, Health: healthOther},
	} {
		tot.add(it)
	}
	tot.addAge("g1", &ms)
	tot.addAge("g2", nil)
	if tot.BehindMs != nil || tot.LagUnread != 0 || tot.late("g1") {
		t.Errorf("%v %d", tot.BehindMs, tot.LagUnread)
	}
	tot.add(connectorItem{Name: "running", Type: connect.Sink, Group: "g1", Lag: &n, State: connect.Running, Health: healthRunning})
	tot.addAge("g1", &ms)
	if tot.BehindMs == nil || *tot.BehindMs != ms || !tot.late("g1") {
		t.Errorf("%v", tot.BehindMs)
	}
}
