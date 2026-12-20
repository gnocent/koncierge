package collector

import (
	"reflect"
	"testing"
	"time"

	"koncierge/internal/sim"
	"koncierge/internal/source"
)

func epochOf(n int32) *int32 { return &n }

func heldParts(ps ...int32) map[string][]int32 { return map[string][]int32{"t": ps} }

func targetParts(ps ...int32) *map[string][]int32 { m := heldParts(ps...); return &m }

// watched takes one capture, at the date at (ms), of a group of the consumer protocol at the epoch 5.
func watched(w *rebalanceWatch, at int64, members ...source.Member) {
	w.observe(&source.Topology{At: at, Groups: []source.Group{{Name: "g", Type: "consumer", State: "Stable", Epoch: 5, Members: members}}})
}

func since(w *rebalanceWatch, id string) (int64, bool) {
	gw := w.groups["g"]
	ms, ok := gw.lagging[id]
	return ms, ok
}

// A member is behind when its epoch is under that of the group; what it awaits never counts. The date is that of the first capture that saw it so, and is cleared when it is not.
func TestLaggingMemberIsDatedByTheFirstCaptureAndForgottenWhenUpToDate(t *testing.T) {
	var w rebalanceWatch
	ok := source.Member{ID: "ok", MemberEpoch: epochOf(5), Assigned: heldParts(0), Target: targetParts(0)}
	fresh := source.Member{ID: "fresh", MemberEpoch: epochOf(5), Assigned: nil, Target: targetParts(1)} // arrived: awaits 1
	old := source.Member{ID: "old", MemberEpoch: epochOf(4), Assigned: heldParts(1, 2), Target: targetParts(2)}
	watched(&w, 1000, ok, fresh, old)
	watched(&w, 31_000, ok, fresh, old)
	if ms, is := since(&w, "old"); !is || ms != 1000 {
		t.Errorf("old: %d (%v), want since the first capture, 1000", ms, is)
	}
	for _, id := range []string{"ok", "fresh"} {
		if ms, is := since(&w, id); is {
			t.Errorf("%s is behind since %d, want up to date", id, ms)
		}
	}
	// It reaches the epoch: up to date, whatever it is reported to hold (the broker leaves out what it must give up).
	old.MemberEpoch = epochOf(5)
	watched(&w, 61_000, ok, fresh, old)
	if _, is := since(&w, "old"); is {
		t.Errorf("old at the epoch of the group but still dated")
	}
	// Behind again later, it is a new date.
	old.MemberEpoch = epochOf(4)
	watched(&w, 121_000, ok, fresh, old)
	if ms, is := since(&w, "old"); !is || ms != 121_000 {
		t.Errorf("old behind again: %d (%v), want 121000", ms, is)
	}
	// A member that leaves is forgotten.
	watched(&w, 151_000, ok, fresh)
	if _, is := since(&w, "old"); is {
		t.Errorf("old gone but still dated")
	}
}

// The other groups are not followed: classic and share groups have no epoch to be behind.
func TestLaggingIsNotFollowedForOtherGroups(t *testing.T) {
	var w rebalanceWatch
	m := source.Member{ID: "m", MemberEpoch: epochOf(1), Assigned: heldParts(0), Target: targetParts()}
	w.observe(&source.Topology{At: 1000, Groups: []source.Group{
		{Name: "classic", Type: "classic", State: "Stable", Members: []source.Member{m}},
		{Name: "shared", Type: "share", State: "Stable", Epoch: 3, Members: []source.Member{m}}}})
	for name, gw := range w.groups {
		if len(gw.lagging) != 0 {
			t.Errorf("%s: followed %v", name, gw.lagging)
		}
	}
}

