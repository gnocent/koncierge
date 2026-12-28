package assistant

import (
	"context"
	"strings"
	"testing"
	"time"
)

// agentBench is a bench whose cluster reads the simulated agents of its brokers and of its
// hosts: broker 3 and the host kafka-c are silent, broker 2 has no CPU, broker 4 is saturated.
func agentBench(t *testing.T) *bench {
	t.Helper()
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: agents\n    metrics: {sim: true}\n    hosts: {sim: true}\n  - id: plain\n    sim: small\n")
	ctx := context.Background()
	for i := 0; i < 36; i++ { // thirty-six minutes: a trend compares 15 minutes with the 15 before
		for _, c := range b.reg.List() {
			c.Collector().CollectTopology(ctx)
			c.Collector().CollectOffsets(ctx)
			c.Collector().CollectBrokerAgents(ctx)
			c.Collector().CollectHostAgents(ctx)
		}
		b.clk.Advance(time.Minute)
	}
	return b
}

func metricsOf(m map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	items, _ := m["metrics"].([]any)
	for _, it := range items {
		row := it.(map[string]any)
		name := row["metric"].(string)
		if item, _ := row["item"].(string); item != "" {
			name += "@" + item
		}
		out[name] = row
	}
	return out
}

func TestTheToolGivesTheMetricsOfABroker(t *testing.T) {
	b := agentBench(t)
	m := b.run("broker_metrics", `{"cluster":"demo","broker":1}`)
	if m["answering"] != true || m["source"] != "prometheus" || !strings.HasSuffix(m["link"].(string), "/c/demo/b/1") || m["controller"] != true {
		t.Fatalf("%+v", m)
	}
	got := metricsOf(m)
	for _, name := range []string{"bytes_in", "bytes_out", "messages_in", "request_handler_idle", "network_idle", "produce_p99_ms", "process_cpu", "heap_used_bytes", "active_controller"} {
		row := got[name]
		if row == nil || row["value"] == nil || row["unit"] == nil {
			t.Errorf("%s: %+v", name, row)
		}
	}
	// A rate worked out of the counters, in the unit of the metric, with its trend.
	if v := got["bytes_in"]["value"].(float64); v < 0 || got["bytes_in"]["avg_15m"] == nil || got["bytes_in"]["trend"] == nil {
		t.Errorf("bytes_in: %+v", got["bytes_in"])
	}
	// The idle time of a voter of the simulated quorum is a ratio, not the two pools it adds up.
	if idle := got["request_handler_idle"]["value"].(float64); idle <= 0.5 || idle > 1 {
		t.Errorf("idle %v", idle)
	}
	// A broker that is not a controller has no controller metrics: said, not invented.
	m = b.run("broker_metrics", `{"cluster":"demo","broker":2}`)
	if got := metricsOf(m); got["active_controller"] != nil || got["process_cpu"] != nil {
		t.Errorf("broker 2: %+v", got)
	}
	if lacks, _ := m["missing_from_the_agent"].([]any); len(lacks) != 1 || lacks[0] != "process_cpu" {
		t.Errorf("what broker 2 lacks: %v", m["missing_from_the_agent"])
	}
	// Broker 4 is saturated.
	m = b.run("broker_metrics", `{"cluster":"demo","broker":4}`)
	if idle := metricsOf(m)["request_handler_idle"]["value"].(float64); idle > 0.1 {
		t.Errorf("broker 4: idle %v", idle)
	}
}

func TestTheToolSaysThatASilentAgentIsSilent(t *testing.T) {
	b := agentBench(t)
	m := b.run("broker_metrics", `{"cluster":"demo","broker":3}`)
	if m["answering"] != false || m["error"] == nil || m["silent_since"] == nil || m["note"] == nil {
		t.Errorf("%+v", m)
	}
	h := b.run("broker_metrics", `{"cluster":"demo","host":"kafka-c"}`)
	if h["answering"] != false || h["error"] == nil || h["brokers"] == nil {
		t.Errorf("%+v", h)
	}
	// No address, no credential, no URL in what the model reads.
	for _, ans := range []map[string]any{m, h} {
		text := ans["error"].(string)
		if strings.Contains(text, "@") || strings.Contains(text, "password") {
			t.Errorf("a secret in %q", text)
		}
	}
}

