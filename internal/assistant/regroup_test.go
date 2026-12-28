package assistant

import (
	"math"
	"slices"
	"testing"
)

func f64(v float64) *float64 { return &v }

// A broker without a rack is a bucket of its own, never a rack of that name: said apart, last in the list and
// drawn as unnamed. A rack counts the rates of the brokers that have one, says that they are estimated when one is,
// and counts the brokers that have none.
func TestGroupRacksKeepsTheBrokersWithoutARackApart(t *testing.T) {
	racks := []mapRack{
		{Name: "", Machines: []mapMachine{{Name: "m9", Brokers: []mapBroker{{ID: 9, Leaders: 3, Replicas: 6}}}}},
		{Name: "dc1", Machines: []mapMachine{
			{Name: "m1", Brokers: []mapBroker{{ID: 1, Leaders: 4, Replicas: 8, DiskTotal: 100, DiskUsable: 60, DiskSize: 100, DiskUsed: 40}}},
			{Name: "m2", Brokers: []mapBroker{{ID: 2, Leaders: 5, Replicas: 9, Lost: true, DiskTotal: 50, DiskUsable: 40, DiskSize: 100, DiskUsed: 20}}},
		}},
		{Name: "dc2", Machines: []mapMachine{{Name: "m3", Brokers: []mapBroker{{ID: 3, Leaders: 1, Replicas: 2}}}}},
	}
	rates := map[int32]brokerRate{
		1: {ID: 1, MsgsIn: f64(100), BytesIn: f64(1000)},
		2: {ID: 2, MsgsIn: f64(50), MsgsInEstimated: true, BytesIn: f64(500), BytesInEstimated: true},
		3: {ID: 3, MsgsIn: f64(300), BytesIn: f64(3000)},
		9: {ID: 9, MsgsIn: f64(10), MsgsInEstimated: true},
	}
	got := groupRacks(racks, "", "", rates, true)
	if len(got) != 3 || got[0].Rack != "dc2" || got[1].Rack != "dc1" || got[2].Rack != noRackName || !got[2].NoRack {
		t.Fatalf("order: %+v", got)
	}
	dc1 := got[1]
	if dc1.Brokers != 2 || !slices.Equal(dc1.BrokerIDs, []int32{1, 2}) || dc1.Lost != 1 || dc1.Leaders != 9 || dc1.Replicas != 17 {
		t.Errorf("dc1 counts: %+v", dc1)
	}
	if dc1.DiskUsed != 60 || dc1.DiskTotal != 200 || dc1.Produced == nil || *dc1.Produced != 150 || *dc1.BytesIn != 1500 || !dc1.Estimated {
		t.Errorf("dc1 disk and rates: %+v", dc1)
	}
	if dc2 := got[0]; dc2.Estimated || *dc2.Produced != 300 || dc2.DiskTotal != 0 {
		t.Errorf("dc2 is measured: %+v", dc2)
	}
	// 300 of 460 messages per second.
	if s := got[0].Share; s == nil || math.Abs(*s-65.2) > 0.01 {
		t.Errorf("share of dc2: %v", s)
	}
	// A broker whose rate is not known counts for nothing and is said.
	rates[1] = brokerRate{ID: 1}
	again := groupRacks(racks, "", "", rates, true)
	if g := again[1]; g.Produced == nil || *g.Produced != 50 || g.WithoutRate != 1 {
		t.Errorf("dc1 with a rate missing: %+v", g)
	}
	// No rates at all (a date in the past): none is said, instead of zero.
	for _, g := range groupRacks(racks, "", "", nil, false) {
		if g.Produced != nil || g.BytesIn != nil || g.Share != nil || g.WithoutRate != 0 {
			t.Errorf("rates without reading: %+v", g)
		}
	}
	// The filters of the list narrow the groups too.
	if only := groupRacks(racks, "DC1", "", rates, true); len(only) != 1 || only[0].Rack != "dc1" {
		t.Errorf("rack filter: %+v", only)
	}
}

