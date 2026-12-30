package assistant

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"koncierge/internal/sim"
)

const topologieYAML = "clusters:\n  - id: demo\n    name: Demo\n    sim: topologie\n    collect: {consumer_offsets: true}\n"

// list_groups says the coordinator and the balance of each group, and filters on them.
func TestListGroupsSaysTheCoordinatorAndTheBalance(t *testing.T) {
	b := newBench(t, topologieYAML)
	b.collect(12)
	list := func(args string) map[string]map[string]any {
		t.Helper()
		out := map[string]map[string]any{}
		gs, _ := b.run("list_groups", args)["groups"].([]any)
		for _, g := range gs {
			m := g.(map[string]any)
			out[m["name"].(string)] = m
		}
		return out
	}
	all := list(`{"limit":50}`)
	oe := all["orders-enricher"]
	if oe["load_balance"] != "unbalanced" {
		t.Errorf("orders-enricher: %v", oe)
	}
	if all["payments-ledger"]["coordinator"] != 7.0 {
		t.Errorf("payments-ledger: %v", all["payments-ledger"])
	}
	if aside := all["audit-trail"]; aside["coordinator"] != 11.0 || aside["coordinator_unreachable"] != true {
		t.Errorf("audit-trail: %v", aside)
	}
	seven := list(`{"limit":50,"coordinator":7}`)
	if len(seven) == 0 || seven["payments-ledger"] == nil || len(seven) >= len(all) {
		t.Errorf("coordinator 7: %d groups of %d", len(seven), len(all))
	}
	for name, g := range seven {
		if g["coordinator"] != 7.0 {
			t.Errorf("%s: %v", name, g["coordinator"])
		}
	}
	for _, name := range []string{"orders-enricher", "notifications-dispatcher"} {
		if list(`{"limit":50,"balance":"unbalanced"}`)[name] == nil {
			t.Errorf("balance unbalanced: %s missing", name)
		}
	}
	if sh := list(`{"limit":50,"host":"10.20.2.99"}`); len(sh) != 1 || sh["livraisons-sync"] == nil {
		t.Errorf("host: %v", sh)
	}
	if n := list(`{"limit":50,"net":"fd00:10:5::/64"}`); len(n) != 1 || n["edge-gateway"] == nil {
		t.Errorf("net: %v", n)
	}
	if _, err := b.cat.Run(context.Background(), b.env(operator), "list_groups", json.RawMessage(`{"net":"abc"}`)); err == nil {
		t.Error("net=abc is refused")
	}
}

// group_detail says who coordinates and who leads, how long the leader took, why the load is not even and what would make it so, and the long delays.
func TestGroupDetailSaysTheRolesTheBalanceAndTheDelays(t *testing.T) {
	b := newBench(t, topologieYAML)
	b.collect(12)
	d := b.run("group_detail", `{"group":"orders-enricher"}`)
	co, _ := d["coordinator"].(map[string]any)
	if co["broker"] == nil || co["rack"] == nil || co["groups_it_coordinates"] == nil {
		t.Errorf("coordinator: %v (%v)", d["coordinator"], d["coordinator"])
	}
	l, _ := d["leader"].(map[string]any)
	if l["assignment_took_s"] != 14.0 || l["assignment_slow"] != true || l["client_id"] != "orders-enricher-2" || l["read_from"] != "stream" {
		t.Errorf("leader: %v", d["leader"])
	}
	lb, _ := d["load_balance"].(map[string]any)
	even, _ := lb["would_be_even_with"].(map[string]any)
	if lb["state"] != "unbalanced" || lb["cause"] == nil || even["partitions"] != 6.0 {
		t.Errorf("load_balance: %v", lb)
	}
	r := b.run("group_detail", `{"group":"report-builder"}`)
	ms, _ := r["members"].([]any)
	if len(ms) == 0 || ms[0].(map[string]any)["long_delays"] != "session over 60 s, rebalance over 10 min" || ms[0].(map[string]any)["rebalance_timeout_s"] != 1800.0 {
		t.Errorf("report-builder members: %v", ms)
	}
	c := b.run("group_detail", `{"group":"inventory-sync"}`)
	if c["leader"] != nil || c["no_leader"] == nil {
		t.Errorf("a group of the consumer protocol has no leader: %v %v", c["leader"], c["no_leader"])
	}
}

