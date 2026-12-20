package assistant

import "testing"

// group_detail gives `lagging` like the page of the group: on the preset convergence the member that stays behind is named, with
// its date, and says its id; the group at rest has none. The time is that of the manual clock of the bench.
func TestGroupDetailNamesTheMemberBehindTheEpoch(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: convergence\n")
	b.collect(2) // the group starts stable: nobody is behind
	if g := b.run("group_detail", `{"group":"orders-enrichment"}`); g["lagging"] != nil {
		t.Fatalf("lagging while stable: %v", g["lagging"])
	}
	b.collect(24) // 6 minutes later the fourth member has arrived
	g := b.run("group_detail", `{"group":"orders-enrichment"}`)
	lagging, _ := g["lagging"].(map[string]any)
	if len(lagging) != 1 {
		t.Fatalf("lagging: %v, want the one member behind", g["lagging"])
	}
	named := 0
	for _, m := range g["members"].([]any) {
		id, _ := m.(map[string]any)["id"].(string)
		if id == "" {
			continue
		}
		named++
		if gu, _ := m.(map[string]any)["to_give_up"].(map[string]any); len(gu["orders"].([]any)) != 1 {
			t.Errorf("member %s behind gives to_give_up %v, want one partition of orders", id, m.(map[string]any)["to_give_up"])
		}
		if at, _ := lagging[id].(string); at == "" {
			t.Errorf("member %s says its id, with no date in lagging %v", id, lagging)
		}
	}
	if named != 1 {
		t.Errorf("%d members say their id, want 1", named)
	}
	if stable := b.run("group_detail", `{"group":"payments-ledger-sync"}`); stable["lagging"] != nil {
		t.Errorf("the group at rest has lagging %v", stable["lagging"])
	}
}