// group_by rack gives a line per rack with the brokers, leaders, replicas, disk and the rate produced, and a bar
// chart of the rate; the simulator has no agent, so the rates are the estimate and say so.
func TestListBrokersGroupedByRack(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(24)
	plain := b.run("list_brokers", `{}`)
	ans, bin, err := b.runCharts(operator, "list_brokers", `{"group_by":"rack"}`)
	if err != nil {
		t.Fatal(err)
	}
	if ans["brokers"] != nil || ans["grouped_by"] != "rack" {
		t.Fatalf("the list of brokers is not what is asked: %v", ans)
	}
	racks := ans["racks"].([]any)
	if len(racks) != 3 {
		t.Fatalf("%d racks, want 3", len(racks))
	}
	brokers, leaders, produced := 0, 0.0, 0.0
	for _, r := range racks {
		g := r.(map[string]any)
		brokers += int(g["brokers"].(float64))
		leaders += g["leaders"].(float64)
		if g["estimated"] != true || g["produced_msg_s"] == nil || g["bytes_in_s"] == nil || g["link"] == nil || len(g["broker_ids"].([]any)) != 4 {
			t.Errorf("rack: %v", g)
		}
		produced += g["produced_msg_s"].(float64)
	}
	var want float64
	for _, br := range plain["brokers"].([]any) {
		want += br.(map[string]any)["leaders"].(float64)
	}
	if brokers != 12 || leaders != want || produced <= 0 {
		t.Errorf("%d brokers, %v leaders (want %v), %v messages/s", brokers, leaders, want, produced)
	}
	if len(bin.all()) != 1 || ans["chart_id"] != bin.all()[0].ID {
		t.Fatalf("charts: %d", len(bin.all()))
	}
	c := bin.all()[0]
	if c.Type != "bars" || c.Measure != "racks_rate" || c.Unit != "messages/s" || !c.Estimated || len(c.Items) != 3 || c.Cluster != "demo" {
		t.Fatalf("chart: %+v", c)
	}
	for i, it := range c.Items {
		if it.Label == "" || it.Unnamed || len(it.Members) != 4 || it.Link == "" || (i > 0 && it.Value > c.Items[i-1].Value) {
			t.Errorf("bar %d: %+v", i, it)
		}
	}
	// A rack alone, and a grouping that does not exist.
	one, _, err := b.runCharts(operator, "list_brokers", `{"group_by":"rack","rack":"`+c.Items[0].Label+`"}`)
	if err != nil || len(one["racks"].([]any)) != 1 {
		t.Errorf("one rack: %v, %v", err, one)
	}
	if _, _, err := b.runCharts(operator, "list_brokers", `{"group_by":"machine"}`); err == nil {
		t.Errorf("group_by machine is accepted")
	}
	if _, _, err := b.runCharts(operator, "list_brokers", `{"group_by":"rack","chart":"leaders"}`); err == nil {
		t.Errorf("chart with group_by is accepted")
	}
}

