package assistant

import (
	"encoding/json"
	"strings"
	"testing"
)

// group_detail gives, with a topic, what the screen of the crossing says: the verdict, what it ruled out, the partitions that stand still
// with the date from which, and the session timeout of the members; and for a group that does not read, that it has no verdict and why.
func TestGroupDetailGivesTheCrossingAndTheSessionTimeout(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: gestes\n    sim: gestes\n    actions: {enabled: true}\n    collect: {consumer_offsets: true}\n")
	b.collect(50)
	ans := b.run("group_detail", `{"cluster":"gestes","group":"billing-sink","topic":"orders"}`)
	cr, _ := ans["crossing"].(map[string]any)
	v, _ := cr["verdict"].(map[string]any)
	if v == nil || v["kind"] != "blocked" || v["partition"] != float64(19) || v["stalled_since"] == nil {
		t.Fatalf("crossing: %v", cr)
	}
	if still, _ := cr["partitions_standing_still"].([]any); len(still) != 1 || still[0].(map[string]any)["partition"] != float64(19) || still[0].(map[string]any)["stalled_since"] == nil {
		t.Errorf("standing still: %v", cr["partitions_standing_still"])
	}
	// What was ruled out is a field of its own on a topic where every partition moves.
	retry := b.run("group_detail", `{"cluster":"gestes","group":"billing-sink","topic":"orders.retry"}`)
	rv, _ := retry["crossing"].(map[string]any)["verdict"].(map[string]any)
	if out, _ := json.Marshal(rv["ruled_out"]); !strings.Contains(string(out), `"stalled"`) {
		t.Errorf("ruled out: %v", rv)
	}
	// The session timeout of the members, when the stream gives it.
	members, _ := ans["members"].([]any)
	if len(members) == 0 {
		t.Fatalf("members: %v", ans["members"])
	}

	// A group that is stopped: no verdict, and the reason.
	stopped := b.run("group_detail", `{"cluster":"gestes","group":"orders-archive","topic":"orders"}`)
	sv, _ := stopped["crossing"].(map[string]any)["verdict"].(map[string]any)
	if sv["kind"] != "unknown" || sv["reason"] != "stopped" || sv["ruled_out"] != nil {
		t.Errorf("stopped: %v", sv)
	}
	// Without a topic, no crossing.
	if plain := b.run("group_detail", `{"cluster":"gestes","group":"billing-sink"}`); plain["crossing"] != nil {
		t.Errorf("a crossing nobody asked for: %v", plain["crossing"])
	}
}

// The session timeout that each member declared is said in seconds, on the member (the stream gives it by member id).
func TestGroupDetailSaysTheSessionTimeoutOfTheMembers(t *testing.T) {
	bodies := map[string]any{"/clusters/c/groups/g": map[string]any{"at": t0.UnixMilli(),
		"group":            map[string]any{"members": []any{map[string]any{"id": "m-1", "client_id": "app-1", "client_host": "/10.0.0.1"}, map[string]any{"id": "m-2", "client_id": "app-2", "client_host": "/10.0.0.2"}}},
		"session_timeouts": map[string]any{"m-1": 45000},
	}}
	m := runFake(t, bodies, "group_detail", `{"cluster":"c","group":"g"}`)
	ms, _ := m["members"].([]any)
	if len(ms) != 2 || ms[0].(map[string]any)["session_timeout_s"] != 45.0 || ms[1].(map[string]any)["session_timeout_s"] != nil {
		t.Errorf("members: %v", ms)
	}
}

// Without a topic, group_detail already says the crossings that are blocked (the page of the group says them at its top), and the verdict
// is the one of the crossing: the same partition.
func TestGroupDetailGivesTheBlockedCrossingsWithoutATopic(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: gestes\n    sim: gestes\n    actions: {enabled: true}\n    collect: {consumer_offsets: true}\n")
	b.collect(50)
	ans := b.run("group_detail", `{"cluster":"gestes","group":"billing-sink"}`)
	bs, _ := ans["blocked_crossings"].([]any)
	if len(bs) != 1 {
		t.Fatalf("blocked crossings: %v", ans["blocked_crossings"])
	}
	e := bs[0].(map[string]any)
	if e["topic"] != "orders" || e["partition"] != float64(19) || e["stalled_since"] == nil || e["link"] == nil {
		t.Errorf("blocked crossing: %v", e)
	}
	// A group that reads nothing blocked says nothing.
	if stopped := b.run("group_detail", `{"cluster":"gestes","group":"orders-archive"}`); stopped["blocked_crossings"] != nil {
		t.Errorf("a stopped group: %v", stopped["blocked_crossings"])
	}
}

// group_detail with a topic gives the trend of the partitions over the last 24 hours, by the rule of the group, and never claims a cause.
func TestGroupDetailGivesTheTrendOfTheCrossing(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: gestes\n    sim: gestes\n    actions: {enabled: true}\n    collect: {consumer_offsets: true}\n")
	b.collect(50)
	ans := b.run("group_detail", `{"cluster":"gestes","group":"billing-sink","topic":"orders"}`)
	tr, _ := ans["crossing"].(map[string]any)["trend"].(map[string]any)
	if tr == nil || tr["window"] != "the last 24 hours" || tr["partitions_read"] == nil || tr["partitions"] == nil || !strings.Contains(tr["note"].(string), "not a cause") {
		t.Fatalf("trend: %v", ans["crossing"])
	}
}
