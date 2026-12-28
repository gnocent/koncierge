package assistant

import (
	"strings"
	"testing"
)

// The tools say the catch-up of the screens, with its base, and name the delay for what it is.
func TestGroupDetailSaysTheCatchUp(t *testing.T) {
	bodies := map[string]any{"/clusters/c/groups/g": map[string]any{"at": t0.UnixMilli(),
		"summary": map[string]any{"catchup": map[string]any{"state": "never", "topic": "orders", "read": 640.0, "produced": 900.0,
			"hypothesis": map[string]any{"eta_ms": 7800000, "read_p95": 1100.0, "produced": 900.0, "days": 7}}},
		"readings": []any{
			map[string]any{"topic": "orders", "lag": 900, "delay": 1.4, "catchup": map[string]any{"state": "eta", "eta_ms": 120000, "topic": "orders", "read": 60.0, "produced": 10.0}},
		}}}
	m := runFake(t, bodies, "group_detail", `{"cluster":"c","group":"g"}`)
	c, _ := m["catch_up"].(map[string]any)
	h, _ := c["hypothesis"].(map[string]any)
	if c["state"] != "never" || c["drain_s"] != nil || c["read_msg_s"] != 640.0 || c["produced_msg_s"] != 900.0 || h["drain_s"] != 7800.0 || h["usual_read_msg_s_p95_7d"] != 1100.0 || h["days_of_usual"] != 7.0 {
		t.Errorf("group: %v", m["catch_up"])
	}
	r := m["readings"].([]any)[0].(map[string]any)
	rc, _ := r["catch_up"].(map[string]any)
	if rc["state"] != "eta" || rc["drain_s"] != 120.0 || rc["read_msg_s"] != 60.0 || rc["hypothesis"] != nil {
		t.Errorf("reading: %v", r)
	}
	note, _ := m["note"].(string)
	if strings.Contains(note, "delay_s is the estimated catch-up") || !strings.Contains(note, "delay_s is another figure") || !strings.Contains(note, "catch_up says when") {
		t.Errorf("the note names the delay a catch-up: %s", note)
	}
	// A group with no figure says nothing of it.
	m = runFake(t, map[string]any{"/clusters/c/groups/g": map[string]any{"at": t0.UnixMilli()}}, "group_detail", `{"cluster":"c","group":"g"}`)
	if _, ok := m["catch_up"]; ok {
		t.Errorf("no catch-up: %v", m["catch_up"])
	}
}

func TestTopicDetailSaysTheCatchUpOfItsReaders(t *testing.T) {
	bodies := map[string]any{
		"/clusters/c/topics/t": map[string]any{"at": t0.UnixMilli(), "summary": map[string]any{}, "partitions": []any{}},
		"/clusters/c/topics/t/groups": map[string]any{"items": []any{
			map[string]any{"group": "g", "lag": 5, "rate": 10.0, "delay": 0.5, "catchup": map[string]any{"state": "stopped", "topic": "t", "read": 0.0, "produced": 3.0}},
		}},
	}
	m := runFake(t, bodies, "topic_detail", `{"cluster":"c","topic":"t"}`)
	rs, _ := m["readers"].([]any)
	if len(rs) != 1 {
		t.Fatalf("readers: %v", m["readers"])
	}
	if c, _ := rs[0].(map[string]any)["catch_up"].(map[string]any); c["state"] != "stopped" || c["drain_s"] != nil {
		t.Errorf("reader: %v", rs[0])
	}
}

// The French sentence of the verdict says what its figure rests on.
func TestFrenchVerdictCatchingUpSaysItsBase(t *testing.T) {
	p := apiProof{Code: "catching_up", Values: map[string]any{"lag": 6000.0, "eta_ms": 120000.0, "read": 60.0, "produced": 10.0}}
	got := p.french(t0.UnixMilli())
	if !strings.Contains(got, "environ 2 min") || !strings.Contains(got, "(il lit 60,0 msg/s pour 10,0 produits)") {
		t.Errorf("with a base: %s", got)
	}
	p = apiProof{Code: "catching_up", Values: map[string]any{"lag": 6000.0, "eta_ms": 120000.0}}
	if got := p.french(t0.UnixMilli()); strings.Contains(got, "produits") {
		t.Errorf("without a base: %s", got)
	}
}

