package assistant

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth"
)

func flowNames(list any) []string { return names(list, "name") }

func TestFlowToolZoomsAndFiltersTheTrouble(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	b.collect(140)
	all := b.run("flow", `{"level":"topics"}`)
	if all["cluster"] != "demo" || all["live"] != true || all["level"] != "topics" || !strings.HasPrefix(all["link"].(string), "/c/demo/flow") && !strings.Contains(all["link"].(string), "/c/demo/flow") {
		t.Fatalf("flow: %v", all)
	}
	groups := flowNames(all["groups"])
	if len(groups) < 3 || len(flowNames(all["topics"])) < 3 {
		t.Fatalf("groups %v", groups)
	}
	var analytics map[string]any
	for _, g := range all["groups"].([]any) {
		if m := g.(map[string]any); m["name"] == "analytics" {
			analytics = m
		}
	}
	if analytics == nil || analytics["state"] != "warn" || analytics["worst_topic"] != "orders" || !strings.Contains(analytics["trouble"].(string), "1 of 1") {
		t.Errorf("analytics: %v", analytics)
	}
	// Only what is in trouble.
	bad := b.run("flow", `{"level":"topics","trouble":true}`)
	got := flowNames(bad["groups"])
	if len(got) == 0 || len(got) >= len(groups) {
		t.Errorf("trouble: %v of %v", got, groups)
	}
	for _, g := range got {
		if g == "billing" {
			t.Errorf("a group that is fine: %v", got)
		}
	}
	if !strings.Contains(bad["link"].(string), "trouble=1") {
		t.Errorf("link: %v", bad["link"])
	}
	// A zoom, and the limit.
	zoom := b.run("flow", `{"topic":"orders","limit":1}`)
	if len(flowNames(zoom["groups"])) != 1 || zoom["cut"] == nil {
		t.Errorf("zoom and limit: %v", zoom)
	}
	// The last write and the size of a message, with no message read.
	for _, tp := range all["topics"].([]any) {
		m := tp.(map[string]any)
		if m["name"] == "clickstream" && (m["last_write"] == nil || m["mean_size_bytes"] == nil) {
			t.Errorf("clickstream: %v", m)
		}
	}
}

// For a group: what its topics produce, set against what it reads, over the last hour.
func TestFlowToolSetsTheProductionOfAGroupAgainstItsReading(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	b.collect(140)
	out := b.run("flow", `{"group":"clickstream-agg"}`)
	groups := out["groups"].([]any)
	if len(groups) != 1 {
		t.Fatalf("groups: %v", groups)
	}
	g := groups[0].(map[string]any)
	v, _ := g["produced_against_read"].(map[string]any)
	if v == nil || v["produced_per_s"] == nil || v["read_per_s"] == nil {
		t.Fatalf("produced against read: %v", g)
	}
	// clickstream is produced at 60 msg/s and its group reads half of it.
	if p, r := v["produced_per_s"].(float64), v["read_per_s"].(float64); p < 40 || p > 80 || r < 20 || r > 40 || p <= r {
		t.Errorf("produced %v read %v", p, r)
	}
}

// A group node says, as the screen does, its state in Kafka and the slope of its lag with the time to empty; a family of groups says no state.
func TestFlowToolSaysTheStateAndTheSlopeOfAGroup(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	b.collect(140)
	// clickstream-agg reads half of what is produced: its lag rises, and it does not catch up.
	g := b.run("flow", `{"group":"clickstream-agg"}`)["groups"].([]any)[0].(map[string]any)
	c, _ := g["catch_up"].(map[string]any)
	// The group zoomed names its coordinator broker (the star of the physical flow); the simulator gives a classic group its leader.
	if _, ok := g["coordinator_broker"].(float64); !ok {
		t.Errorf("the coordinator of the group zoomed: %v", g)
	}
	if g["group_state"] != "Stable" || c == nil || c["trend"] != "rising" || c["state"] != "never" || c["topic"] != "clickstream" || c["net_pct"] == nil || c["read_msg_s"] == nil || c["produced_msg_s"] == nil {
		t.Fatalf("clickstream-agg: %v", g)
	}
	// The same on the list of the groups, and a family of groups has no state of Kafka.
	var billing map[string]any
	for _, n := range b.run("flow", `{"level":"topics"}`)["groups"].([]any) {
		if m := n.(map[string]any); m["name"] == "clickstream-agg" {
			if cu, _ := m["catch_up"].(map[string]any); cu == nil || cu["trend"] != "rising" || m["group_state"] != "Stable" {
				t.Errorf("by topics: %v", m)
			}
		} else if m["name"] == "billing" {
			billing = m
		}
	}
	if billing == nil || billing["group_state"] == nil {
		t.Errorf("billing: %v", billing)
	}
	for _, n := range b.run("flow", "{}")["groups"].([]any) {
		if m := n.(map[string]any); m["kind"] == "group_family" && m["group_state"] != nil {
			t.Errorf("a family says a state of Kafka: %v", m)
		}
	}
}

