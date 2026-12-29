package brokermetrics

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/clock"
)

// endpointOf turns the address of a test server into an endpoint.
func endpointOf(t testing.TB, srv *httptest.Server) Endpoint {
	t.Helper()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	host, port, _ := net.SplitHostPort(u.Host)
	n, _ := strconv.Atoi(port)
	return Endpoint{Scheme: u.Scheme, Host: host, Port: n, Timeout: 5 * time.Second}
}

// values are the numbers of a fake broker, by normalized metric: counters are
// cumulative, idle in nanoseconds.
type values map[Metric]float64

// healthy is a broker with all its metrics, KRaft combined style.
func healthy() values {
	return values{
		BytesIn: 1_000_000, BytesOut: 2_000_000, BytesRejected: 3, MessagesIn: 5000, ProduceFailed: 1, FetchFailed: 2,
		IsrShrinks: 4, IsrExpands: 5, LeaderElections: 6, UncleanLeaderElections: 7,
		RequestHandlerIdle: 9e9,
		RequestQueueSize:   2, NetworkIdle: 0.9, UnderReplicatedPartition: 0, OfflinePartitions: 0, ActiveController: 1,
		ProduceP99: 12, FetchConsumerP99: 250, FetchFollowerP99: 0, ProcessCPU: 0.25, HeapUsed: 3e8,
		ProduceRequests: 900, FetchRequests: 1200, OpenFDs: 240, MaxFDs: 524288,
		ProduceMean: 1.5, FetchConsumerMean: 12.25, FetchFollowerMean: 0.5,
		countKey(ProduceMean): 1000, countKey(FetchConsumerMean): 2000, countKey(FetchFollowerMean): 3000,
		ProduceQueueMean: 0.2, ProduceLocalMean: 1.1, ProduceRemoteMean: 0, ProduceResponseQueueMean: 0.05, ProduceSendMean: 0.1, ProduceThrottleMean: 0,
		countKey(ProduceQueueMean): 1000, countKey(ProduceLocalMean): 1000, countKey(ProduceRemoteMean): 1000,
		countKey(ProduceResponseQueueMean): 1000, countKey(ProduceSendMean): 1000, countKey(ProduceThrottleMean): 1000,
	}
}

// countKey is where a fake broker keeps the count that goes with a MeanOf metric.
func countKey(m Metric) Metric { return m + "#count" }

// since061 are the metrics of the 0.61, that a rules file of before does not export.
var since061 = []Metric{ProduceQueueMean, ProduceLocalMean, ProduceRemoteMean, ProduceResponseQueueMean, ProduceSendMean, ProduceThrottleMean}

func (v values) without(ms ...Metric) values {
	out := values{}
	for k, x := range v {
		out[k] = x
	}
	for _, m := range ms {
		delete(out, m)
	}
	return out
}

func (v values) with(m Metric, x float64) values {
	out := v.without()
	out[m] = x
	return out
}

// promPage writes the page of a jmx_exporter with the rules of Koncierge, or with
// the Kafka example of the project when upstream is true. Both pages carry other
// series, among them per-topic series that must not be mistaken for the totals.
func promPage(v values, upstream bool) string {
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	line("# HELP jvm_threads_current Current thread count of a JVM")
	line("# TYPE jvm_threads_current gauge")
	line("jvm_threads_current 93.0")
	for _, d := range catalog {
		x, ok := v[d.Metric]
		if !ok {
			continue
		}
		prefix := "koncierge_"
		if upstream {
			prefix = "kafka_"
			if d.Metric == ProcessCPU {
				continue // the example has no rule for it
			}
		}
		var src PromSource
		for _, s := range d.Prometheus {
			if strings.HasPrefix(s.Name, prefix) || (upstream && (strings.HasPrefix(s.Name, "jvm_") || strings.HasPrefix(s.Name, "process_"))) {
				src = s
				break
			}
		}
		if d.Kind == MeanOf {
			if upstream {
				continue // the example does not have them
			}
			c, hasCount := v[countKey(d.Metric)]
			if !hasCount {
				continue
			}
			for _, p := range []struct {
				src PromSource
				x   float64
			}{{d.Prometheus[0], x}, {d.CountPrometheus[0], c}} {
				for k, lv := range p.src.Labels { // a single label: request, or step
					line("%s{%s=%q} %s", p.src.Name, k, lv, strconv.FormatFloat(p.x, 'E', -1, 64))
				}
			}
			continue
		}
		labels := ""
		if len(src.Labels) > 0 {
			var kv []string
			for k, val := range src.Labels {
				kv = append(kv, fmt.Sprintf("%s=%q", k, val))
			}
			sort.Strings(kv)
			labels = "{" + strings.Join(kv, ",") + "}"
		}
		line("# TYPE %s untyped", src.Name)
		line("%s%s %s", src.Name, labels, strconv.FormatFloat(x, 'E', -1, 64))
		if d.Metric == BytesIn {
			// the series of a topic has the same name and one more label
			line(`%s{topic="orders"} 123456789`, src.Name)
		}
		if d.Metric == ProduceP99 {
			line(`%s{request="Metadata"} 99999`, src.Name)
		}
	}
	return b.String()
}