func TestTheToolGivesTheMetricsOfAHost(t *testing.T) {
	b := agentBench(t)
	m := b.run("broker_metrics", `{"cluster":"demo","host":"kafka-b"}`)
	if m["answering"] != true || !strings.HasSuffix(m["link"].(string), "/c/demo/m/kafka-b") {
		t.Fatalf("%+v", m)
	}
	got := metricsOf(m)
	for _, name := range []string{"cpu_busy", "memory_used_ratio", "fs_used_ratio@/", "fs_used_ratio@/data/broker-5", "disk_written_bytes@nvme0n1", "net_receive_bytes@eth0"} {
		if got[name] == nil || got[name]["value"] == nil {
			t.Errorf("%s: %+v", name, got[name])
		}
	}
	// A file system of this host is nearly full.
	if used := got["fs_used_ratio@/data/broker-5"]["value"].(float64); used < 0.9 {
		t.Errorf("used %v", used)
	}
	if _, ok := got["cpu_busy_seconds"]; ok {
		t.Error("the raw seconds are not a metric")
	}
}

func TestTheToolSaysSoWhenThereAreNoAgents(t *testing.T) {
	b := agentBench(t)
	for _, args := range []string{`{"cluster":"plain","broker":1}`, `{"cluster":"plain","host":"kafka-a"}`} {
		m := b.run("broker_metrics", args)
		if m["state"] != "none" || m["problem"] == nil {
			t.Errorf("%s: %+v", args, m)
		}
	}
}

func TestTheToolWantsABrokerOrAHost(t *testing.T) {
	b := agentBench(t)
	for _, args := range []string{`{"cluster":"demo"}`, `{"cluster":"demo","broker":1,"host":"kafka-a"}`} {
		if _, err := b.cat.Run(context.Background(), b.env(operator), "broker_metrics", []byte(args)); err == nil {
			t.Errorf("%s accepted", args)
		}
	}
	if _, err := b.cat.Run(context.Background(), b.env(operator), "broker_metrics", []byte(`{"cluster":"demo","broker":99}`)); err == nil {
		t.Error("an unknown broker")
	}
	if _, err := b.cat.Run(context.Background(), b.env(operator), "broker_metrics", []byte(`{"cluster":"demo","host":"nowhere"}`)); err == nil {
		t.Error("an unknown host")
	}
}

// The problems of the agents are in the status of the cluster, the objects named, and a
// broker's detail lists those that name it.
func TestTheProblemsOfTheAgentsAreInTheStatus(t *testing.T) {
	b := agentBench(t)
	st := b.run("cluster_status", `{"cluster":"demo"}`)
	kinds := map[string]string{}
	for _, it := range st["problems"].([]any) {
		p := it.(map[string]any)
		kinds[p["kind"].(string)] = p["severity"].(string)
	}
	// The disks of Kafka are told in the name of the broker (disk_full); the simulator has no file system outside Kafka that is full.
	want := map[string]string{"agent_silent": "warn", "host_agent_silent": "warn", "request_threads_saturated": "severe", "disk_full": "warn"}
	for k, sev := range want {
		if kinds[k] != sev {
			t.Errorf("%s: %q (want %q) among %v", k, kinds[k], sev, kinds)
		}
	}
	d := b.run("broker_detail", `{"cluster":"demo","broker":4}`)
	found := false
	for _, it := range d["problems"].([]any) {
		if it.(map[string]any)["kind"] == "request_threads_saturated" {
			found = true
		}
	}
	if !found {
		t.Errorf("broker 4: %v", d["problems"])
	}
}

// The tool is one of those offered to the comments on the alerts: it reads, and says no secret.
func TestTheToolIsOfferedToTheCommentsOnAlerts(t *testing.T) {
	cat := New(nil)
	for _, tool := range cat.reading {
		if tool.Name == "broker_metrics" {
			return
		}
	}
	t.Error("broker_metrics is not among the reading tools")
}
