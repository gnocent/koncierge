package assistant

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/store"
)

// The tool of the reassignments says the speed and the estimated end of a job that is not over, marked as an estimate, and what the
// job was asked. The range is that of an end that is estimated; a job with a receiver that waits its turn only has a floor.
func TestMovesSaysTheEstimatedEndOfARunningJob(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n    actions: {enabled: true}\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	b.collect(4)
	ctx := context.Background()
	items := []store.MoveItem{{Topic: "orders", Partition: 0, Before: []int32{1}, After: []int32{2}, Bytes: 1 << 40}}
	id, err := b.st.CreateMoveJob(ctx, store.MoveJob{Cluster: "atelier", Kind: "placement.rebalance", Target: "family:orders", Actor: "alice", Rate: 1 << 20,
		Request: json.RawMessage(`{"within":{"family":"orders"},"rate":1048576}`), Partial: true, EstimateLow: 600, EstimateHigh: 1200}, items)
	if err != nil {
		t.Fatal(err)
	}
	now := b.clk.Now().UnixMilli()
	for i := range 6 {
		m := store.MoveSample{At: now - int64(5-i)*30_000, Copied: int64(i) * (30 << 20), Running: true, Receivers: 1, Rate: 1 << 20}
		if err := b.st.AddMoveSample(ctx, id, m, store.MoveBrokerSample{Broker: 2, Copied: m.Copied}); err != nil {
			t.Fatal(err)
		}
	}
	job := func() map[string]any {
		out := b.run("moves", `{"cluster":"atelier"}`)
		list, _ := out["moves"].([]any)
		if len(list) != 1 {
			t.Fatalf("moves: %v", out)
		}
		return list[0].(map[string]any)
	}
	// The partition has not begun: its receiver waits, so the end is a floor, without a range.
	floor, _ := job()["estimated_end"].(map[string]any)
	if floor == nil || floor["end"] == nil || floor["end_is_at_least"] != true || floor["end_earliest"] != nil || floor["end_latest"] != nil {
		t.Errorf("a floor: %v", floor)
	}
	if err := b.st.SetMoveItems(ctx, id, items, store.ItemMoving); err != nil {
		t.Fatal(err)
	}
	m := job()
	end, _ := m["estimated_end"].(map[string]any)
	if end == nil || end["estimated"] != true || end["state"] != "running" || end["end"] == nil || end["speed_bytes_s"].(float64) < 1<<20-10 || end["note"] == nil {
		t.Errorf("estimated_end: %v", m["estimated_end"])
	}
	if m["partial_plan"] != true || m["request"] == nil || m["estimate_at_launch_s"] == nil {
		t.Errorf("the job: %v", m)
	}
	if end["end_is_at_least"] != nil || end["end_earliest"] == nil || end["end_latest"] == nil {
		t.Errorf("no range: %v", end)
	}
}

// A rebalance prepared for a part of the cluster names the part and says its estimate as an estimate; a scope given to another plan
// is refused.
func TestPlanRebalanceWithinAPart(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n    actions: {enabled: true}\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	b.collect(8)
	whole := b.run("plan_rebalance", `{"cluster":"atelier","criteria":[{"name":"disk","tolerance_pct":1},{"name":"replicas","tolerance_pct":1}]}`)
	if e, _ := whole["estimate"].(map[string]any); e == nil || e["estimated"] != true || e["low_s"] == nil {
		t.Errorf("estimate: %v", whole["estimate"])
	}
	if whole["scope"] != nil {
		t.Errorf("a scope on a whole plan: %v", whole["scope"])
	}
	out := b.run("plan_rebalance", `{"cluster":"atelier","topics":["orders"],"avoid":[1]}`)
	sc, _ := out["scope"].(map[string]any)
	if sc == nil || sc["kind"] != "topics" || out["target"] != "topics:1" || out["avoid"] == nil {
		t.Errorf("scope %v target %v avoid %v", out["scope"], out["target"], out["avoid"])
	}
	for _, args := range []string{`{"cluster":"atelier","broker":2,"drain":true,"family":"orders"}`, `{"cluster":"atelier","topic":"orders","avoid":[1]}`} {
		if _, err := b.cat.Run(context.Background(), b.env(operator), "plan_move", json.RawMessage(args)); err == nil {
			t.Errorf("plan_move %s is not refused", args)
		}
	}
}

// A job that is done has its summary in the tool of the reassignments: how long it took and ran, its speed.
func TestMovesSaysHowAJobDoneWent(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n    actions: {enabled: true}\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	b.collect(4)
	ctx := context.Background()
	id, err := b.st.CreateMoveJob(ctx, store.MoveJob{Cluster: "atelier", Kind: "placement.move", Target: "orders/0", Actor: "alice", Rate: 1 << 20}, nil)
	if err != nil {
		t.Fatal(err)
	}
	b.clk.Advance(2 * time.Hour)
	if err := b.st.SetMoveState(ctx, id, store.MoveDone, ""); err != nil {
		t.Fatal(err)
	}
	out := b.run("moves", `{"cluster":"atelier"}`)
	list, _ := out["moves"].([]any)
	if len(list) != 1 {
		t.Fatalf("moves: %v", out)
	}
	sum, _ := list[0].(map[string]any)["summary"].(map[string]any)
	if sum == nil || sum["duration_s"].(float64) != 7200 {
		t.Errorf("summary: %v", list[0])
	}
}