// In the past no rate is read: the racks are counted all the same, no rate is invented, and nothing is drawn.
func TestListBrokersGroupedByRackAtADateHasNoRate(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(24)
	ans, bin, err := b.runCharts(operator, "list_brokers", `{"group_by":"rack","at":"-2m"}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range ans["racks"].([]any) {
		if g := r.(map[string]any); g["produced_msg_s"] != nil || g["bytes_in_s"] != nil {
			t.Errorf("a rate in the past: %v", g)
		}
	}
	if len(bin.all()) != 0 || ans["chart_id"] != nil || ans["note"] == nil {
		t.Errorf("chart %v, note %v", ans["chart_id"], ans["note"])
	}
}

const teamsFamiliesConfig = `clusters:
  - id: demo
    sim: demo
teams:
  - name: sales
    topics: ['^(orders|clickstream)$']
`

// families with a team lists the families of the topics it owns, with their rate, limit and order, says how many
// there are in all, and draws the rate by family when it is asked in that order.
func TestFamiliesOfATeam(t *testing.T) {
	b := newBench(t, teamsFamiliesConfig)
	b.collect(24)
	ans, bin, err := b.runCharts(operator, "families", `{"team":"sales","sort":"rate"}`)
	if err != nil {
		t.Fatal(err)
	}
	fams := ans["families"].([]any)
	if ans["team"] != "sales" || ans["families_of_team"] != float64(len(fams)) || ans["families_in_cluster"] != nil || len(fams) != 2 {
		t.Fatalf("answer: %v", ans)
	}
	for _, f := range fams {
		if n := f.(map[string]any)["name"]; n != "orders" && n != "clickstream" {
			t.Errorf("a family the team does not own: %v", n)
		}
	}
	if len(bin.all()) != 1 || ans["chart_id"] != bin.all()[0].ID {
		t.Fatalf("charts: %d", len(bin.all()))
	}
	c := bin.all()[0]
	first := fams[0].(map[string]any)
	if c.Type != "bars" || c.Measure != "families_rate" || c.Unit != "messages/s" || c.Estimated || len(c.Items) != 2 || c.Total != 0 ||
		c.Items[0].Label != first["name"] || c.Items[0].Value != first["produced_msg_s"] || c.Items[0].Link != first["link"] {
		t.Errorf("chart: %+v", c)
	}
	// Cut by the limit, the total is said, in the answer and on the chart.
	ans, bin, err = b.runCharts(operator, "families", `{"team":"sales","sort":"rate","limit":1}`)
	if err != nil || len(ans["families"].([]any)) != 1 || ans["families_of_team"] != float64(2) || len(bin.all()) != 1 || bin.all()[0].Total != 2 || len(bin.all()[0].Items) != 1 {
		t.Errorf("limit 1: %v, %v, %+v", err, ans, bin.all())
	}
	// Without the team, or in another order, no chart: the families of a cluster are not a ranking of the rate.
	for _, in := range []string{`{"sort":"rate"}`, `{"team":"sales","sort":"size"}`, `{"team":"sales"}`} {
		if ans, bin, err := b.runCharts(operator, "families", in); err != nil || ans["chart_id"] != nil || len(bin.all()) != 0 {
			t.Errorf("families %s: %v, %v, %d charts", in, err, ans["chart_id"], len(bin.all()))
		}
	}
	// What no team owns is a dash, and a team that does not exist has no family.
	if ans, _, err := b.runCharts(operator, "families", `{"team":"-"}`); err != nil || ans["families_of_team"] == nil || ans["team"] != "-" {
		t.Errorf("no team: %v, %v", err, ans)
	}
	if ans, _, err := b.runCharts(operator, "families", `{"team":"nobody","sort":"rate"}`); err != nil || ans["families_of_team"] != float64(0) || ans["chart_id"] != nil {
		t.Errorf("unknown team: %v, %v", err, ans)
	}
}

// families says what the topics of each family are and who reads them, and keeps the states asked for.
func TestFamiliesSayTheStateTheReadersAndTheTeam(t *testing.T) {
	b := newBench(t, teamsFamiliesConfig)
	b.collect(24)
	ans, _, err := b.runCharts(operator, "families", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	var state string
	read := false
	for _, f := range ans["families"].([]any) {
		m := f.(map[string]any)
		s, _ := m["topic_state"].(string)
		if s == "" || m["states"] == nil {
			t.Errorf("%v: %v", m["name"], m)
		}
		state = s
		if m["name"] == "orders" && m["team"] != "sales" {
			t.Errorf("orders: team %v", m["team"])
		}
		if list, ok := m["readers"].([]any); ok && len(list) > 0 {
			r := list[0].(map[string]any)
			read = r["group"] != "" && r["read_msg_s"] != nil
		}
	}
	if !read {
		t.Errorf("no reader: %v", ans)
	}
	some, _, err := b.runCharts(operator, "families", `{"state":"`+state+`"}`)
	if err != nil || len(some["families"].([]any)) == 0 {
		t.Fatalf("state %s: %v, %v", state, err, some)
	}
	for _, f := range some["families"].([]any) {
		if got := f.(map[string]any)["topic_state"]; got != state {
			t.Errorf("state %s keeps %v", state, got)
		}
	}
	if _, _, err := b.runCharts(operator, "families", `{"state":"nothing"}`); err == nil {
		t.Error("an unknown state is accepted")
	}
}
