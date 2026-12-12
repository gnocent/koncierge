package assistant

import (
	"context"
	"encoding/json"
	"time"

	"koncierge/internal/store"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// list_groups on the preset retard: the groups by priority, by slope, by state, with the slope and the hour they empty at.
func TestListGroupsOfTheRetardPreset(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: retard\n")
	b.collect(12)
	groups := func(args string) []any {
		t.Helper()
		g, _ := b.run("list_groups", args)["groups"].([]any)
		return g
	}
	byName := func(list []any, name string) map[string]any {
		for _, g := range list {
			if m := g.(map[string]any); m["name"] == name {
				return m
			}
		}
		return nil
	}
	prio := groups(`{"sort":"priority","limit":50}`)
	names := names(prio, "name")
	pos := func(n string) int { return slices.Index(names, n) }
	if pos("ledger-writer") < 0 || pos("ledger-writer") > pos("reindex-nightly") || pos("reindex-nightly") > pos("pricing-feed") {
		t.Errorf("priority: %v", names)
	}
	l := byName(prio, "ledger-writer")
	cu, _ := l["catch_up"].(map[string]any)
	if l["class"] != "to_deal_with" || cu["trend"] != "rising" || cu["net_pct"].(float64) <= 0 {
		t.Errorf("ledger-writer: %v", l)
	}
	d := byName(prio, "reindex-nightly")
	dc, _ := d["catch_up"].(map[string]any)
	if d["class"] != "draining" || dc["trend"] != "falling" || dc["net_pct"].(float64) >= 0 || dc["drains_at"] == nil || dc["drain_s"] == nil {
		t.Errorf("reindex-nightly: %v", d)
	}
	// The hour it empties at counts from the reading of the offsets that the figures stand on, not from another date.
	var served struct {
		OffsetsAt int64 `json:"offsets_at"`
	}
	b.apiGet("/clusters/demo/groups?limit=1", &served)
	at, err := time.Parse(time.RFC3339, dc["drains_at"].(string))
	want := time.UnixMilli(served.OffsetsAt).Add(time.Duration(dc["drain_s"].(float64) * float64(time.Second)))
	if err != nil || served.OffsetsAt == 0 || at.Sub(want).Abs() > time.Second {
		t.Errorf("drains_at %v is not the reading of the offsets (%d) plus drain_s %v", dc["drains_at"], served.OffsetsAt, dc["drain_s"])
	}
	if p := byName(prio, "pricing-feed"); p["class"] != nil || p["catch_up"] == nil {
		t.Errorf("a healthy group has a slope and no class: %v", p)
	}
	if c := byName(prio, "connect-warehouse-sink"); c["nature"] != nil && c["nature"] != "connect" {
		t.Errorf("nature: %v", c)
	}
	for _, g := range groups(`{"trend":"falling","limit":50}`) {
		if g.(map[string]any)["catch_up"].(map[string]any)["trend"] != "falling" {
			t.Errorf("trend=falling: %v", g)
		}
	}
	if got := names2(groups(`{"state":"Reconciling"}`)); !slices.Equal(got, []string{"reconciling-app"}) {
		t.Errorf("state=Reconciling: %v", got)
	}
	if got := names2(groups(`{"state":"Unknown"}`)); !slices.Equal(got, []string{"legacy-importer"}) {
		t.Errorf("state=Unknown: %v", got)
	}
	ret := groups(`{"sort":"retention","limit":3}`)
	if r := ret[0].(map[string]any); r["name"] != "session-export" || r["retention_left"].(map[string]any)["at_the_earliest_in_s"] == nil {
		t.Errorf("retention: %v", ret[0])
	}
}

func names2(list []any) []string { return names(list, "name") }

// The states of the guide and of the tool are those of the list of groups of the API: its enumeration, and the server's own list.
func TestTheGuideListsEveryStateOfTheServer(t *testing.T) {
	raw, err := os.ReadFile("../api/openapi/domains/groups.yaml")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?s)- name: state\n\s+in: query.*?enum: \[([^\]]*)\]`).FindStringSubmatch(string(raw))
	if m == nil {
		t.Fatal("the enumeration of the states is not in groups.yaml")
	}
	var want []string
	for _, s := range strings.Split(m[1], ",") {
		want = append(want, strings.TrimSpace(s))
	}
	if !slices.Equal(want, groupStates) {
		t.Errorf("the guide says %v, the API %v", groupStates, want)
	}
	for _, tool := range New(nil).Tools() {
		if tool.Name == "list_groups" && !strings.Contains(tool.Params["properties"].(map[string]any)["state"].(map[string]any)["description"].(string), "Unknown") {
			t.Error("list_groups does not say Unknown")
		}
	}
}

func TestGroupDetailAndAlertsOfTheRetardPreset(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: retard\n")
	b.collect(12)
	d := b.run("group_detail", `{"group":"ledger-writer"}`)
	cu, _ := d["catch_up"].(map[string]any)
	if d["class"] != "to_deal_with" || cu["trend"] != "rising" || cu["rising_since"] == nil || d["retention_left"] == nil {
		t.Errorf("group_detail: %v", d)
	}
	if c, ok := d["coincides_with"].(map[string]any); ok && c["note"] == nil {
		t.Errorf("a coincidence carries its note: %v", c)
	}
	if e := b.run("group_detail", `{"group":"reindex-nightly"}`); e["class"] != "draining" || e["coincides_with"] != nil {
		t.Errorf("a group that drains is not to deal with and has no context: %v", e)
	}
	a := store.Alert{Cluster: "demo", ID: "g", Kind: "growing_lag", Severity: "warn", Subject: "g", Items: []string{"ledger-writer"}, Total: 1, Since: 1}
	if err := b.st.PutAlert(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	if _, err := b.st.EnsureEpisode(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	// The list of the alerts reads the memo of the fleet (the pass of the alerts), it does not make the diagnosis again.
	b.reg.FillFleet(context.Background())
	al := b.run("alerts", `{"cluster":"demo"}`)["items"].([]any)
	if len(al) != 1 {
		t.Fatalf("alerts: %v", al)
	}
	now, _ := al[0].(map[string]any)["lag_now"].([]any)
	if len(now) != 1 || now[0].(map[string]any)["group"] != "ledger-writer" || now[0].(map[string]any)["trend"] != "rising" {
		t.Errorf("lag_now: %v", al[0])
	}
	// One name for the time to empty everywhere: drain_s (the catch-up, the problems, the alerts), never drains_in_s or in_s.
	if raw, _ := json.Marshal(al); strings.Contains(string(raw), "drains_in_s") || strings.Contains(string(raw), `"in_s"`) {
		t.Errorf("a second name for the time to empty: %s", raw)
	}
}
