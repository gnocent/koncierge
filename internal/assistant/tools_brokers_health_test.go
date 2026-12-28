package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// The tool says what the screen reads: the last column of /neighbours and the disks of /saturation, and nothing for what
// is not measured.
func TestTheToolGivesTheHealthOfABroker(t *testing.T) {
	b := agentBench(t)
	d := b.run("broker_detail", `{"cluster":"demo","broker":1}`)
	n, _ := d["neighbours"].(map[string]any)
	if n == nil || n["scope"] == nil || n["written_bytes_per_s"] == nil {
		t.Fatalf("neighbours: %v %v", d["neighbours"], d["neighbours_unavailable"])
	}
	_, raw, _ := b.srv.Call(context.Background(), operator, "GET", "/api/v1/clusters/demo/brokers/1/neighbours", nil)
	var r struct {
		Written []map[string]any `json:"written"`
	}
	json.Unmarshal(raw, &r)
	if got, want := fmt.Sprint(n["written_bytes_per_s"]), fmt.Sprint(r.Written[len(r.Written)-1]); got != want {
		t.Errorf("written: %s, the screen has %s", got, want)
	}
	p, _ := d["disk_pace"].(map[string]any)
	if p == nil || p["used_pct"] == nil {
		t.Fatalf("disk_pace: %v %v", d["disk_pace"], d["disk_pace_unavailable"])
	}
	// Half an hour of readings: no pace of a day, and not a pace of 0.
	for _, k := range []string{"taken_pct_per_day", "full_at_day"} {
		if _, ok := p[k]; ok {
			t.Errorf("%s: %v", k, p[k])
		}
	}
	h := b.run("broker_metrics", `{"cluster":"demo","host":"kafka-a"}`)
	if l, _ := h["disk_pace"].([]any); len(l) == 0 || l[0].(map[string]any)["disk"] == nil {
		t.Errorf("host disk_pace: %v %v", h["disk_pace"], h["disk_pace_unavailable"])
	}
	if old := b.run("broker_detail", `{"cluster":"demo","broker":1,"at":"-5m"}`); old["disk_pace"] != nil || old["disk_pace_unavailable"] == nil {
		t.Errorf("past: %v", old["disk_pace"])
	}
}

// The changes come only when asked, with written dates.
func TestTheToolGivesTheChangesOfABroker(t *testing.T) {
	b, s := lostBench(t)
	ctx := context.Background()
	c, _ := b.reg.Get("prod")
	b.collect(2)
	if err := s.SetBrokerConfig(2, "num.partitions", "17"); err != nil {
		t.Fatal(err)
	}
	s.BrokerDown(2)
	b.collect(2)
	s.BrokerUp(2)
	b.collect(2)
	c.Collector().CollectTopology(ctx)
	if d := b.run("broker_detail", `{"broker":2}`); d["changes"] != nil {
		t.Errorf("not asked: %v", d["changes"])
	}
	d := b.run("broker_detail", `{"broker":2,"changes":true,"from":"-1h"}`)
	ch, _ := d["changes"].(map[string]any)
	if ch == nil {
		t.Fatalf("%v", d["changes_unavailable"])
	}
	kinds := map[string]bool{}
	list, _ := ch["list"].([]any)
	for _, it := range list {
		m := it.(map[string]any)
		kinds[m["kind"].(string)] = true
		if from, ok := m["from"].(string); !ok || !strings.Contains(from, "T") {
			t.Errorf("date: %v", m["from"])
		}
	}
	if !kinds["stop"] || ch["total"] == nil {
		t.Errorf("changes: %v", ch)
	}
	if _, err := b.try("broker_detail", `{"broker":2,"from":"-1h"}`); err == nil || !strings.Contains(err.Error(), "changes=true") {
		t.Errorf("from without changes: %v", err)
	}
}
