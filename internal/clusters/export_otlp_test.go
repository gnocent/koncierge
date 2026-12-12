package clusters

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"log/slog"
	"math"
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

	"koncierge/internal/config"
	"koncierge/internal/export"
)

// otlpReceiver is an OTLP/HTTP receiver that decodes the metrics it is given
// and keeps, of the data points, how many there are by metric and the value of
// those it was told to watch.
type otlpReceiver struct {
	mu       sync.Mutex
	requests int
	counts   map[string]int
	watch    map[string]float64 // name{attributes sorted} -> value, NaN until seen
}

func (o *otlpReceiver) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	zr, err := gzip.NewReader(r.Body)
	if err != nil {
		http.Error(w, "gzip", http.StatusBadRequest)
		return
	}
	raw, _ := io.ReadAll(zr)
	o.mu.Lock()
	defer o.mu.Unlock()
	o.requests++
	for len(raw) > 0 {
		_, _, n := protowire.ConsumeTag(raw) // field 1, repeated: the resources
		v, m := protowire.ConsumeBytes(raw[n:])
		raw = raw[n+m:]
		rm := &mpb.ResourceMetrics{}
		if err := proto.Unmarshal(v, rm); err != nil {
			http.Error(w, "protobuf", http.StatusBadRequest)
			return
		}
		for _, sm := range rm.ScopeMetrics {
			for _, m := range sm.Metrics {
				var dps []*mpb.NumberDataPoint
				switch d := m.Data.(type) {
				case *mpb.Metric_Sum:
					dps = d.Sum.DataPoints
				case *mpb.Metric_Gauge:
					dps = d.Gauge.DataPoints
				}
				o.counts[m.Name] += len(dps)
				for _, dp := range dps {
					k := m.Name + "{" + attributesKey(dp.Attributes) + "}"
					if _, ok := o.watch[k]; !ok {
						continue
					}
					if i, ok := dp.Value.(*mpb.NumberDataPoint_AsInt); ok {
						o.watch[k] = float64(i.AsInt)
					} else {
						o.watch[k] = dp.GetAsDouble()
					}
				}
			}
		}
	}
}

func attributesKey(attrs []*cpb.KeyValue) string {
	var parts []string
	for _, kv := range attrs {
		v := kv.Value.GetStringValue()
		if _, ok := kv.Value.Value.(*cpb.AnyValue_IntValue); ok {
			v = strconv.FormatInt(kv.Value.GetIntValue(), 10)
		}
		parts = append(parts, kv.Key+"="+v)
	}
	slices.Sort(parts)
	return strings.Join(parts, ",")
}

// the metrics that every level of a cluster must show, by the name they have in
// the OTLP output (the table at the top of internal/export/otlp.go).
var otlpMetricsOfEveryLevel = []string{
	"kafka.brokers", "kafka.brokers.lost", "kafka.problems", "kafka.problem.open",
	"kafka.broker.online", "kafka.broker.disk.used", "kafka.broker.disk.total", "kafka.broker.partitions", "kafka.broker.leaders",
	"kafka.topic.partitions", "kafka.topic.size", "kafka.topic.produce_rate", "kafka.topic.under_replicated_partitions",
	"kafka.partition.current_offset", "kafka.partition.oldest_offset", "kafka.partition.replicas", "kafka.partition.replicas_in_sync",
	"kafka.partition.size", "kafka.partition.produce_rate", "kafka.partition.leader",
	"kafka.consumer_group.members", "kafka.consumer_group.lag_total", "kafka.consumer_group.read_rate", "kafka.consumer_group.topic.read_rate",
	"kafka.consumer_group.lag_sum", "kafka.consumer_group.commit_before_log_start",
	"kafka.consumer_group.lag", "kafka.consumer_group.offset",
}

