package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/auth"
)

func checkNames(t *testing.T, out map[string]any) map[string]bool {
	t.Helper()
	got := map[string]bool{}
	list, _ := out["findings"].([]any)
	for _, f := range list {
		got[f.(map[string]any)["check"].(string)] = true
	}
	return got
}

// config_checks answers what the route answers: a broker that holds another value than its peers is a finding.
func TestConfigChecksTool(t *testing.T) {
	b, sim := lostBench(t)
	if err := sim.SetBrokerConfig(2, "num.partitions", "17"); err != nil {
		t.Fatal(err)
	}
	c, _ := b.reg.Get("prod")
	c.Collector().CollectTopology(context.Background())
	out := b.run("config_checks", `{"cluster":"prod"}`)
	if got := checkNames(t, out); !got["broker_config_differs"] {
		t.Fatalf("findings %v in %v", got, out)
	}
	if out["cluster"] != "prod" || out["skipped"] == nil || out["link"] == nil {
		t.Errorf("answer: %v", out)
	}
	if link, _ := out["link"].(string); !strings.HasSuffix(link, "/c/prod/checks") {
		t.Errorf("link %v does not open the checks screen", out["link"])
	}
	for _, f := range out["findings"].([]any) {
		m := f.(map[string]any)
		if m["check"] == "broker_config_differs" && (m["key"] != "num.partitions" || m["values"] == nil || m["of"] == nil) {
			t.Errorf("structured fields missing: %v", m)
		}
	}
}

// config_checks says the topic of a family that keeps another retention, on the preset checks.
func TestConfigChecksToolFamilyOutlier(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: c\n    sim: checks\n")
	b.collect(4)
	out := b.run("config_checks", `{"cluster":"c"}`)
	got := checkNames(t, out)
	if !got["family_outlier"] || !got["broker_config_differs"] {
		t.Fatalf("findings %v in %v", got, out)
	}
}

// morning_check lists the clusters the caller sees and no other, and refuses one it does not see as an unknown cluster.
func TestMorningCheckTool(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: a\n    sim: small\n  - id: b\n    sim: small\n")
	b.collect(4)
	out := b.run("morning_check", `{}`)
	if list, _ := out["clusters"].([]any); len(list) != 2 || out["clusters_total"] != 2.0 {
		t.Fatalf("operator: %v", out)
	}
	one := b.run("morning_check", `{"cluster":"b"}`)
	list, _ := one["clusters"].([]any)
	if len(list) != 1 {
		t.Fatalf("one cluster: %v", one)
	}
	c := list[0].(map[string]any)
	if cfg, _ := c["config"].(map[string]any); cfg == nil || cfg["severe"] == nil {
		t.Errorf("config counts: %v", c)
	}
	reader := auth.User{Name: "bob", Role: auth.RoleNone, Clusters: map[string]auth.Role{"a": auth.RoleReader}}
	seen, err := b.cat.Run(context.Background(), b.env(reader), "morning_check", json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(seen), `"id":"a"`) || strings.Contains(string(seen), `"id":"b"`) {
		t.Errorf("reader sees %s", seen)
	}
	if _, err := b.cat.Run(context.Background(), b.env(reader), "morning_check", json.RawMessage(`{"cluster":"b"}`)); err == nil {
		t.Error("a cluster the caller does not see was answered")
	}
}

// config_checks bounds the findings (the most severe first) and the checks skipped, and says how many there are; it
// no longer takes a date.
func TestConfigChecksToolBounded(t *testing.T) {
	var findings, skipped []any
	for i := 0; i < 40; i++ {
		sev := "info"
		if i >= 35 {
			sev = "severe"
		}
		findings = append(findings, map[string]any{"severity": sev, "n": i})
		skipped = append(skipped, map[string]any{"n": i})
	}
	out := map[string]any{"findings": findings, "skipped": skipped}
	boundChecks(out)
	f := out["findings"].([]any)
	if len(f) != checkListMax || out["findings_total"] != 40 || len(out["skipped"].([]any)) != checkListMax || out["skipped_total"] != 40 {
		t.Fatalf("answer: %v", out)
	}
	if f[0].(map[string]any)["n"] != 35 || f[4].(map[string]any)["n"] != 39 || f[5].(map[string]any)["n"] != 0 {
		t.Errorf("order: %v", f[:6])
	}
	if _, has := checkTools()[0].Params["properties"].(map[string]any)["at"]; has {
		t.Error("config_checks still takes at")
	}
}