// consumer_topology: the machines and the brokers side, read-only, with the filters of the list.
func TestConsumerTopologyTool(t *testing.T) {
	b := newBench(t, topologieYAML)
	b.collect(12)
	m := b.run("consumer_topology", `{"limit":5}`)
	hosts, _ := m["machines"].([]any)
	if m["side"] != "machines" || len(hosts) != 5 || m["machines_total"].(float64) < 15 || m["shared_addresses"] != 1.0 || len(m["subnets"].([]any)) < 5 {
		t.Fatalf("machines: %v", m)
	}
	shared := b.run("consumer_topology", `{"sort":"members","limit":1}`)["machines"].([]any)[0].(map[string]any)
	if shared["host"] != "10.20.2.99" || shared["members"] != 37.0 || shared["shared_address"] != true {
		t.Errorf("the shared address: %v", shared)
	}
	br := b.run("consumer_topology", `{"side":"brokers","limit":12}`)
	bs, _ := br["brokers"].([]any)
	if len(bs) != 12 || br["stream"] != "live" || br["validations_per_s_total"] == nil {
		t.Fatalf("brokers: %v", br)
	}
	var seven map[string]any
	for _, x := range bs {
		if x.(map[string]any)["broker"] == 7.0 {
			seven = x.(map[string]any)
		}
	}
	top, _ := seven["top_validators"].([]any)
	if seven["offsets_partitions_it_leads"] != 9.0 || len(top) == 0 || top[0].(map[string]any)["group"] != "payments-ledger" {
		t.Errorf("broker 7: %v", seven)
	}
	if only := b.run("consumer_topology", `{"side":"brokers","state":"Empty"}`); only["groups"].(float64) >= br["groups"].(float64) {
		t.Errorf("a filter of the list keeps fewer groups: %v of %v", only["groups"], br["groups"])
	}
	// at a date: no validation
	past := b.run("consumer_topology", `{"side":"brokers","at":"-1m"}`)
	if past["validations_per_s_total"] != nil {
		t.Errorf("a date has no validation: %v", past["validations_per_s_total"])
	}
}

// group_detail says the brokers a group reads from, and list_groups takes the sort on the window of reprocessing.
func TestGroupDetailSaysTheBrokersAndListGroupsSortsOnReprocess(t *testing.T) {
	b := newBench(t, topologieYAML)
	b.collect(12)
	d := b.run("group_detail", `{"group":"orders-enricher"}`)
	br, _ := d["brokers"].(map[string]any)
	rows, _ := br["read_from"].([]any)
	if len(rows) == 0 || rows[0].(map[string]any)["broker"] == nil || rows[0].(map[string]any)["partitions_read"] == nil || br["note"] == nil {
		t.Errorf("brokers: %v", d["brokers"])
	}
	if d["static_members_probably_gone"] != nil || d["assignor_note"] != nil {
		t.Errorf("nothing to say of a static member or an assignor here: %v %v", d["static_members_probably_gone"], d["assignor_note"])
	}
	if gs, _ := b.run("list_groups", `{"sort":"reprocess","limit":5}`)["groups"].([]any); len(gs) != 5 {
		t.Errorf("sort reprocess: %d groups", len(gs))
	}
}

// groups_board: every group the late first, what the cluster says whatever the filters, and the values of an axis.
func TestGroupsBoardTool(t *testing.T) {
	b := newBench(t, topologieYAML)
	b.collect(12)
	whole := b.run("groups_board", `{"limit":50}`)
	rows, _ := whole["groups"].([]any)
	summary, _ := whole["summary"].(map[string]any)
	if len(rows) == 0 || summary["total"] != float64(len(rows)) || whole["axes"] == nil || whole["values"] != nil {
		t.Fatalf("board: %v", whole)
	}
	if _, there := whole["groups_partial"]; there {
		t.Errorf("a whole reading says nothing of a missing group: %v", whole["groups_partial"])
	}
	if summary["read_bytes_s"] == nil || summary["produced_bytes_s"] == nil || summary["read_bytes"] != nil {
		t.Errorf("the summary gives its rates in bytes, and says their unit: %v", summary)
	}
	one := b.run("groups_board", `{"q":"payments-ledger","by":"topic"}`)
	got, _ := one["groups"].([]any)
	if len(got) == 0 || one["matched"].(float64) >= whole["matched"].(float64) || one["values"] == nil || one["rest"] == nil {
		t.Fatalf("filtered: %v", one)
	}
	first := got[0].(map[string]any)
	if first["read"] != nil || first["behind"] != nil || first["link"] == nil {
		t.Errorf("a row says its units: %v", first)
	}
	if s := one["summary"].(map[string]any); s["total"] != summary["total"] {
		t.Errorf("the summary follows the filters: %v", s)
	}
}

// A coordinator that is stopped leaves its groups out: the board says its total is a floor. The balance of a group gives the fair
// share of a member in messages per second, which the ratios are multiples of.
func TestGroupsBoardSaysWhenACoordinatorIsStopped(t *testing.T) {
	b := newBench(t, topologieYAML)
	s, err := sim.New("topologie", b.clk)
	if err != nil {
		t.Fatal(err)
	}
	c := b.reg.List()[0]
	c.Collector().SetSource(s)
	b.collect(12)
	if _, there := b.run("groups_board", `{"limit":50}`)["groups_partial"]; there {
		t.Fatal("whole reading: nothing is missing")
	}
	topo := c.Collector().Latest().Topology
	if err := s.BrokerDown(topo.Groups[0].Coordinator); err != nil {
		t.Fatal(err)
	}
	b.clk.Advance(15 * time.Second)
	c.Collector().CollectTopology(context.Background())
	if got := b.run("groups_board", `{"limit":50}`)["groups_partial"]; got != true {
		t.Errorf("groups_partial: %v", got)
	}
}

func TestGroupDetailBalanceGivesTheFairRate(t *testing.T) {
	b := newBench(t, topologieYAML)
	b.collect(12)
	lb, _ := b.run("group_detail", `{"group":"orders-enricher"}`)["load_balance"].(map[string]any)
	if f, ok := lb["fair_rate_msgs_per_s"].(float64); !ok || f <= 0 {
		t.Errorf("load_balance: %v", lb)
	}
}
