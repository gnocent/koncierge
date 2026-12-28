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

// A group whose worst member sits around the threshold (1.42 to 1.52, 20 readings) is one state: it enters at the threshold and
// leaves only under 1.4, so the count of thirty minutes is not started anew by every reading that falls back to 1.46.
func TestUnbalancedDoesNotFlipAroundTheThreshold(t *testing.T) {
	var w unbalancedWatch
	min := time.Minute.Milliseconds()
	var due []diag.UnbalancedGroup
	for i := range 20 {
		x := 1.42 + 0.1*float64(i%2) // 1.42, 1.52, ...
		b := diag.Balance{State: diag.BalanceBalanced, WorstX: &x}
		if x >= 1.5 {
			b.State, b.Cause = diag.BalanceUnbalanced, diag.CauseAssignment
		}
		due = w.observe(int64(i)*2*min, map[string]diag.Balance{"g": b}, nil)
	}
	if len(due) != 1 || due[0].Since != 2*min*1 {
		t.Fatalf("one state over 38 minutes: %+v", due)
	}
	x := 1.3
	if got := w.observe(41*min, map[string]diag.Balance{"g": {State: diag.BalanceBalanced, WorstX: &x}}, nil); len(got) != 0 {
		t.Fatalf("under 1.4 it leaves: %+v", got)
	}
}
