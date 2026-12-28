package collector

import (
	"context"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"koncierge/internal/brokermetrics"
)

// The recordings are the real answers of a broker (KRaft combined mode) of Kafka 3.9.2 and of
// Kafka 4.4.0, with a producer and a consumer at work, ten seconds apart
// (internal/brokermetrics/testdata).

func recordedBroker(t *testing.T, file string, at time.Time) (brokermetrics.Sample, string) {
	t.Helper()
	data, err := os.ReadFile("../brokermetrics/testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(data) }))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	host, port, _ := net.SplitHostPort(u.Host)
	n, _ := strconv.Atoi(port)
	s, err := brokermetrics.NewPrometheus(brokermetrics.Options{}).Read(context.Background(), brokermetrics.Endpoint{Host: host, Port: n})
	if err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	s.At = at
	return s, string(data)
}

// pageValue finds the value of a series by its exact name and labels in a page.
func pageValue(t *testing.T, page, series string) float64 {
	t.Helper()
	for _, line := range strings.Split(page, "\n") {
		if rest, ok := strings.CutPrefix(line, series+" "); ok {
			f, err := strconv.ParseFloat(strings.TrimSpace(rest), 64)
			if err != nil {
				t.Fatal(err)
			}
			return f
		}
	}
	t.Fatalf("no series %s", series)
	return 0
}

// What Koncierge says of a broker is what the agent said: the rate of a counter is the difference
// of two answers over the time between them, and a gauge is the number of the page.
func TestTheValuesOfARecordedBrokerAreWhatItsAgentSaid(t *testing.T) {
	for _, v := range []string{"kafka39", "kafka44"} {
		t0 := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
		a, pa := recordedBroker(t, v+"-prom-ours-a.txt", t0)
		b, pb := recordedBroker(t, v+"-prom-ours-b.txt", t0.Add(10*time.Second))
		vals := brokerValues(a, b, false)
		for metric, series := range map[brokermetrics.Metric]string{
			brokermetrics.BytesIn: "koncierge_broker_bytes_in_total", brokermetrics.BytesOut: "koncierge_broker_bytes_out_total", brokermetrics.MessagesIn: "koncierge_broker_messages_in_total",
		} {
			want := (pageValue(t, pb, series) - pageValue(t, pa, series)) / 10
			if got := vals[metric]; got != want || got <= 0 {
				t.Errorf("%s %s: %v, the agent says %v", v, metric, got, want)
			}
		}
		for metric, series := range map[brokermetrics.Metric]string{
			brokermetrics.NetworkIdle: "koncierge_broker_network_idle_ratio", brokermetrics.HeapUsed: "koncierge_broker_heap_used_bytes", brokermetrics.ProcessCPU: "koncierge_broker_process_cpu_ratio",
		} {
			if got, want := vals[metric], pageValue(t, pb, series); got != want {
				t.Errorf("%s %s: %v, the agent says %v", v, metric, got, want)
			}
		}
		if got, want := vals[brokermetrics.ProduceP99], pageValue(t, pb, `koncierge_broker_request_time_p99_ms{request="Produce"}`); got != want {
			t.Errorf("%s produce p99: %v, the agent says %v", v, got, want)
		}
	}
}

// Kafka 3.9 has one counter for the pools of every thread of the JVM: on the recorded node, which is a
// broker and a controller, it climbs by about 2 a second at rest, and the ratio of the broker is
// that minus the pool of the controller. Kafka 4.x counts the broker's own pool, which needs nothing.
func TestTheIdleTimeOfARecordedCombinedNode(t *testing.T) {
	t0 := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	a, _ := recordedBroker(t, "kafka39-prom-ours-a.txt", t0)
	b, _ := recordedBroker(t, "kafka39-prom-ours-b.txt", t0.Add(10*time.Second))
	if !b.AllPools {
		t.Fatal("Kafka 3.9 has one counter for every pool")
	}
	raw := brokermetrics.Rates(a, b).Values[brokermetrics.RequestHandlerIdle]
	if raw < 1.6 || raw > 2.1 {
		t.Fatalf("the counter of the two pools climbs by %v a second", raw)
	}
	combined := brokerValues(a, b, true)[brokermetrics.RequestHandlerIdle]
	if combined != raw-1 || combined < 0.8 || combined > 1 {
		t.Errorf("a combined node: %v (the counter says %v)", combined, raw)
	}
	// A 3.9 node that is no controller has the counter of its pool alone; and a ratio is never over 1.
	if alone := brokerValues(a, b, false)[brokermetrics.RequestHandlerIdle]; alone != min(raw, 1) {
		t.Errorf("a broker alone: %v (the counter says %v)", alone, raw)
	}

	a, _ = recordedBroker(t, "kafka44-prom-ours-a.txt", t0)
	b, _ = recordedBroker(t, "kafka44-prom-ours-b.txt", t0.Add(10*time.Second))
	if b.AllPools {
		t.Fatal("Kafka 4.4 has the counter of the pool of the broker")
	}
	raw = brokermetrics.Rates(a, b).Values[brokermetrics.RequestHandlerIdle]
	for _, controller := range []bool{true, false} {
		if got := brokerValues(a, b, controller)[brokermetrics.RequestHandlerIdle]; got != raw || got < 0.5 || got > 1 {
			t.Errorf("Kafka 4.4, controller %v: %v (the counter says %v)", controller, got, raw)
		}
	}
}

func TestBrokerValuesAddTheDerivedMetrics(t *testing.T) {
	at := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	mk := func(at time.Time, total, failed float64) brokermetrics.Sample {
		return brokermetrics.Sample{At: at, Gauges: map[brokermetrics.Metric]float64{brokermetrics.OpenFDs: 930, brokermetrics.MaxFDs: 1000},
			Counters: map[brokermetrics.Metric]float64{brokermetrics.ProduceRequests: total, brokermetrics.ProduceFailed: failed}}
	}
	vals := brokerValues(mk(at, 0, 0), mk(at.Add(10*time.Second), 100, 30), false)
	if v := vals[brokermetrics.ProduceFailedRatio]; math.Abs(v-0.3) > 1e-9 {
		t.Errorf("share %v", v)
	}
	if v := vals[brokermetrics.FDUsedRatio]; math.Abs(v-0.93) > 1e-9 {
		t.Errorf("fds %v", v)
	}
	// 4 requests in 10 seconds: under the floor, no share.
	if _, ok := brokerValues(mk(at, 0, 0), mk(at.Add(10*time.Second), 4, 2), false)[brokermetrics.ProduceFailedRatio]; ok {
		t.Error("a share under the floor")
	}
}
