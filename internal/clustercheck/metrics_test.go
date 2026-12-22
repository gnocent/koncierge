package clustercheck

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	"context"

	"koncierge/internal/config"
)

const promPage = "# TYPE kafka_controller_kafkacontroller_activecontrollercount gauge\nkafka_controller_kafkacontroller_activecontrollercount 1\n"

func agentServer(t *testing.T, h http.HandlerFunc) (host string, port int) {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	u, _ := url.Parse(s.URL)
	p, _ := strconv.Atoi(u.Port())
	return u.Hostname(), p
}

func brokersAt(host string, extra ...string) []BrokerLine {
	out := []BrokerLine{{ID: 1, Address: net.JoinHostPort(host, "9092"), State: BrokerOK},
		{ID: 2, Address: net.JoinHostPort(host, "9092"), State: BrokerOK},
		{ID: 3, Address: net.JoinHostPort(host, "9092"), State: BrokerOK}}
	return out
}

// Two brokers share the agent that answers, the third is told by metrics.brokers to another one that says 503.
func TestMetricsPrometheus(t *testing.T) {
	host, port := agentServer(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, promPage) })
	_, bad := agentServer(t, func(w http.ResponseWriter, r *http.Request) { http.Error(w, "down", 503) })
	cfg := config.Cluster{Metrics: &config.Metrics{Source: config.MetricsPrometheus, Agent: config.Agent{Port: port},
		Brokers: map[int32]string{3: net.JoinHostPort(host, strconv.Itoa(bad))}}}
	got := Metrics(context.Background(), cfg, append(brokersAt(host), BrokerLine{ID: 4, State: BrokerFailed}))
	if len(got) != 3 {
		t.Fatalf("%+v", got)
	}
	for _, l := range got[:2] {
		if l.State != AgentOK || l.Metrics == 0 || l.Address == "" {
			t.Errorf("%+v", l)
		}
	}
	if got[2].State != AgentHTTPError || got[2].Cause != "HTTP 503" {
		t.Errorf("%+v", got[2])
	}
}

func TestMetricsNoMetricsAndClosedPort(t *testing.T) {
	host, port := agentServer(t, func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "hello 1\n") })
	cfg := config.Cluster{Metrics: &config.Metrics{Source: config.MetricsPrometheus, Agent: config.Agent{Port: port}}}
	if got := Metrics(context.Background(), cfg, brokersAt(host)[:1]); got[0].State != AgentNoMetrics {
		t.Errorf("%+v", got[0])
	}
	_, closed, _ := net.SplitHostPort(closedAddr(t))
	n, _ := strconv.Atoi(closed)
	cfg.Metrics.Port = n
	if got := Metrics(context.Background(), cfg, brokersAt(host)[:1]); got[0].State != AgentUnreachable || got[0].Cause == "" {
		t.Errorf("%+v", got[0])
	}
}

func TestMetricsJolokia(t *testing.T) {
	var method, path string
	host, port := agentServer(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		fmt.Fprint(w, "not json")
	})
	cfg := config.Cluster{Metrics: &config.Metrics{Source: config.MetricsJolokia, Agent: config.Agent{Port: port}}}
	got := Metrics(context.Background(), cfg, brokersAt(host)[:1])
	if method != http.MethodPost || path != "/jolokia/" {
		t.Errorf("%s %s", method, path)
	}
	if got[0].State != AgentUnreachable || got[0].Cause == "" {
		t.Errorf("%+v", got[0])
	}
	if Metrics(context.Background(), config.Cluster{}, brokersAt(host)) != nil {
		t.Error("no metrics section: nil expected")
	}
}
