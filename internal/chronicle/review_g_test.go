package chronicle

import (
	"encoding/json"
	"testing"
)

func TestBuildSpanMarginsAreNotTheSameBeforeAndAfter(t *testing.T) {
	o := Object{Kind: KindTopic, Name: "orders"}
	agree := func(c, g Item) bool { return true }
	span := func(c Item) (int64, int64) { return c.TsLo - 200, c.Ts + 50 }
	in := []Item{
		{Source: "event", Type: "x", TsLo: 1000, Ts: 1100, Object: o, Ref: 1},
		{Source: "gesture", Ts: 850, Object: o, Ref: 7, Actor: "alice"}, // 150 before the interval: the clocks, tied
		{Source: "gesture", Ts: 1180, Object: o, Ref: 8, Actor: "bob"},  // 80 after: beyond the margin of after
	}
	out, _ := BuildSpan(in, span, agree)
	if len(out) != 2 {
		t.Fatalf("%+v", out)
	}
	for _, it := range out {
		if it.Source == "event" && (it.GestureID != 7 || it.Actor != "alice") {
			t.Errorf("tied to the gesture before: %+v", it)
		}
		if it.Source == "gesture" && it.Ref != 8 {
			t.Errorf("the gesture 7 has its line though it is tied: %+v", it)
		}
	}
}

func TestBuildNeverTiesAChangeMadeOutside(t *testing.T) {
	o := Object{Kind: KindTopic, Name: "orders"}
	in := []Item{
		{Source: "event", Type: "x", Ts: 5000, Object: o, Ref: 1, Details: json.RawMessage(`{"by":"outside"}`)},
		{Source: "gesture", Ts: 5000, Object: o, Ref: 9, Actor: "alice"},
	}
	out, _ := Build(in, 100, func(c, g Item) bool { return true })
	for _, it := range out {
		if it.GestureID != 0 {
			t.Errorf("a change made outside Koncierge is tied to its gesture: %+v", it)
		}
	}
	if len(out) != 2 {
		t.Errorf("the gesture keeps its own line: %+v", out)
	}
}

func TestACLOfAGroupByPrefix(t *testing.T) {
	g := Object{Kind: KindGroup, Name: "billing"}
	if !ACLAbout(g, []byte(`{"resource_type":"group","resource_name":"bill","pattern":"prefixed"}`)) {
		t.Error("a prefixed ACL covers the groups it prefixes")
	}
	if ACLAbout(g, []byte(`{"resource_type":"group","resource_name":"bill","pattern":"literal"}`)) {
		t.Error("a literal ACL covers its own name only")
	}
}
