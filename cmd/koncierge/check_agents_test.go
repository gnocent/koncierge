package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"

	"koncierge/internal/config"
	"koncierge/internal/source"
)

// A real answer of a jmx_exporter (Kafka 4.4.0, our rules), served as an agent.
func brokerPage(t *testing.T, without ...string) http.Handler {
	t.Helper()
	data, err := os.ReadFile("../../internal/brokermetrics/testdata/kafka44-prom-ours-a.txt")
	if err != nil {
		t.Fatal(err)
	}
	page := string(data)
	for _, name := range without {
		var kept []string
		for _, line := range strings.Split(page, "\n") {
			if !strings.HasPrefix(line, name) && !strings.HasPrefix(line, "# HELP "+name) && !strings.HasPrefix(line, "# TYPE "+name) {
				kept = append(kept, line)
			}
		}
		page = strings.Join(kept, "\n")
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, page) })
}

func hostOf(srv *httptest.Server) string { return strings.TrimPrefix(srv.URL, "http://") }

// The agents of the brokers are tried among the lines of the cluster: how many answer, which
// do not and why, and the metrics that are absent, by name.
func TestCheckTriesTheAgentsOfTheBrokers(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(3), kfake.SeedTopics(1, "t"))
	if err != nil {
		t.Fatal(err)
	}
	defer fc.Close()
	whole := httptest.NewServer(brokerPage(t))
	defer whole.Close()
	noCPU := httptest.NewServer(brokerPage(t, "koncierge_broker_process_cpu_ratio"))
	defer noCPU.Close()
	silent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no", http.StatusServiceUnavailable) }))
	defer silent.Close()
	// kfake numbers its nodes 0, 1 and 2.
	code, out := checkRun(t, fmt.Sprintf(`  - id: agents
    bootstrap: [%s]
    metrics:
      source: prometheus
      port: 1
      brokers: {0: "%s", 1: "%s", 2: "%s"}
`, fc.ListenAddrs()[0], hostOf(whole), hostOf(noCPU), hostOf(silent)))
	if code != 1 {
		t.Fatalf("a silent agent fails the check: exit %d\n%s", code, out)
	}
	for pattern, what := range map[string]string{
		`(?m)^  failed +broker metrics +2 of 3 answer \(prometheus\); silent: broker 2 \(HTTP 503 Service Unavailable\) \(`: "the count, the silent agent and why",
		`(?m)^  partial: broker metrics: process_cpu is absent from the answer of brokers 1$`:                               "the metric that is absent, by name",
		`(?s)size: .*broker metrics .*partial: broker metrics`:                                                              "the lines after the cost of a cycle",
	} {
		if !regexp.MustCompile(pattern).MatchString(out) {
			t.Errorf("no line for %s in\n%s", what, out)
		}
	}
	// No secret and no address with a password in what it writes.
	if strings.Contains(out, "@") {
		t.Errorf("an address with credentials?\n%s", out)
	}

	// When all of them answer, the check passes; a cluster that declares nothing has no line.
	all := httptest.NewServer(brokerPage(t))
	defer all.Close()
	code, out = checkRun(t, fmt.Sprintf(`  - id: agents
    bootstrap: [%s]
    metrics: {source: prometheus, port: 1, brokers: {0: "%s", 1: "%s", 2: "%s"}}
`, fc.ListenAddrs()[0], hostOf(all), hostOf(all), hostOf(all)))
	if code != 0 || !regexp.MustCompile(`(?m)^  ok +broker metrics +3 of 3 answer \(prometheus\) \(`).MatchString(out) || strings.Contains(out, "partial: broker metrics") {
		t.Errorf("exit %d\n%s", code, out)
	}
	code, plain := checkRun(t, fmt.Sprintf("  - id: agents\n    bootstrap: [%s]\n", fc.ListenAddrs()[0]))
	if code != 0 || strings.Contains(plain, "metrics") && strings.Contains(plain, "broker metrics") {
		t.Errorf("exit %d\n%s", code, plain)
	}
}

// The node_exporter of the hosts is tried the same way.
func TestCheckTriesTheAgentsOfTheHosts(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(2), kfake.SeedTopics(1, "t"))
	if err != nil {
		t.Fatal(err)
	}
	defer fc.Close()
	page, err := os.ReadFile("../../internal/hostmetrics/testdata/node-exporter-a.txt")
	if err != nil {
		t.Fatal(err)
	}
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(page) }))
	defer node.Close()
	// The two brokers announce 127.0.0.1: a single host, which the map splits in two.
	code, out := checkRun(t, fmt.Sprintf(`  - id: hosts
    bootstrap: [%s]
    hosts:
      map: {0: kafka-a, 1: kafka-b}
      names: {kafka-a: "%s", kafka-b: "127.0.0.1:1"}
`, fc.ListenAddrs()[0], hostOf(node)))
	if code != 1 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	if !regexp.MustCompile(`(?m)^  failed +host metrics +1 of 2 answer \(node_exporter\); silent: host kafka-b \(.+\) \(`).MatchString(out) {
		t.Errorf("no line for the hosts in\n%s", out)
	}
}

// A delay that ran out is not a stop: agents that do not answer before it are said silent, with that
// reason, and the check does not claim to have no broker to read.
func TestCheckSaysSilentTheAgentsThatDoNotAnswerBeforeTheDeadline(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(20 * time.Second):
		}
	}))
	defer srv.Close()
	addr := hostOf(srv)
	cfg := config.Cluster{
		ID:      "slow",
		Metrics: &config.Metrics{Source: config.MetricsPrometheus, Agent: config.Agent{Port: 1}, Brokers: map[int32]string{0: addr, 1: addr}},
		Hosts:   config.Hosts{Agent: config.Agent{Port: 9100}, Map: map[int32]string{0: "kafka-a", 1: "kafka-b"}, Names: map[string]string{"kafka-a": addr, "kafka-b": addr}},
	}
	topo := &source.Topology{Brokers: []source.Broker{{ID: 0, Host: "127.0.0.1", Port: 9092}, {ID: 1, Host: "127.0.0.1", Port: 9093}}}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	var out bytes.Buffer
	if checkAgents(ctx, cfg, topo, &out) {
		t.Error("agents that do not answer pass the check")
	}
	got := out.String()
	for _, pattern := range []string{
		`(?m)^  failed +broker metrics +0 of 2 answer \(prometheus\); silent: broker 0 \(.*deadline.*\), broker 1 \(`,
		`(?m)^  failed +host metrics +0 of 2 answer \(node_exporter\); silent: host kafka-a \(.*deadline.*\), host kafka-b \(`,
	} {
		if !regexp.MustCompile(pattern).MatchString(got) {
			t.Errorf("no match for %s in\n%s", pattern, got)
		}
	}
	if strings.Contains(got, "to read") {
		t.Errorf("the check claims to have nothing to read:\n%s", got)
	}
}
