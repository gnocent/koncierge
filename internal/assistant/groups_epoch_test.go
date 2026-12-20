package assistant

import (
	"context"
	"testing"
	"time"
)

// group_detail says the epoch of a consumer group and of each member, and the target of the members; a member behind the
// epoch of the group comes first and is counted. The storm preset rebalances fraud-scorer-v2 at each minute of the simulated clock.
func TestGroupDetailSaysTheEpochsOfAConsumerGroupDuringARebalance(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: storm\n")
	b.collect(4) // the clock stands at 60 s: the member leaves
	b.clk.Advance(time.Second)
	for _, c := range b.reg.List() {
		c.Collector().CollectTopology(context.Background())
		c.Collector().CollectOffsets(context.Background())
	}
	out := b.run("group_detail", `{"cluster":"demo","group":"fraud-scorer-v2"}`)
	epoch, _ := out["epoch"].(float64)
	if epoch == 0 || out["behind_epoch"] != float64(1) {
		t.Fatalf("epoch %v, behind_epoch %v: %v", out["epoch"], out["behind_epoch"], out)
	}
	ms, _ := out["members"].([]any)
	if len(ms) < 2 {
		t.Fatalf("members: %v", ms)
	}
	first := ms[0].(map[string]any)
	if first["member_epoch"] != epoch-1 {
		t.Errorf("the member behind is not first: %v", ms)
	}
	if tg, ok := first["target"].(map[string]any); !ok || len(tg) != 0 {
		t.Errorf("a member that must give everything up has the target {}: %v", first["target"])
	}
	if n, ok := first["target_partitions"].(float64); !ok || n != 0 {
		t.Errorf("an empty target counts 0: %v", first["target_partitions"])
	}
	for _, m := range ms[1:] {
		m := m.(map[string]any)
		if m["member_epoch"] != epoch {
			t.Errorf("a member at the epoch of the group: %v", m)
		}
		// Its target is its assignment: no target said, only the count.
		if _, ok := m["target"]; ok {
			t.Errorf("a target equal to the assignment is not said: %v", m)
		}
		if n, _ := m["target_partitions"].(float64); n == 0 {
			t.Errorf("the count of the target is always said: %v", m)
		}
	}
}

// A classic group says no epoch, no member epoch and no target.
func TestGroupDetailOfAClassicGroupSaysNoEpoch(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: storm\n")
	b.collect(4)
	out := b.run("group_detail", `{"cluster":"demo","group":"stock-reservations"}`)
	if _, ok := out["epoch"]; ok {
		t.Errorf("epoch: %v", out["epoch"])
	}
	if _, ok := out["behind_epoch"]; ok {
		t.Errorf("behind_epoch: %v", out["behind_epoch"])
	}
	ms, _ := out["members"].([]any)
	if len(ms) == 0 {
		t.Fatalf("no member: %v", out)
	}
	for _, m := range ms {
		m := m.(map[string]any)
		if _, ok := m["member_epoch"]; ok {
			t.Errorf("member_epoch: %v", m)
		}
		if _, ok := m["target"]; ok {
			t.Errorf("target: %v", m)
		}
	}
}
