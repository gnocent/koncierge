//go:build bench

package recette

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	cpb "go.opentelemetry.io/proto/otlp/common/v1"
	mpb "go.opentelemetry.io/proto/otlp/metrics/v1"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

// The criteria 4 and 5 of the v9 on real brokers and real agents, played by recette/pass-collect.sh (the bench and the
// oracle are in collect_bench_test.go):
//   - the metrics that Koncierge normalizes from the jmx_exporter and from Jolokia, and the metrics of the hosts from
//     the node_exporter, equal what the agents say when they are asked directly, to the window of the reading;
//   - they leave by OTLP and to Elasticsearch with the values that the API gives;
//   - an agent that stops is a problem and a failed line of koncierge check, and the partitions that fall out of sync
//     are the count that Kafka gives;
//   - an agent on https with a basic authentication is read, and a wrong password or a missing CA is told.
//
// The trials of the later steps of the v9 (the reading of __consumer_offsets, the events of the controller) are methods
// of colRun to call from TestCollectOnARealKafka, between its phases: see the comments there.

// colJol is the list of the attributes that the direct reading asks of Jolokia, and colSpecs the normalized metrics with
// where each agent has them (the first that exists is the one used) and how far Koncierge's figure may be from the agent's.
type colSpec struct {
	metric string
	kind   string // rate, idle or gauge
	prom   []string
	jol    []colJ
	tol    float64 // absolute, on top of 12 % of the value for a rate and of 10 % of the span for a gauge
}

const (
	colTopic   = "kafka.server:type=BrokerTopicMetrics,name="
	colReplica = "kafka.server:type=ReplicaManager,name="
	colCtrl    = "kafka.controller:type=KafkaController,name="
	colPool    = "kafka.server:type=KafkaRequestHandlerPool,name="
	colTotal   = "kafka.network:type=RequestMetrics,name=TotalTimeMs,request="
)

func colCount(prefix, name string) []colJ { return []colJ{{prefix + name, "Count", ""}} }
func colValue(mbean string) []colJ        { return []colJ{{mbean, "Value", ""}} }

var colSpecs = []colSpec{
	{"bytes_in", "rate", []string{"koncierge_broker_bytes_in_total"}, colCount(colTopic, "BytesInPerSec"), 3000},
	{"bytes_out", "rate", []string{"koncierge_broker_bytes_out_total"}, colCount(colTopic, "BytesOutPerSec"), 3000},
	{"bytes_rejected", "rate", []string{"koncierge_broker_bytes_rejected_total"}, colCount(colTopic, "BytesRejectedPerSec"), 1},
	{"messages_in", "rate", []string{"koncierge_broker_messages_in_total"}, colCount(colTopic, "MessagesInPerSec"), 15},
	{"produce_failed", "rate", []string{"koncierge_broker_produce_failed_total"}, colCount(colTopic, "FailedProduceRequestsPerSec"), 0.05},
	{"fetch_failed", "rate", []string{"koncierge_broker_fetch_failed_total"}, colCount(colTopic, "FailedFetchRequestsPerSec"), 0.05},
	{"isr_shrinks", "rate", []string{"koncierge_broker_isr_shrinks_total"}, colCount(colReplica, "IsrShrinksPerSec"), 0.05},
	{"isr_expands", "rate", []string{"koncierge_broker_isr_expands_total"}, colCount(colReplica, "IsrExpandsPerSec"), 0.05},
	{"unclean_leader_elections", "rate", []string{"koncierge_broker_unclean_leader_elections_total"}, colCount("kafka.controller:type=ControllerStats,name=", "UncleanLeaderElectionsPerSec"), 0.05},
	{"request_handler_idle", "idle", []string{`koncierge_broker_request_handler_idle_ns_total{pool="broker"}`, `koncierge_broker_request_handler_idle_ns_total{pool="all"}`},
		[]colJ{{colPool + "BrokerRequestHandlerAvgIdlePercent", "Count", ""}, {colPool + "RequestHandlerAvgIdlePercent", "Count", ""}}, 0.06},
	{"request_queue_size", "gauge", []string{"koncierge_broker_request_queue_size"}, colValue("kafka.network:type=RequestChannel,name=RequestQueueSize"), 3},
	{"network_idle", "gauge", []string{"koncierge_broker_network_idle_ratio"}, colValue("kafka.network:type=SocketServer,name=NetworkProcessorAvgIdlePercent"), 0.06},
	{"under_replicated_partitions", "gauge", []string{"koncierge_broker_under_replicated_partitions"}, colValue(colReplica + "UnderReplicatedPartitions"), 0.5},
	{"offline_partitions", "gauge", []string{"koncierge_broker_offline_partitions"}, colValue(colCtrl + "OfflinePartitionsCount"), 0.5},
	{"active_controller", "gauge", []string{"koncierge_broker_active_controller"}, colValue(colCtrl + "ActiveControllerCount"), 0.5},
	{"produce_p99_ms", "gauge", []string{`koncierge_broker_request_time_p99_ms{request="Produce"}`}, []colJ{{colTotal + "Produce", "99thPercentile", ""}}, 8},
	{"fetch_consumer_p99_ms", "gauge", []string{`koncierge_broker_request_time_p99_ms{request="FetchConsumer"}`}, []colJ{{colTotal + "FetchConsumer", "99thPercentile", ""}}, 600},
	{"fetch_follower_p99_ms", "gauge", []string{`koncierge_broker_request_time_p99_ms{request="FetchFollower"}`}, []colJ{{colTotal + "FetchFollower", "99thPercentile", ""}}, 600},
	{"process_cpu", "gauge", []string{"koncierge_broker_process_cpu_ratio"}, []colJ{{"java.lang:type=OperatingSystem", "ProcessCpuLoad", ""}}, 0.35}, // ProcessCpuLoad is the load over the last moments: it jumps when a JVM has just started
	{"heap_used_bytes", "gauge", []string{"koncierge_broker_heap_used_bytes"}, []colJ{{"java.lang:type=Memory", "HeapMemoryUsage", "used"}}, 0},
}