func TestFlowToolComparesWithADate(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	b.collect(140)
	out := b.run("flow", `{"level":"topics","vs":"-20m"}`)
	c, _ := out["compare"].(map[string]any)
	if c == nil || c["basis"] == nil || c["vs"] == nil || out["live"] != false {
		t.Fatalf("compare: %v", out)
	}
	if _, ok := c["nodes"]; !ok && c["none"] == nil {
		t.Errorf("compare says neither the changes nor why not: %v", c)
	}
	// Nothing live comes with it.
	for _, tp := range out["topics"].([]any) {
		if m := tp.(map[string]any); m["last_write"] != nil || m["producers"] != nil {
			t.Errorf("live data in a comparison: %v", m)
		}
	}
	for _, g := range out["groups"].([]any) {
		if g.(map[string]any)["upstream"] != nil {
			t.Errorf("upstream in a comparison: %v", g)
		}
	}
	if _, err := b.cat.Run(context.Background(), b.env(operator), "flow", json.RawMessage(`{"vs":"yesterday"}`)); err == nil {
		t.Error("a date that is not one")
	}
	// A date after the flow: refused.
	if _, err := b.cat.Run(context.Background(), b.env(operator), "flow", json.RawMessage(`{"at":"-1h","vs":"-10m"}`)); err == nil {
		t.Error("vs after at")
	}
}

// The tool asks the API as the person: a cluster without a role is not there, and no content of a message comes back.
func TestFlowToolKeepsTheRolesAndReadsNoMessage(t *testing.T) {
	b := newBench(t, "clusters:\n  - {id: a, sim: small}\n  - {id: c, sim: small}\n")
	b.collect(8)
	alice := auth.User{Name: "alice", Clusters: map[string]auth.Role{"a": auth.RoleReader, "c": auth.RoleNone}}
	if _, err := b.cat.Run(context.Background(), b.env(alice), "flow", json.RawMessage(`{"cluster":"c"}`)); err == nil || !strings.Contains(err.Error(), "unknown cluster") {
		t.Errorf("a cluster without a role: %v", err)
	}
	out, err := b.cat.Run(context.Background(), b.env(alice), "flow", json.RawMessage(`{"cluster":"a","level":"topics"}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, word := range []string{`"value"`, `"key"`, `"headers"`, `"payload"`, `"records"`} {
		if strings.Contains(string(out), word) {
			t.Errorf("a message field %s in the answer", word)
		}
	}
}

// The tool is in the two tables of the tools of the documentation (the list left the README for docs/).
func TestFlowToolIsInTheTablesOfTheReadmes(t *testing.T) {
	for _, f := range []string{"../../docs/en/reference/mcp-tools.md", "../../docs/fr/reference/mcp-tools.md"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, line := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(line, "|") && strings.Contains(line, "`flow`") {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: `flow` is not in the table of the tools", f)
		}
	}
}

// Live, a comparison made when the collection has been silent for more than an hour is refused with its reason, and says since when.
func TestFlowToolSaysThatTheCollectionHasBeenSilent(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	b.collect(140)
	b.clk.Advance(3 * time.Hour)
	out := b.run("flow", `{"level":"topics","vs":"-2h"}`)
	c, _ := out["compare"].(map[string]any)
	if c == nil || !strings.Contains(c["none"].(string), "silent") || c["last_read"] == nil || c["nodes"] != nil {
		t.Fatalf("compare: %v", out["compare"])
	}
}

func TestFlowToolGivesTheReplicationLinks(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	b.collect(140)
	if plain := b.run("flow", `{"level":"topics"}`); plain["replication_links"] != nil {
		t.Errorf("replication_links without asking: %v", plain["replication_links"])
	}
	res := b.run("flow", `{"replication":true,"broker":1}`)
	links, _ := res["replication_links"].([]any)
	if len(links) == 0 || res["replication_basis"] == nil {
		t.Fatalf("replication: %v", res)
	}
	for _, l := range links {
		m := l.(map[string]any)
		if m["kind"] != "broker" || m["partitions"] == nil || (m["from"] != "1" && m["to"] != "1") {
			t.Errorf("a link that does not touch broker 1: %v", m)
		}
	}
}
