package chronicle

import "testing"

func TestSplitBeforeThreeStepsAndWhatWasSeenAfter(t *testing.T) {
	o := Object{Kind: KindTopic, Name: "orders"}
	g := Object{Kind: KindGroup, Name: "billing"}
	const at, back = 1000, 300
	in := []Item{
		{Source: "event", Type: "a", Ts: 999, Object: o, Relation: RelSelf},
		{Source: "event", Type: "b", Ts: 700, Object: g, Relation: RelReadBy},
		{Source: "event", Type: "c", Ts: 699, Object: o, Relation: RelSelf},             // before the window
		{Source: "event", Type: "d", Ts: 1000, Object: o, Relation: RelSelf},            // at the alert: not before it
		{Source: "event", Type: "e", TsLo: 950, Ts: 1052, Object: o, Relation: RelSelf}, // began before, seen after
		{Source: "event", Type: "q", Ts: 800, Object: Object{Kind: KindCluster}, Relation: RelCluster, Count: 3},
		{Source: "event", Type: "q", Ts: 900, Object: Object{Kind: KindCluster}, Relation: RelCluster},
	}
	b := SplitBefore(in, at, back)
	if len(b.Self) != 1 || b.Self[0].Type != "a" || len(b.Near) != 1 || b.Near[0].Type != "b" {
		t.Errorf("steps: self %+v near %+v", b.Self, b.Near)
	}
	if len(b.Late) != 1 || b.Late[0].Type != "e" || b.Late[0].TsLo != 950 {
		t.Errorf("seen after: %+v", b.Late)
	}
	if b.Elsewhere["q"] != 4 || len(b.Elsewhere) != 1 {
		t.Errorf("elsewhere: %v", b.Elsewhere)
	}
}

// Review 2: an annotation that spans the alert stands on its object, it is not "seen after" (Late is for the changes read late).
func TestSplitBeforeAnAnnotationAcrossTheAlertIsOnItsObject(t *testing.T) {
	o := Object{Kind: KindTopic, Name: "orders"}
	in := []Item{{Source: "annotation", Type: "note", TsLo: 800, Ts: 1500, Object: o, Relation: RelSelf}}
	b := SplitBefore(in, 1000, 300)
	if len(b.Late) != 0 || len(b.Self) != 1 {
		t.Errorf("self %+v late %+v", b.Self, b.Late)
	}
}

// Review 2: a hole belongs to no step, it is told on its own, and it counts when it meets the window.
func TestSplitBeforeAHoleIsNeitherOnTheObjectNorNextToIt(t *testing.T) {
	cl := Object{Kind: KindCluster}
	in := []Item{
		{Source: "event", Type: "collection_gap", TsLo: 900, Ts: 1100, Object: cl, Relation: RelGap},
		{Source: "event", Type: "collection_gap", TsLo: 100, Ts: 200, Object: cl, Relation: RelGap}, // long before
	}
	b := SplitBefore(in, 1000, 300)
	if len(b.Gaps) != 1 || len(b.Near) != 0 || len(b.Self) != 0 || len(b.Late) != 0 {
		t.Errorf("gaps %+v near %+v late %+v", b.Gaps, b.Near, b.Late)
	}
}