// colWants are all the attributes of Jolokia that the direct reading asks.
func colWants() []colJ {
	var out []colJ
	for _, s := range colSpecs {
		out = append(out, s.jol...)
	}
	return out
}

// --- the API of Koncierge, as the trials read it --------------------------------------------------------

type colItem struct {
	Metric  string   `json:"metric"`
	Item    string   `json:"item"`
	Value   *float64 `json:"value"`
	At      int64    `json:"at"`
	Missing bool     `json:"missing"`
}

type colMetrics struct {
	At    int64     `json:"at"`
	Items []colItem `json:"items"`
}

type colAgent struct {
	Name       string   `json:"name"`
	Address    string   `json:"address"`
	Tried      bool     `json:"tried"`
	OK         bool     `json:"ok"`
	OKAt       int64    `json:"ok_at"`
	Since      int64    `json:"since"`
	Error      string   `json:"error"`
	Denied     bool     `json:"denied"`
	Missing    []string `json:"missing"`
	Brokers    []int32  `json:"brokers"`
	Controller bool     `json:"controller"`
}

type colAgents struct {
	Brokers struct {
		On     bool       `json:"on"`
		Source string     `json:"source"`
		Items  []colAgent `json:"items"`
	} `json:"brokers"`
	Hosts struct {
		On    bool       `json:"on"`
		Items []colAgent `json:"items"`
	} `json:"hosts"`
}

// colRun is a run of the trials: the bench, the taps on the agents, the server of Koncierge.
type colRun struct {
	t    *testing.T
	b    *colBench
	taps map[string]*colTap
	s    *server
	c    *client
	exp  *colExport
	ctx  context.Context
	// promProxy and jolProxy stand in front of the agents of the node 2.
	promProxy, jolProxy *colProxy
}

func (r *colRun) agents(cluster string) colAgents {
	r.t.Helper()
	var a colAgents
	if status := r.c.get("/api/v1/clusters/"+cluster+"/agents", &a); status != 200 {
		r.t.Fatalf("agents of %s: %d", cluster, status)
	}
	return a
}

func (r *colRun) brokerMetrics(cluster string, id int, at int64) colMetrics {
	r.t.Helper()
	path := fmt.Sprintf("/api/v1/clusters/%s/brokers/%d/metrics", cluster, id)
	if at != 0 {
		path += "?at=" + strconv.FormatInt(at, 10)
	}
	var m colMetrics
	if status := r.c.get(path, &m); status != 200 {
		r.t.Fatalf("GET %s: %d", path, status)
	}
	return m
}

func (r *colRun) hostMetrics(cluster, host string, at int64) colMetrics {
	r.t.Helper()
	path := fmt.Sprintf("/api/v1/clusters/%s/hosts/%s/metrics", cluster, host)
	if at != 0 {
		path += "?at=" + strconv.FormatInt(at, 10)
	}
	var m colMetrics
	if status := r.c.get(path, &m); status != 200 {
		r.t.Fatalf("GET %s: %d", path, status)
	}
	return m
}

