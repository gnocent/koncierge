package chronicle

import (
	"encoding/json"
	"testing"
)

func TestBuildTiesAGestureToItsChangeAndCutsAtTheBound(t *testing.T) {
	o := Object{Kind: KindTopic, Name: "orders"}
	other := Object{Kind: KindTopic, Name: "other"}
	agree := func(c, g Item) bool { return c.Type == "topic_config_changed" && g.Type == "action.topic.config" }
	in := []Item{
		{Source: "event", Type: "topic_config_changed", TsLo: 90, Ts: 120, Object: o, Ref: 1},
		{Source: "gesture", Type: "action.topic.config", Ts: 105, Object: other, Ref: 8, Actor: "bob"}, // another object
		{Source: "gesture", Type: "action.topic.config", Ts: 100, Object: o, Ref: 7, Actor: "alice"},
		{Source: "gesture", Type: "action.topic.delete", Ts: 110, Object: o, Ref: 9, Actor: "carol"},  // another kind
		{Source: "gesture", Type: "action.topic.config", Ts: 5000, Object: o, Ref: 10, Actor: "dave"}, // far away
		{Source: "annotation", Ts: 300, Object: o, Ref: 3},
	}
	out, partial := Build(in, 10, agree)
	if partial || len(out) != 5 {
		t.Fatalf("%d items partial=%v: %+v", len(out), partial, out)
	}
	var ev Item
	for _, it := range out {
		if it.Source == "event" {
			ev = it
		}
		if it.Source == "gesture" && it.Ref == 7 {
			t.Errorf("the gesture 7 has its own line though the change carries it")
		}
	}
	if ev.GestureID != 7 || ev.Actor != "alice" {
		t.Errorf("the change carries its gesture: %+v", ev)
	}
	if out[0].Ref != 10 || out[1].Ref != 3 {
		t.Errorf("newest first: %+v", out)
	}
	many := make([]Item, MaxItems+4)
	for i := range many {
		many[i] = Item{Source: "annotation", Ts: int64(i), Ref: int64(i)}
	}
	if got, cut := Build(many, 0, agree); len(got) != MaxItems || !cut || got[0].Ts != int64(MaxItems+3) {
		t.Errorf("cut: %d %v", len(got), cut)
	}
}

// Review 8: an empty chronicle is an empty array in JSON (the OpenAPI requires one), never null.
func TestBuildOfNothingIsAnEmptyList(t *testing.T) {
	out, _ := Build(nil, 0, func(c, g Item) bool { return true })
	b, _ := json.Marshal(out)
	if string(b) != "[]" {
		t.Errorf("got %s", b)
	}
}

// Reviews 6 and 21: a gesture goes to the change it is nearest to, not to the first in the list; a change that carries the
// audit_id of its gesture is tied to it, whatever the distance.
func TestBuildTiesTheNearestChangeAndTheOneThatNamesItsGesture(t *testing.T) {
	o := Object{Kind: KindTopic, Name: "orders"}
	agree := func(c, g Item) bool { return true }
	out, _ := Build([]Item{
		{Source: "event", Type: "x", Ts: 108, Object: o, Ref: 1}, // 8 away, first in the list
		{Source: "event", Type: "x", Ts: 100, Object: o, Ref: 2}, // 0 away
		{Source: "gesture", Type: "action.x", Ts: 100, Object: o, Ref: 7, Actor: "alice"},
	}, 10, agree)
	for _, it := range out {
		if it.Source == "event" && (it.Ref == 2) != (it.GestureID == 7) {
			t.Errorf("the nearest change takes the gesture: %+v", out)
		}
	}
	out, _ = Build([]Item{
		{Source: "event", Type: "x", Ts: 5000, Object: o, Ref: 3, Details: json.RawMessage(`{"audit_id":9}`)},
		{Source: "gesture", Type: "action.x", Ts: 100, Object: o, Ref: 9, Actor: "bob"},
	}, 10, agree)
	if len(out) != 1 || out[0].Actor != "bob" {
		t.Errorf("one line, tied by audit_id: %+v", out)
	}
}

func TestTheKeysOfGroupingsWithoutARefAreUniqueAndStable(t *testing.T) {
	o := Object{Kind: KindTopic, Name: "orders"}
	mk := func() []Item {
		return []Item{
			{Source: "event", Type: "replicas_changed", TsLo: 100, Ts: 200, Object: o, Count: 3},
			{Source: "event", Type: "replicas_changed", TsLo: 300, Ts: 400, Object: o, Count: 2},
			{Source: "event", Type: "group_rebalanced", TsLo: 100, Ts: 200, Object: Object{Kind: KindGroup, Name: "g"}},
			{Source: "event", Type: "group_rebalanced", TsLo: 100, Ts: 200, Object: Object{Kind: KindGroup, Name: "g"}}, // same bounds: the rank
			{Source: "event", Type: "topic_config_changed", Ts: 50, Object: o, Ref: 7, Week: "2026-W48"},
		}
	}
	a, b := mk(), mk()
	SetKeys(a)
	SetKeys(b)
	seen := map[string]bool{}
	for i, it := range a {
		if it.Key == "" || seen[it.Key] {
			t.Fatalf("key %d (%q) empty or duplicated: %+v", i, it.Key, a)
		}
		seen[it.Key] = true
		if it.Key != b[i].Key {
			t.Fatalf("key %d not stable: %q then %q", i, it.Key, b[i].Key)
		}
	}
	if a[4].Key != "event:2026-W48:7" {
		t.Fatalf("an event with an id keeps its key: %q", a[4].Key)
	}
}
