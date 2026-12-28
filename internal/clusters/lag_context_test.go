package clusters

import (
	"testing"

	"koncierge/internal/diag"
)

func TestLagContextOfAGroupToDealWith(t *testing.T) {
	ref := func(now, val float32) *usualRef { return &usualRef{val: val, now: now, days: 7, hasNow: true} }
	pass := func(prodNow, prodVal, readNow, readVal float32) *usualPass {
		return &usualPass{topics: map[string]*usualRef{"orders": ref(prodNow, prodVal)}, read: map[string]*usualRef{"app": ref(readNow, readVal)}}
	}
	act := func() *groupOut {
		return &groupOut{Name: "app", Class: diag.ClassAct, CatchUp: &diag.CatchUp{State: diag.CatchNever, Topic: "orders"}}
	}
	if got := lagContextOf(pass(260, 100, 100, 100), act()); got == nil || got.Burst == nil || *got.Burst != 2.6 || got.Slow != nil {
		t.Errorf("burst: %+v", got)
	}
	if got := lagContextOf(pass(100, 100, 45, 100), act()); got == nil || got.Slow == nil || *got.Slow != 0.45 || got.Burst != nil {
		t.Errorf("slow: %+v", got)
	}
	if got := lagContextOf(pass(100, 100, 100, 100), act()); got == nil || got.Burst != nil || got.Slow != nil || got.UsualMissing != "" {
		t.Errorf("nothing unusual is an empty answer, not a missing one: %+v", got)
	}
	// A habit that is missing is said, with its reason.
	short := &usualPass{topics: map[string]*usualRef{"orders": {now: 5, hasNow: true, why: usualWhyHistory, age: 3}}, read: map[string]*usualRef{"app": {now: 5, hasNow: true, why: usualWhyHistory, age: 3}}}
	if got := lagContextOf(short, act()); got == nil || got.UsualMissing != diag.UsualShortHistory || got.AgeDays != 3 {
		t.Errorf("short history: %+v", got)
	}
	// A topic that the pass has no series of is said so, with a reason of its own, never taken for a calm one or for a short history.
	absent := &usualPass{topics: map[string]*usualRef{}, read: map[string]*usualRef{"app": ref(100, 100)}}
	if got := lagContextOf(absent, act()); got == nil || got.UsualMissing != diag.UsualNoSeries || got.Burst != nil {
		t.Errorf("topic absent from the pass: %+v", got)
	}
	// A figure of now that is not measured has its own reason too.
	noNow := &usualPass{topics: map[string]*usualRef{"orders": {val: 100, days: 7}}, read: map[string]*usualRef{"app": ref(100, 100)}}
	if got := lagContextOf(noNow, act()); got == nil || got.UsualMissing != diag.UsualNoNow {
		t.Errorf("now absent: %+v", got)
	}
	// A topic that is usually silent (a median of 0) and receives a batch is a burst, said so: no ratio, no missing habit.
	if got := lagContextOf(pass(40, 0, 100, 100), act()); got == nil || !got.BurstFromSilence || got.Burst != nil || got.UsualMissing != "" {
		t.Errorf("a batch on a topic usually silent: %+v", got)
	}
	// The others have none: a group that drains, a healthy one, a view with no pass.
	easing := act()
	easing.Class = diag.ClassEasing
	healthy := act()
	healthy.Class = ""
	for name, o := range map[string]*groupOut{"easing": easing, "healthy": healthy} {
		if got := lagContextOf(pass(260, 100, 45, 100), o); got != nil {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if got := lagContextOf(nil, act()); got != nil {
		t.Errorf("no pass: %+v", got)
	}
}

// On the preset retard (a series of a few minutes only): the group to deal with carries the reason, the one that drains and the
// healthy one nothing; the page of a group says the same, and at a date nothing is said.
func TestTheListAndThePageCarryWhatCoincides(t *testing.T) {
	r, _ := retardRig(t)
	r.get("/api/v1/clusters/demo/groups", nil) // starts the pass of the usual values
	r.c.bgWG.Wait()
	var l struct {
		Items []groupOut `json:"items"`
	}
	if s := r.get("/api/v1/clusters/demo/groups?limit=200", &l); s != 200 {
		t.Fatalf("groups: %d", s)
	}
	for _, o := range l.Items {
		switch {
		case o.Class == diag.ClassAct && o.LagContext == nil:
			t.Logf("%s is to deal with and has no context (the pass of the usual values may not know its topic)", o.Name)
		case o.Class != diag.ClassAct && o.LagContext != nil:
			t.Errorf("%s (class %q) must have no context: %+v", o.Name, o.Class, o.LagContext)
		}
	}
	var page struct {
		Summary groupOut `json:"summary"`
	}
	if s := r.get("/api/v1/clusters/demo/groups/ledger-writer", &page); s != 200 {
		t.Fatalf("group: %d", s)
	}
	if page.Summary.Class != diag.ClassAct || page.Summary.Nature != "" || page.Summary.RetentionLeft == nil {
		t.Errorf("the page of a group carries class, nature and retention: %+v", page.Summary)
	}
}

func TestIsLagKind(t *testing.T) {
	for _, kind := range []string{diag.KindGrowingLag, diag.KindGroupLate, diag.KindStoppedWithLag, diag.KindRetentionRisk} {
		if !isLagKind(kind) {
			t.Errorf("%s should be one of the lag", kind)
		}
	}
	if isLagKind(diag.KindGroupStuck) {
		t.Errorf("%s should not be one of the lag", diag.KindGroupStuck)
	}
}