// waitReadings waits until each agent of a kind of a cluster has been read n times (n different dates of its last good reading).
func (r *colRun) waitReadings(cluster string, hosts bool, n int, only ...string) {
	r.t.Helper()
	seen := map[string]map[int64]bool{}
	waitFor(r.t, fmt.Sprintf("%d readings of each agent of %s", n, cluster), time.Duration(n+2)*70*time.Second, func() bool {
		a := r.agents(cluster)
		items := a.Brokers.Items
		if hosts {
			items = a.Hosts.Items
		}
		done := len(items) > 0
		for _, it := range items {
			if len(only) > 0 && !slices.Contains(only, it.Name) {
				continue
			}
			if seen[it.Name] == nil {
				seen[it.Name] = map[int64]bool{}
			}
			if it.OK && it.OKAt != 0 {
				seen[it.Name][it.OKAt] = true
			}
			done = done && len(seen[it.Name]) >= n
		}
		return done
	})
}

// --- the fake targets of the export ------------------------------------------------------------------------------

type colOTLPPoint struct {
	name, cluster, broker, host string
	at                          time.Time
	value                       float64
}

type colExport struct {
	mu   sync.Mutex
	docs []map[string]any
	pts  []colOTLPPoint
	es   *httptest.Server
	ot   *httptest.Server
}

func colExportTargets(t *testing.T) *colExport {
	e := &colExport{}
	body := func(r *http.Request) []byte {
		var rd io.Reader = r.Body
		if r.Header.Get("Content-Encoding") == "gzip" {
			zr, err := gzip.NewReader(r.Body)
			if err != nil {
				return nil
			}
			defer zr.Close()
			rd = zr
		}
		raw, _ := io.ReadAll(rd)
		return raw
	}
	e.es = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if !strings.HasSuffix(r.URL.Path, "/_bulk") {
			w.Write([]byte("{}"))
			return
		}
		lines := bytes.Split(body(r), []byte("\n"))
		e.mu.Lock()
		for i := 1; i < len(lines); i += 2 {
			var doc map[string]any
			if json.Unmarshal(lines[i], &doc) != nil {
				continue
			}
			if ev, _ := doc["event"].(map[string]any); ev != nil {
				if ds, _ := ev["dataset"].(string); ds == "kafka.broker" || strings.HasPrefix(ds, "system.") {
					e.docs = append(e.docs, doc)
				}
			}
		}
		e.mu.Unlock()
		w.Write([]byte(`{"errors":false}`))
	}))
	e.ot = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/v1/metrics") {
			return
		}
		// The envelope of the request has one field, number 1, repeated: the resources.
		var resources []*mpb.ResourceMetrics
		for raw := body(r); len(raw) > 0; {
			num, typ, n := protowire.ConsumeTag(raw)
			if n < 0 || num != 1 || typ != protowire.BytesType {
				http.Error(w, "bad", 400)
				return
			}
			v, m := protowire.ConsumeBytes(raw[n:])
			if m < 0 {
				http.Error(w, "bad", 400)
				return
			}
			rm := &mpb.ResourceMetrics{}
			if proto.Unmarshal(v, rm) != nil {
				http.Error(w, "bad", 400)
				return
			}
			resources = append(resources, rm)
			raw = raw[n+m:]
		}
		str := func(kvs []*cpb.KeyValue, key string) string {
			for _, kv := range kvs {
				if kv.Key == key {
					switch v := kv.Value.Value.(type) {
					case *cpb.AnyValue_StringValue:
						return v.StringValue
					case *cpb.AnyValue_IntValue:
						return strconv.FormatInt(v.IntValue, 10)
					}
				}
			}
			return ""
		}
		e.mu.Lock()
		for _, rm := range resources {
			cluster := str(rm.GetResource().GetAttributes(), "koncierge.cluster")
			for _, sm := range rm.ScopeMetrics {
				for _, m := range sm.Metrics {
					if !strings.HasPrefix(m.Name, "kafka.broker.") && !strings.HasPrefix(m.Name, "system.") {
						continue
					}
					for _, dp := range m.GetGauge().GetDataPoints() {
						v := dp.GetAsDouble()
						if i := dp.GetAsInt(); i != 0 {
							v = float64(i)
						}
						e.pts = append(e.pts, colOTLPPoint{name: m.Name, cluster: cluster, broker: str(dp.Attributes, "broker"), host: str(dp.Attributes, "host.name"),
							at: time.Unix(0, int64(dp.TimeUnixNano)), value: v})
					}
				}
			}
		}
		e.mu.Unlock()
	}))
	t.Cleanup(func() { e.es.Close(); e.ot.Close() })
	return e
}