// diagnose_group says the catch-up the group page serves (state, time, base), not one of its own: it was made of the
// topic's last two readings, a production other than the one of the screens, so that two times, or a time where the
// screen says that it does not catch up, were possible for one group.
func TestDiagnoseGroupTakesTheCatchUpThatTheRouteServes(t *testing.T) {
	bodies := map[string]any{
		"/clusters/c/groups/g": map[string]any{"at": t0.UnixMilli(),
			"summary": map[string]any{"state": "Stable", "members": 1, "lag": 5000,
				"catchup": map[string]any{"state": "never", "topic": "orders", "read": 800.0, "produced": 900.0}},
			"readings": []any{
				// The screen: it reads 800 against 900 produced, more than 5 % under: it does not catch up.
				map[string]any{"topic": "orders", "lag": 4000, "rate": 800.0, "delay": 5.0, "catchup": map[string]any{"state": "never", "topic": "orders", "read": 800.0, "produced": 900.0}},
				// The screen: 120 s, on its own base.
				map[string]any{"topic": "clicks", "lag": 1000, "rate": 60.0, "delay": 16.0, "catchup": map[string]any{"state": "eta", "eta_ms": 120000, "topic": "clicks", "read": 60.0, "produced": 10.0}},
			}},
		// The last two readings of the topics say another production (800, 20): the diagnosis must not use it.
		"/clusters/c/topics/orders": map[string]any{"summary": map[string]any{"partitions": 3, "rate": 800.0}},
		"/clusters/c/topics/clicks": map[string]any{"summary": map[string]any{"partitions": 3, "rate": 20.0}},
		"/clusters/c/issues":        map[string]any{"items": []any{}},
	}
	m := runFake(t, bodies, "diagnose_group", `{"cluster":"c","group":"g"}`)
	rs, _ := m["topics_most_behind"].([]any)
	if len(rs) != 2 {
		t.Fatalf("readings: %v", m["topics_most_behind"])
	}
	by := map[string]map[string]any{}
	for _, r := range rs {
		by[r.(map[string]any)["topic"].(string)] = r.(map[string]any)
	}
	if _, has := by["orders"]["catch_up_in"]; has {
		t.Errorf("orders: a time of its own where the screen says it does not catch up: %v", by["orders"])
	}
	if c, _ := by["orders"]["catch_up"].(map[string]any); c["state"] != "never" || c["produced_msg_s"] != 900.0 || c["read_msg_s"] != 800.0 {
		t.Errorf("orders: %v", by["orders"])
	}
	if by["orders"]["produced_msg_s"] != 900.0 {
		t.Errorf("orders: a production other than the one of the screen: %v", by["orders"]["produced_msg_s"])
	}
	if c, _ := by["clicks"]["catch_up"].(map[string]any); c["state"] != "eta" || c["drain_s"] != 120.0 || c["produced_msg_s"] != 10.0 {
		t.Errorf("clicks: %v", by["clicks"])
	}
	if c, _ := m["catch_up"].(map[string]any); c["state"] != "never" || c["produced_msg_s"] != 900.0 {
		t.Errorf("the group: %v", m["catch_up"])
	}
}

// The French sentence of a group that keeps pace says its base, and that its lag is stable.
func TestFrenchVerdictKeepingPace(t *testing.T) {
	p := apiProof{Code: "keeping_pace", Values: map[string]any{"lag": 6000.0, "read": 57.8, "produced": 57.9}}
	got := p.french(t0.UnixMilli())
	if !strings.Contains(got, "suit la production") || !strings.Contains(got, "retard stable") || !strings.Contains(got, "57,8 msg/s pour 57,9 produits") {
		t.Errorf("sentence: %s", got)
	}
}

// topic_detail says where each reader stands, and neither an unknown delay nor an unmeasured rate as 0.
func TestTopicDetailReaders(t *testing.T) {
	bodies := map[string]any{
		"/clusters/c/topics/t": map[string]any{"at": t0.UnixMilli(), "summary": map[string]any{}, "partitions": []any{}},
		"/clusters/c/topics/t/groups": map[string]any{"spread_ms": 3_420_000, "undated_readers": 1, "items": []any{
			map[string]any{"group": "late", "lag": 9, "rate": 2.0, "delay": 3420.0, "gap_ms": 17_000, "lost_messages": 4, "undated": 0,
				"positions":      map[string]any{"age_s": []any{3420, 3403}},
				"retention_left": map[string]any{"ms": 600_000},
				"far":            []any{map[string]any{"partition": 1, "age_ms": 3_420_000, "lag": 9}}},
			map[string]any{"group": "blind", "lag": 9, "rate": 0.0, "rate_unknown": true, "undated": 2, "delay": 0.0},
		}},
	}
	m := runFake(t, bodies, "topic_detail", `{"cluster":"c","topic":"t"}`)
	rs, _ := m["readers"].([]any)
	if len(rs) != 2 || m["spread_s"] != 3420.0 || m["undated_readers"] != 1.0 {
		t.Fatalf("topic: %v", m)
	}
	late, blind := rs[0].(map[string]any), rs[1].(map[string]any)
	if late["stands_at"] == nil || late["gap_s"] != 17.0 || late["lost_messages"] != 4.0 || late["retention_left_s"] != 600.0 || late["far"] == nil || late["read_msg_s"] != 2.0 {
		t.Errorf("late: %v", late)
	}
	for _, key := range []string{"delay_s", "read_msg_s", "stands_at", "lost_messages", "retention_left_s", "gap_s"} {
		if v, ok := blind[key]; ok {
			t.Errorf("unknown %s said as %v", key, v)
		}
	}
	if blind["undated"] != 2.0 {
		t.Errorf("blind: %v", blind)
	}
}