// jolokiaStyle is the way an agent answers.
type jolokiaStyle int

const (
	jolokia1      jolokiaStyle = iota // 1.x: the attribute of a single read is echoed as a string, an absent MBean is a 404 with a stack trace
	jolokia2                          // 2.x: the attribute is a list, an absent MBean is a 404 with error_type
	jolokia2Error                     // an absent MBean is a 200 whose value is an error object
)

// byMetric answers every read of a metric with the number of v, whichever its
// source.
func byMetric(v values) func(jolokiaRead) (float64, bool) {
	return func(r jolokiaRead) (float64, bool) {
		if r.count {
			x, ok := v[countKey(r.def.Metric)]
			return x, ok
		}
		x, ok := v[r.def.Metric]
		return x, ok
	}
}

// jolokiaAnswer writes the answer of an agent to the bulk request: for each read,
// value says the number it finds, or that the MBean does not exist.
func jolokiaAnswer(t testing.TB, body []byte, style jolokiaStyle, value func(jolokiaRead) (float64, bool)) []byte {
	t.Helper()
	var reqs []struct {
		Type      string
		MBean     string
		Attribute []string
	}
	if err := json.Unmarshal(body, &reqs); err != nil {
		t.Fatalf("the request is not a list of reads: %v", err)
	}
	if len(reqs) != len(jolokiaReads) {
		t.Fatalf("%d reads posted, want %d", len(reqs), len(jolokiaReads))
	}
	out := make([]map[string]any, len(reqs))
	for i, r := range jolokiaReads {
		if reqs[i].Type != "read" || reqs[i].MBean != r.MBean || len(reqs[i].Attribute) != 1 || reqs[i].Attribute[0] != r.Attribute {
			t.Fatalf("read %d is %+v, want %s %s", i, reqs[i], r.MBean, r.Attribute)
		}
		x, have := value(r)
		var attr any = reqs[i].Attribute
		if style == jolokia1 {
			attr = reqs[i].Attribute[0]
		}
		entry := map[string]any{"request": map[string]any{"type": "read", "mbean": r.MBean, "attribute": attr}}
		switch {
		case have:
			var val any = x
			if r.Path != "" {
				val = map[string]any{r.Path: x, "max": x * 2}
			}
			entry["value"] = map[string]any{r.Attribute: val}
			entry["status"] = 200
			entry["timestamp"] = 1793119346
		case style == jolokia2Error:
			entry["value"] = map[string]any{"error": "javax.management.InstanceNotFoundException: " + r.MBean}
			entry["status"] = 200
		case style == jolokia1:
			entry["status"] = 404
			entry["error"] = "javax.management.InstanceNotFoundException : " + r.MBean
			entry["error_type"] = "javax.management.InstanceNotFoundException"
			entry["stacktrace"] = "javax.management.InstanceNotFoundException: ...\n\tat java.management/..."
		default:
			entry["status"] = 404
			entry["error"] = r.MBean
			entry["error_type"] = "javax.management.InstanceNotFoundException"
			entry["error_type_jmx"] = "javax.management.InstanceNotFoundException"
			entry[".error"] = true
		}
		out[i] = entry
	}
	data, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// fakeProm serves a page at /metrics.
func fakeProm(t testing.TB, page func() string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/metrics" {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, page())
	}))
	t.Cleanup(srv.Close)
	return srv
}

// fakeJolokia serves an agent at /jolokia/.
func fakeJolokia(t testing.TB, v func() values, style jolokiaStyle) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/jolokia/" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("canonicalNaming") != "true" {
			http.Error(w, "canonicalNaming", http.StatusBadRequest)
			return
		}
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.Write(jolokiaAnswer(t, body, style, byMetric(v())))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// stepClock is a clock that moves only when told to.
type stepClock struct{ at atomic.Int64 }

func newStepClock(at time.Time) *stepClock {
	c := &stepClock{}
	c.at.Store(at.UnixNano())
	return c
}
func (c *stepClock) Now() time.Time                       { return time.Unix(0, c.at.Load()).UTC() }
func (c *stepClock) After(time.Duration) <-chan time.Time { return nil }
func (c *stepClock) advance(d time.Duration)              { c.at.Add(int64(d)) }

var _ clock.Clock = (*stepClock)(nil)
