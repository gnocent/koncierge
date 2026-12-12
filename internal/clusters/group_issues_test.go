package clusters

import (
	"testing"
	"time"

	"koncierge/internal/diag"
)

// A group is told unbalanced after thirty minutes without a break: 29 minutes say nothing, 31 do, a balanced reading starts the
// count anew, and a member without partition counts as the unbalance (cause idle).
func TestUnbalancedIsToldAfterThirtyMinutesWithoutABreak(t *testing.T) {
	var w unbalancedWatch
	x := 2.0
	bad := map[string]diag.Balance{"g": {State: diag.BalanceUnbalanced, Cause: diag.CauseAssignment, WorstX: &x}, "ok": {State: diag.BalanceBalanced}}
	min := time.Minute.Milliseconds()
	if got := w.observe(0, bad, nil); len(got) != 0 {
		t.Fatalf("at once: %+v", got)
	}
	if got := w.observe(29*min, bad, nil); len(got) != 0 {
		t.Fatalf("29 min: %+v", got)
	}
	got := w.observe(31*min, bad, nil)
	if len(got) != 1 || got[0].Name != "g" || got[0].Since != 0 || got[0].Cause != diag.CauseAssignment {
		t.Fatalf("31 min: %+v", got)
	}
	w.observe(32*min, map[string]diag.Balance{"g": {State: diag.BalanceBalanced}}, nil)
	if got := w.observe(33*min, bad, nil); len(got) != 0 {
		t.Fatalf("after a balanced reading: %+v", got)
	}
	idle := map[string]diag.Balance{"g": {State: diag.BalanceIdle}}
	w.observe(34*min, idle, nil)
	if got := w.observe(65*min, idle, nil); len(got) != 1 || got[0].Cause != "idle" || got[0].Since != 33*min {
		t.Fatalf("idle: %+v", got)
	}
}

// A group not read by the reading (a coordinator did not answer) keeps its unbalanced-since instead of closing.
func TestUnbalancedKeepsAGroupTheReadingCouldNotRead(t *testing.T) {
	var w unbalancedWatch
	x := 2.0
	bad := map[string]diag.Balance{"g": {State: diag.BalanceUnbalanced, Cause: diag.CauseAssignment, WorstX: &x}}
	min := time.Minute.Milliseconds()
	unread := func(string) bool { return true }
	w.observe(0, bad, nil)
	w.observe(20*min, map[string]diag.Balance{"g": {State: diag.BalanceBalanced}}, unread) // incomplete: says nothing
	w.observe(25*min, map[string]diag.Balance{}, unread)                                   // gone from the reading
	got := w.observe(31*min, bad, nil)
	if len(got) != 1 || got[0].Since != 0 {
		t.Fatalf("kept: %+v", got)
	}
}