// Through the collector: the accessor gives the members behind of the scene of the preset convergence, from the first
// capture after the arrival of the fourth member, and nothing for the group at rest; the member behind has one partition to
// give up, known because the collector saw the group stable first.
func TestLaggingSinceOfTheConvergenceScene(t *testing.T) {
	r := newRig(t)
	c, err := sim.New("convergence", r.clk)
	if err != nil {
		t.Fatal(err)
	}
	r.coll = New(r.cfg, c, r.hist, Options{Clock: r.clk})
	// The group starts stable: nobody is behind, until the fourth member arrives (5 minutes after the creation).
	r.capture()
	if got := r.coll.LaggingSince("orders-enrichment"); got != nil {
		t.Fatalf("stable group: %v", got)
	}
	r.clk.Advance(6 * time.Minute)
	t1 := r.capture()
	r.capture()
	got := r.coll.LaggingSince("orders-enrichment")
	if len(got) != 1 {
		t.Fatalf("members behind: %v, want one", got)
	}
	for _, at := range got {
		if at.UnixMilli() != t1 {
			t.Errorf("behind since %v, want %v", at, time.UnixMilli(t1))
		}
	}
	gu := r.coll.ToGiveUp("orders-enrichment")
	if len(gu) != 1 {
		t.Fatalf("to give up: %v, want the one member behind", gu)
	}
	for id, held := range gu {
		if _, behind := got[id]; !behind || len(held["orders"]) != 1 {
			t.Errorf("member %s gives up %v", id, held)
		}
	}
	if got := r.coll.LaggingSince("payments-ledger-sync"); got != nil {
		t.Errorf("group at rest: %v", got)
	}
	if got := r.coll.LaggingSince("nobody"); got != nil {
		t.Errorf("unknown group: %v", got)
	}
}

// A member is behind when its epoch is under that of the target assignment (the group epoch when the broker does not give
// it); a member that has left (-1, or -2 for a static one that keeps its place) is not.
func TestIsBehindJudgesOnTheEpochOfTheTarget(t *testing.T) {
	for name, c := range map[string]struct {
		epoch, assignment int32
		member            int32
		want              bool
	}{
		"target not computed again":  {epoch: 6, assignment: 5, member: 5, want: false},
		"target computed, behind":    {epoch: 6, assignment: 6, member: 5, want: true},
		"target computed, reached":   {epoch: 6, assignment: 6, member: 6, want: false},
		"assignment epoch not given": {epoch: 6, assignment: 0, member: 5, want: true},
		"member left":                {epoch: 6, assignment: 6, member: -1, want: false},
		"static member left":         {epoch: 6, assignment: 6, member: -2, want: false},
	} {
		g := &source.Group{Epoch: c.epoch, AssignmentEpoch: c.assignment}
		if got := isBehind(g, &source.Member{MemberEpoch: epochOf(c.member)}); got != c.want {
			t.Errorf("%s: behind %v, want %v", name, got, c.want)
		}
	}
	if isBehind(&source.Group{Epoch: 6}, &source.Member{}) {
		t.Error("a member with no epoch is behind")
	}
}

// A capture that does not describe the group (or does not list it) neither clears the dates nor lets them be judged.
func TestAnUndescribedCaptureKeepsTheDatesAndIsNotJudged(t *testing.T) {
	var w rebalanceWatch
	late := source.Member{ID: "late", MemberEpoch: epochOf(4), Assigned: heldParts(1)}
	watched(&w, 1000, late)
	for name, topo := range map[string]*source.Topology{
		"undescribed": {At: 31_000, Groups: []source.Group{{Name: "g", Type: "consumer", State: "Stable", Epoch: 5, Undescribed: true}}},
		"not listed":  {At: 31_000, GroupsIncomplete: true},
	} {
		w.observe(topo)
		if ms, is := since(&w, "late"); !is || ms != 1000 {
			t.Errorf("%s: %d (%v), want the date 1000 kept", name, ms, is)
		}
		if w.groups["g"].described {
			t.Errorf("%s: judged", name)
		}
		watched(&w, 61_000, late) // described again: the original date, judged
		if ms, is := since(&w, "late"); !is || ms != 1000 || !w.groups["g"].described {
			t.Errorf("%s then described: %d (%v) %v", name, ms, is, w.groups["g"].described)
		}
	}
}

// toGiveUp reads what the member id must give up in the watch of the group "g" (ok: it is known).
func toGiveUp(w *rebalanceWatch, id string) (map[string][]int32, bool) {
	list, ok := w.groups["g"].giveUp[id]
	return list, ok
}