// otlpPeriod runs the real runner on the registry of a simulated cluster, with
// an otlp section that points at a fake receiver, for one period; it gives what
// the receiver took.
func otlpPeriod(t *testing.T, r *rig, reg *Registry, f export.Frame, maxSeries int) (*otlpReceiver, *export.Runner) {
	t.Helper()
	recv := &otlpReceiver{counts: map[string]int{}, watch: map[string]float64{}}
	nan := math.NaN
	for _, w := range []string{
		fmt.Sprintf("kafka.topic.partitions{topic=%s}", f.Topics[0].Name),
		fmt.Sprintf("kafka.topic.size{topic=%s}", f.Topics[0].Name),
		fmt.Sprintf("kafka.partition.current_offset{partition=%d,topic=%s}", f.Partitions[0].ID, f.Partitions[0].Topic),
		fmt.Sprintf("kafka.consumer_group.members{group=%s}", f.Groups[0].ID),
		fmt.Sprintf("kafka.consumer_group.lag_total{group=%s}", f.Groups[0].ID),
		fmt.Sprintf("kafka.consumer_group.lag{group=%s,partition=%d,topic=%s}", f.Positions[0].Group, f.Positions[0].Partition, f.Positions[0].Topic),
		"kafka.brokers{}",
	} {
		recv.watch[w] = nan()
	}
	srv := httptest.NewServer(recv)
	t.Cleanup(srv.Close)

	// The budget of a send is the interval, in real time (the runner gives it to the request):
	// longer under the race detector, which makes the build and the send of 100,000
	// partitions last past 15 s.
	interval := 15 * time.Second * slowdown
	cfg := &config.Export{Interval: interval, MaxSeries: maxSeries, OTLP: &config.ExportOTLP{URL: srv.URL}}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	runner, err := export.FromConfig(cfg, reg, r.clk, log)
	if err != nil || runner == nil {
		t.Fatalf("%v, %v", runner, err)
	}
	reg.SetExport(runner)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { runner.Run(ctx); close(done) }()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	r.clk.BlockUntil(1)
	r.clk.Advance(interval)
	deadline := time.Now().Add(2 * time.Minute)
	for {
		sinks, _ := runner.Stats()
		if sinks[0].PeriodsSent == 1 {
			break
		}
		if sinks[0].Errors > 0 || time.Now().After(deadline) {
			t.Fatalf("the period did not go through: %+v", sinks[0])
		}
		time.Sleep(5 * time.Millisecond)
	}
	return recv, runner
}

// checkReceived compares what the receiver took with the frame, which the API
// has vouched for.
func checkReceived(t *testing.T, recv *otlpReceiver, f export.Frame) {
	t.Helper()
	recv.mu.Lock()
	defer recv.mu.Unlock()
	for _, name := range otlpMetricsOfEveryLevel {
		if recv.counts[name] == 0 {
			t.Errorf("%s: no data point received", name)
		}
	}
	want := map[string]float64{
		fmt.Sprintf("kafka.topic.partitions{topic=%s}", f.Topics[0].Name):                                                                             float64(f.Topics[0].Partitions),
		fmt.Sprintf("kafka.topic.size{topic=%s}", f.Topics[0].Name):                                                                                   float64(f.Topics[0].Bytes),
		fmt.Sprintf("kafka.partition.current_offset{partition=%d,topic=%s}", f.Partitions[0].ID, f.Partitions[0].Topic):                               float64(f.Partitions[0].Newest),
		fmt.Sprintf("kafka.consumer_group.members{group=%s}", f.Groups[0].ID):                                                                         float64(f.Groups[0].Members),
		fmt.Sprintf("kafka.consumer_group.lag_total{group=%s}", f.Groups[0].ID):                                                                       float64(f.Groups[0].Lag),
		fmt.Sprintf("kafka.consumer_group.lag{group=%s,partition=%d,topic=%s}", f.Positions[0].Group, f.Positions[0].Partition, f.Positions[0].Topic): float64(f.Positions[0].Lag),
		"kafka.brokers{}": float64(f.Totals.BrokersOnline),
	}
	for k, v := range want {
		if got := recv.watch[k]; got != v {
			t.Errorf("%s: received %v, the frame (and the API) say %v", k, got, v)
		}
	}
}

// The OTLP target, built by the runner from the section, gets a simulated
// cluster: every metric of every level arrives, with the figures of the API.
func TestOTLPGetsASimulatedCluster(t *testing.T) {
	r, reg := exportRig(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	r.run(13)
	f, err := r.c.ExportFrame(r.ctx, 1_000_000)
	if err != nil {
		t.Fatal(err)
	}
	compareWithTheAPI(t, r, f, 1)
	recv, _ := otlpPeriod(t, r, reg, f, 1_000_000)
	checkReceived(t, recv, f)
	if !strings.Contains(r.metrics(), "koncierge_export_periods_sent_total{target=\"otlp\"} 1\n") {
		t.Error("/metrics does not tell the period sent to the otlp target")
	}
}

// The same on 100,000 partitions: the period is cut into many requests, and each
// metric of each level is still there.
func TestOTLPGetsALargeCluster(t *testing.T) {
	if testing.Short() {
		t.Skip("100,000 partitions")
	}
	big, reg := exportRig(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: large\n")
	big.c.coll.CollectTopology(big.ctx)
	big.c.coll.CollectOffsets(big.ctx)
	big.clk.Advance(15 * time.Second)
	big.c.coll.CollectOffsets(big.ctx)
	f, err := big.c.ExportFrame(big.ctx, 500_000)
	if err != nil {
		t.Fatal(err)
	}
	recv, _ := otlpPeriod(t, big, reg, f, 500_000)
	checkReceived(t, recv, f)
	recv.mu.Lock()
	defer recv.mu.Unlock()
	points := 0
	for _, n := range recv.counts {
		points += n
	}
	t.Logf("%d series of the frame, %d data points in %d requests", f.Series, points, recv.requests)
	if recv.requests < points/20_000 {
		t.Errorf("%d data points in %d requests: more than 20,000 in one", points, recv.requests)
	}
}