// What a member behind must give up is the last assignment seen while it was up to date, less its target of the capture;
// unknown (not empty) when it was never seen up to date; kept through a capture that does not describe the group; and
// forgotten with the member.
func TestToGiveUpIsTheLastStableAssignmentLessTheTarget(t *testing.T) {
	member := func(epoch int32, held map[string][]int32, target *map[string][]int32) source.Member {
		return source.Member{ID: "m", MemberEpoch: epochOf(epoch), Assigned: held, Target: target}
	}
	two := map[string][]int32{"a": {3, 1}, "b": {7}}
	cases := []struct {
		name  string
		steps func(w *rebalanceWatch)
		want  map[string][]int32
		known bool
	}{
		{name: "stable then behind", steps: func(w *rebalanceWatch) {
			watched(w, 1000, member(5, two, &two))
			watched(w, 2000, member(4, heldParts(9), &map[string][]int32{"a": {1}, "b": {7}}))
		}, want: map[string][]int32{"a": {3}}, known: true},
		{name: "behind with nothing to give up", steps: func(w *rebalanceWatch) {
			watched(w, 1000, member(5, two, &two))
			watched(w, 2000, member(4, two, &two))
		}, want: map[string][]int32{}, known: true},
		{name: "first capture already behind", steps: func(w *rebalanceWatch) {
			watched(w, 1000, member(4, heldParts(1), targetParts(1)))
			watched(w, 2000, member(4, heldParts(1), targetParts(1)))
		}},
		{name: "target changes twice while behind", steps: func(w *rebalanceWatch) {
			watched(w, 1000, member(5, map[string][]int32{"t": {1, 2, 3}}, targetParts(1, 2, 3)))
			watched(w, 2000, member(4, heldParts(1), targetParts(1)))
			watched(w, 3000, member(4, heldParts(1), targetParts(1, 3)))
			watched(w, 4000, member(4, heldParts(1), targetParts(1, 2)))
		}, want: map[string][]int32{"t": {3}}, known: true},
		{name: "up to date again", steps: func(w *rebalanceWatch) {
			watched(w, 1000, member(5, two, &two))
			watched(w, 2000, member(4, heldParts(1), targetParts(1)))
			watched(w, 3000, member(5, heldParts(1), targetParts(1)))
		}},
		{name: "undescribed capture between", steps: func(w *rebalanceWatch) {
			watched(w, 1000, member(5, heldParts(1, 2), targetParts(1, 2)))
			w.observe(&source.Topology{At: 2000, Groups: []source.Group{{Name: "g", Type: "consumer", State: "Stable", Epoch: 5, Undescribed: true}}})
			watched(w, 3000, member(4, heldParts(1), targetParts(1)))
		}, want: map[string][]int32{"t": {2}}, known: true},
		{name: "member that left then came back behind", steps: func(w *rebalanceWatch) {
			watched(w, 1000, member(5, heldParts(1, 2), targetParts(1, 2)))
			watched(w, 2000) // gone: forgotten
			watched(w, 3000, member(4, heldParts(1), targetParts(1)))
		}},
	}
	for _, c := range cases {
		var w rebalanceWatch
		c.steps(&w)
		got, known := toGiveUp(&w, "m")
		if known != c.known || (known && !reflect.DeepEqual(got, c.want)) {
			t.Errorf("%s: %v (known %v), want %v (known %v)", c.name, got, known, c.want, c.known)
		}
	}
}

// The stable assignment is kept as the capture gave it, without a copy, and only for the members that are in the group.
func TestToGiveUpKeepsTheStableMapAndForgetsMembersThatLeft(t *testing.T) {
	var w rebalanceWatch
	held := heldParts(1, 2)
	watched(&w, 1000, source.Member{ID: "a", MemberEpoch: epochOf(5), Assigned: held, Target: targetParts(1, 2)},
		source.Member{ID: "b", MemberEpoch: epochOf(5), Assigned: heldParts(3), Target: targetParts(3)})
	gw := w.groups["g"]
	if reflect.ValueOf(gw.stable["a"]).Pointer() != reflect.ValueOf(held).Pointer() {
		t.Error("the stable assignment is a copy")
	}
	watched(&w, 2000, source.Member{ID: "a", MemberEpoch: epochOf(5), Assigned: held, Target: targetParts(1, 2)})
	if _, ok := gw.stable["b"]; ok {
		t.Error("a member that left is still kept")
	}
}
