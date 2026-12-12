package export

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	cpb "go.opentelemetry.io/proto/otlp/common/v1"
	lpb "go.opentelemetry.io/proto/otlp/logs/v1"
	mpb "go.opentelemetry.io/proto/otlp/metrics/v1"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"

	"koncierge/internal/buildinfo"
	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/diag"
)

// otlpRequest is what the fake receiver took of one request.
type otlpRequest struct {
	path     string
	header   http.Header
	encoding string
	// size is what the body was before compression.
	size    int
	metrics []*mpb.ResourceMetrics
	logs    []*lpb.ResourceLogs
}

// otlpFake is an OTLP/HTTP receiver: it decompresses and decodes what it is
// sent, with its own reading of the envelope (field 1, repeated), and answers as
// answer says.
type otlpFake struct {
	*httptest.Server
	t *testing.T

	mu   sync.Mutex
	reqs []otlpRequest
	// answer gives the reply to the nth request, counted from 1; nil is a bare 200.
	answer func(n int, r *http.Request) (status int, header http.Header, body []byte)
}

func newOTLPFake(t *testing.T) *otlpFake {
	t.Helper()
	f := &otlpFake{t: t}
	f.Server = httptest.NewServer(f)
	t.Cleanup(f.Close)
	return f
}

func newOTLPFakeTLS(t *testing.T) *otlpFake {
	t.Helper()
	f := &otlpFake{t: t}
	f.Server = httptest.NewUnstartedServer(f)
	f.Config.ErrorLog = log.New(io.Discard, "", 0) // the handshakes that fail on purpose
	f.StartTLS()
	t.Cleanup(f.Close)
	return f
}

// envelopeOf splits a request of either signal: its single field, number 1,
// repeated, holds the resources.
func envelopeOf(t *testing.T, raw []byte) [][]byte {
	t.Helper()
	var out [][]byte
	for len(raw) > 0 {
		num, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			t.Errorf("envelope: bad tag")
			return out
		}
		raw = raw[n:]
		if num != 1 || typ != protowire.BytesType {
			t.Errorf("envelope: field %d of type %d, only field 1 holds resources", num, typ)
			return out
		}
		v, n := protowire.ConsumeBytes(raw)
		if n < 0 {
			t.Errorf("envelope: bad length")
			return out
		}
		out = append(out, v)
		raw = raw[n:]
	}
	return out
}

func (f *otlpFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	req := otlpRequest{path: r.URL.Path, header: r.Header.Clone(), encoding: r.Header.Get("Content-Encoding")}
	raw := body
	if req.encoding == "gzip" {
		zr, err := gzip.NewReader(bytes.NewReader(body))
		if err == nil {
			raw, err = io.ReadAll(zr)
		}
		if err != nil {
			f.t.Errorf("the body is not gzip: %v", err)
		}
	}
	req.size = len(raw)
	switch {
	case strings.HasSuffix(r.URL.Path, "/v1/metrics"):
		for _, v := range envelopeOf(f.t, raw) {
			rm := &mpb.ResourceMetrics{}
			if err := proto.Unmarshal(v, rm); err != nil {
				f.t.Errorf("ResourceMetrics: %v", err)
			}
			req.metrics = append(req.metrics, rm)
		}
	case strings.HasSuffix(r.URL.Path, "/v1/logs"):
		for _, v := range envelopeOf(f.t, raw) {
			rl := &lpb.ResourceLogs{}
			if err := proto.Unmarshal(v, rl); err != nil {
				f.t.Errorf("ResourceLogs: %v", err)
			}
			req.logs = append(req.logs, rl)
		}
	default:
		f.t.Errorf("request to %s", r.URL.Path)
	}
	f.mu.Lock()
	f.reqs = append(f.reqs, req)
	n, answer := len(f.reqs), f.answer
	f.mu.Unlock()
	status := http.StatusOK
	var reply []byte
	if answer != nil {
		var h http.Header
		status, h, reply = answer(n, r)
		for k, v := range h {
			w.Header()[k] = v
		}
	}
	w.WriteHeader(status)
	w.Write(reply)
}

func (f *otlpFake) requests() []otlpRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.reqs)
}

// otlpPoint is a data point as the receiver read it.
type otlpPoint struct {
	value      float64
	integer    bool
	start, at  uint64
	attributes map[string]*cpb.AnyValue
}

// otlpSeen is a metric as the receiver read it, across requests: its points by
// attributes, such as "group=g1,partition=0,topic=orders".
type otlpSeen struct {
	unit       string
	sum        bool
	cumulative bool
	monotonic  bool
	points     map[string]otlpPoint
	total      int
}

type otlpView map[string]*otlpSeen

func otlpText(v *cpb.AnyValue) string {
	switch x := v.Value.(type) {
	case *cpb.AnyValue_StringValue:
		return x.StringValue
	case *cpb.AnyValue_IntValue:
		return strconv.FormatInt(x.IntValue, 10)
	}
	return "?"
}

// otlpKey names a point: the attributes sorted by key.
func otlpKey(attrs map[string]*cpb.AnyValue) string {
	var parts []string
	for _, k := range slices.Sorted(maps.Keys(attrs)) {
		parts = append(parts, k+"="+otlpText(attrs[k]))
	}
	return strings.Join(parts, ",")
}

// key builds the key of a point from pairs of an attribute and its value.
func pk(pairs ...any) string {
	attrs := map[string]*cpb.AnyValue{}
	for i := 0; i < len(pairs); i += 2 {
		attrs[pairs[i].(string)] = &cpb.AnyValue{Value: &cpb.AnyValue_StringValue{StringValue: fmt.Sprint(pairs[i+1])}}
	}
	return otlpKey(attrs)
}

// metricsOf reads what the receiver took for a cluster, by the alias of its
// resource. A point taken twice is a failure of the test.
func (f *otlpFake) metricsOf(alias string) otlpView {
	f.t.Helper()
	view := otlpView{}
	for _, req := range f.requests() {
		for _, rm := range req.metrics {
			if otlpResourceAttrs(rm.Resource.Attributes)["kafka.cluster.alias"] != alias {
				continue
			}
			for _, sm := range rm.ScopeMetrics {
				for _, m := range sm.Metrics {
					seen := view[m.Name]
					if seen == nil {
						seen = &otlpSeen{unit: m.Unit, points: map[string]otlpPoint{}}
						view[m.Name] = seen
					}
					var dps []*mpb.NumberDataPoint
					switch d := m.Data.(type) {
					case *mpb.Metric_Sum:
						seen.sum = true
						seen.cumulative = d.Sum.AggregationTemporality == mpb.AggregationTemporality_AGGREGATION_TEMPORALITY_CUMULATIVE
						seen.monotonic = d.Sum.IsMonotonic
						dps = d.Sum.DataPoints
					case *mpb.Metric_Gauge:
						dps = d.Gauge.DataPoints
					default:
						f.t.Errorf("%s: neither a gauge nor a sum", m.Name)
					}
					for _, dp := range dps {
						p := otlpPoint{start: dp.StartTimeUnixNano, at: dp.TimeUnixNano, attributes: map[string]*cpb.AnyValue{}}
						switch v := dp.Value.(type) {
						case *mpb.NumberDataPoint_AsInt:
							p.value, p.integer = float64(v.AsInt), true
						case *mpb.NumberDataPoint_AsDouble:
							p.value = v.AsDouble
						}
						for _, kv := range dp.Attributes {
							p.attributes[kv.Key] = kv.Value
						}
						k := otlpKey(p.attributes)
						if _, dup := seen.points[k]; dup {
							f.t.Errorf("%s{%s}: taken twice", m.Name, k)
						}
						seen.points[k] = p
						seen.total++
					}
				}
			}
		}
	}
	return view
}

func otlpResourceAttrs(attrs []*cpb.KeyValue) map[string]string {
	out := map[string]string{}
	for _, kv := range attrs {
		out[kv.Key] = otlpText(kv.Value)
	}
	return out
}

func (v otlpView) value(name, key string) (float64, bool) {
	if m := v[name]; m != nil {
		p, ok := m.points[key]
		return p.value, ok
	}
	return 0, false
}

func (v otlpView) points() (n int) {
	for _, m := range v {
		n += m.total
	}
	return n
}

// expectFrame checks the figures of a whole frame against what was received:
// every object of every level, with the rule for Unknown, and no point beyond.
func expectFrame(t *testing.T, v otlpView, f Frame) {
	t.Helper()
	want := 0
	has := func(name, key string, val float64) {
		t.Helper()
		want++
		got, ok := v.value(name, key)
		switch {
		case !ok:
			t.Errorf("%s{%s}: missing", name, key)
		case got != val:
			t.Errorf("%s{%s} = %v, want %v", name, key, got, val)
		}
	}
	int64s := func(name, key string, val int64) {
		t.Helper()
		if val == Unknown {
			if _, ok := v.value(name, key); ok {
				t.Errorf("%s{%s}: an unknown figure was sent", name, key)
			}
			return
		}
		has(name, key, float64(val))
	}
	floats := func(name, key string, val float64) {
		t.Helper()
		if val == Unknown {
			if _, ok := v.value(name, key); ok {
				t.Errorf("%s{%s}: an unknown figure was sent", name, key)
			}
			return
		}
		has(name, key, val)
	}
	flag := func(b bool) float64 {
		if b {
			return 1
		}
		return 0
	}
	behind := func(b *Behind, prefix, k string) {
		t.Helper()
		lower, upper := prefix+".lag_seconds.lower", prefix+".lag_seconds.upper"
		if b == nil {
			for _, name := range []string{lower, upper} {
				if _, ok := v.value(name, k); ok {
					t.Errorf("%s{%s}: sent with no delay known", name, k)
				}
			}
			return
		}
		has(lower, k, float64(b.Lo)/1000)
		if b.Open {
			if _, ok := v.value(upper, k); ok {
				t.Errorf("%s{%s}: sent for an open delay", upper, k)
			}
		} else {
			has(upper, k, float64(b.Hi)/1000)
		}
	}

	has("kafka.brokers", "", float64(f.Totals.BrokersOnline))
	has("kafka.brokers.lost", "", float64(f.Totals.BrokersLost))
	has("kafka.problems", pk("severity", "severe"), float64(f.Totals.Severe))
	has("kafka.problems", pk("severity", "warn"), float64(f.Totals.Warn))
	has("kafka.problems", pk("severity", "info"), float64(f.Totals.Info))
	for _, b := range f.Brokers {
		k := pk("broker", b.ID)
		if b.Rack != "" {
			k = pk("broker", b.ID, "rack", b.Rack)
		}
		has("kafka.broker.online", k, flag(b.Online))
		int64s("kafka.broker.disk.used", k, b.DiskUsed)
		int64s("kafka.broker.disk.total", k, b.DiskTotal)
		has("kafka.broker.partitions", k, float64(b.Partitions))
		has("kafka.broker.leaders", k, float64(b.Leaders))
	}
	for _, tp := range f.Topics {
		k := pk("topic", tp.Name)
		has("kafka.topic.partitions", k, float64(tp.Partitions))
		int64s("kafka.topic.size", k, tp.Bytes)
		floats("kafka.topic.produce_rate", k, tp.Rate)
		has("kafka.topic.under_replicated_partitions", k, float64(tp.UnderReplicated))
	}
	for _, g := range f.Groups {
		k := pk("group", g.ID)
		has("kafka.consumer_group.members", k, float64(g.Members))
		int64s("kafka.consumer_group.lag_total", k, g.Lag)
		floats("kafka.consumer_group.read_rate", k, g.Read)
		behind(g.Behind, "kafka.consumer_group", k)
	}
	for _, p := range f.Pairs {
		k := pk("group", p.Group, "topic", p.Topic)
		int64s("kafka.consumer_group.lag_sum", k, p.Lag)
		floats("kafka.consumer_group.topic.read_rate", k, p.Read)
		behind(p.Behind, "kafka.consumer_group.topic", k)
		has("kafka.consumer_group.commit_before_log_start", k, flag(p.Lost))
	}
	for _, p := range f.Partitions {
		k := pk("topic", p.Topic, "partition", p.ID)
		int64s("kafka.partition.current_offset", k, p.Newest)
		int64s("kafka.partition.oldest_offset", k, p.Oldest)
		has("kafka.partition.replicas", k, float64(len(p.Replicas)))
		has("kafka.partition.replicas_in_sync", k, float64(len(p.ISR)))
		int64s("kafka.partition.size", k, p.Bytes)
		floats("kafka.partition.produce_rate", k, p.Rate)
		has("kafka.partition.leader", k, float64(p.Leader))
	}
	for _, p := range f.Positions {
		k := pk("group", p.Group, "topic", p.Topic, "partition", p.Partition)
		int64s("kafka.consumer_group.lag", k, p.Lag)
		has("kafka.consumer_group.offset", k, float64(p.Committed))
	}
	for _, p := range f.Problems {
		k := pk("problem.id", p.ID, "problem.kind", p.Kind, "severity", p.Severity)
		if p.Subject != "" {
			k = pk("problem.id", p.ID, "problem.kind", p.Kind, "severity", p.Severity, "subject", p.Subject)
		}
		has("kafka.problem.open", k, float64(p.Total))
	}
	if got := v.points(); got != want {
		t.Errorf("%d data points received, %d expected: something was sent that the frame does not hold", got, want)
	}
}

// otlpTestSink makes the sink of a section, with a wait that only records what
// it was asked for.
func otlpTestSink(t *testing.T, cfg config.ExportOTLP) (*otlpSink, *[]time.Duration) {
	t.Helper()
	sink, err := newOTLP(cfg, quiet())
	if err != nil {
		t.Fatal(err)
	}
	s := sink.(*otlpSink)
	var waits []time.Duration
	s.wait = func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }
	return s, &waits
}

func otlpKind(t *testing.T, err error) string {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("not an *Error: %v", err)
	}
	return e.Kind
}

func TestOTLPSendsTheMetricsOfKafkametrics(t *testing.T) {
	rc := newOTLPFake(t)
	s, _ := otlpTestSink(t, config.ExportOTLP{URL: rc.URL, Headers: map[string]string{"Authorization": "Bearer s3cret", "X-Tenant": "ops"}})
	f := Build(fixture(), 1_000_000)
	if err := s.SendMetrics(context.Background(), []Frame{f}); err != nil {
		t.Fatal(err)
	}

	reqs := rc.requests()
	if len(reqs) != 1 || reqs[0].path != "/v1/metrics" || reqs[0].encoding != "gzip" {
		t.Fatalf("requests: %+v", reqs)
	}
	h := reqs[0].header
	if h.Get("Content-Type") != "application/x-protobuf" || h.Get("Authorization") != "Bearer s3cret" || h.Get("X-Tenant") != "ops" {
		t.Errorf("headers: %v", h)
	}

	// One resource per cluster, with its identity, and the scope of Koncierge.
	rm := reqs[0].metrics[0]
	if len(reqs[0].metrics) != 1 {
		t.Fatalf("%d resources", len(reqs[0].metrics))
	}
	wantRes := map[string]string{"service.name": "koncierge", "service.version": buildinfo.Version, "kafka.cluster.alias": "Production", "kafka.cluster.id": "kid", "koncierge.cluster": "prod"}
	if got := otlpResourceAttrs(rm.Resource.Attributes); !maps.Equal(got, wantRes) {
		t.Errorf("resource: %v, want %v", got, wantRes)
	}
	if len(rm.ScopeMetrics) != 1 || rm.ScopeMetrics[0].Scope.Name != "koncierge/export" {
		t.Errorf("scope: %+v", rm.ScopeMetrics)
	}

	v := rc.metricsOf("Production")
	// The names, types, units and attributes of the kafkametrics receiver.
	for _, want := range []struct {
		name, unit string
		sum        bool
		attrs      string // sorted keys
	}{
		{"kafka.brokers", "{brokers}", true, ""},
		{"kafka.topic.partitions", "{partitions}", true, "topic"},
		{"kafka.partition.current_offset", "1", false, "partition,topic"},
		{"kafka.partition.oldest_offset", "1", false, "partition,topic"},
		{"kafka.partition.replicas", "{replicas}", true, "partition,topic"},
		{"kafka.partition.replicas_in_sync", "{replicas}", true, "partition,topic"},
		{"kafka.consumer_group.lag", "1", false, "group,partition,topic"},
		{"kafka.consumer_group.lag_sum", "1", false, "group,topic"},
		{"kafka.consumer_group.offset", "1", false, "group,partition,topic"},
		{"kafka.consumer_group.members", "{members}", true, "group"},
	} {
		m := v[want.name]
		if m == nil {
			t.Errorf("%s: not sent", want.name)
			continue
		}
		if m.unit != want.unit || m.sum != want.sum || (want.sum && (!m.cumulative || m.monotonic)) {
			t.Errorf("%s: unit %q, sum %v, cumulative %v, monotonic %v; want unit %q, sum %v, cumulative, not monotonic", want.name, m.unit, m.sum, m.cumulative, m.monotonic, want.unit, want.sum)
		}
		for k, p := range m.points {
			if got := strings.Join(slices.Sorted(maps.Keys(p.attributes)), ","); got != want.attrs {
				t.Errorf("%s{%s}: attributes %q, want %q", want.name, k, got, want.attrs)
			}
			if !p.integer {
				t.Errorf("%s{%s}: not an integer", want.name, k)
			}
		}
	}
	// partition is an integer, the others are strings.
	for k, p := range v["kafka.partition.current_offset"].points {
		if _, ok := p.attributes["partition"].Value.(*cpb.AnyValue_IntValue); !ok {
			t.Errorf("{%s}: partition is not an integer", k)
		}
		if _, ok := p.attributes["topic"].Value.(*cpb.AnyValue_StringValue); !ok {
			t.Errorf("{%s}: topic is not a string", k)
		}
	}
	for k, p := range v["kafka.broker.online"].points {
		if _, ok := p.attributes["broker"].Value.(*cpb.AnyValue_IntValue); !ok {
			t.Errorf("{%s}: broker is not an integer", k)
		}
	}

	// Sums start with the sink and every point is of the date of the frame.
	for name, m := range v {
		for k, p := range m.points {
			if p.at != uint64(f.At.UnixNano()) {
				t.Errorf("%s{%s}: time %d, want that of the frame", name, k, p.at)
			}
			if m.sum && p.start != uint64(s.start.UnixNano()) || !m.sum && p.start != 0 {
				t.Errorf("%s{%s}: start %d (sum %v)", name, k, p.start, m.sum)
			}
		}
	}

	// No metric mixes levels: the points of a name all have the same attributes,
	// except the optional rack of a broker and subject of a problem.
	for name, m := range v {
		if name == "kafka.problem.open" || strings.HasPrefix(name, "kafka.broker.") {
			continue
		}
		keys := map[string]bool{}
		for _, p := range m.points {
			keys[strings.Join(slices.Sorted(maps.Keys(p.attributes)), ",")] = true
		}
		if len(keys) > 1 {
			t.Errorf("%s mixes attribute sets: %v", name, slices.Sorted(maps.Keys(keys)))
		}
	}

	// Worked out by hand on the fixture.
	for _, c := range []struct {
		name, key string
		want      float64
	}{
		{"kafka.brokers", "", 3},
		{"kafka.brokers.lost", "", 1},
		{"kafka.broker.online", pk("broker", 4, "rack", "d"), 0},
		{"kafka.broker.online", pk("broker", 1, "rack", "a"), 1},
		{"kafka.broker.disk.used", pk("broker", 1, "rack", "a"), 600},
		{"kafka.broker.disk.total", pk("broker", 2, "rack", "b"), 2000},
		{"kafka.broker.disk.used", pk("broker", 2, "rack", "b"), 400},
		{"kafka.broker.partitions", pk("broker", 2, "rack", "b"), 5},
		{"kafka.broker.leaders", pk("broker", 3, "rack", "c"), 1},
		{"kafka.topic.partitions", pk("topic", "orders"), 3},
		{"kafka.topic.size", pk("topic", "orders"), 1050},
		{"kafka.topic.under_replicated_partitions", pk("topic", "events"), 1},
		{"kafka.topic.produce_rate", pk("topic", "dead"), 0.5},
		{"kafka.partition.current_offset", pk("topic", "orders", "partition", 1), 2000},
		{"kafka.partition.oldest_offset", pk("topic", "orders", "partition", 1), 100},
		{"kafka.partition.replicas", pk("topic", "orders", "partition", 1), 3},
		{"kafka.partition.replicas_in_sync", pk("topic", "events", "partition", 1), 1},
		{"kafka.partition.size", pk("topic", "orders", "partition", 1), 600},
		{"kafka.partition.leader", pk("topic", "dead", "partition", 0), -1},
		{"kafka.partition.leader", pk("topic", "orders", "partition", 2), 3},
		{"kafka.consumer_group.members", pk("group", "g1"), 2},
		{"kafka.consumer_group.lag_total", pk("group", "g2"), 1500},
		{"kafka.consumer_group.lag_sum", pk("group", "g1", "topic", "orders"), 300},
		{"kafka.consumer_group.read_rate", pk("group", "g1"), 8},
		{"kafka.consumer_group.lag_seconds.lower", pk("group", "g1"), 1},
		{"kafka.consumer_group.lag_seconds.upper", pk("group", "g1"), 2},
		{"kafka.consumer_group.lag_seconds.lower", pk("group", "g2"), 5},
		{"kafka.consumer_group.topic.read_rate", pk("group", "g1", "topic", "orders"), 8},
		{"kafka.consumer_group.topic.lag_seconds.lower", pk("group", "g1", "topic", "orders"), 1},
		{"kafka.consumer_group.topic.lag_seconds.upper", pk("group", "g1", "topic", "orders"), 2},
		{"kafka.consumer_group.topic.lag_seconds.lower", pk("group", "g2", "topic", "orders"), 5},
		{"kafka.consumer_group.commit_before_log_start", pk("group", "g2", "topic", "orders"), 1},
		{"kafka.consumer_group.commit_before_log_start", pk("group", "g1", "topic", "orders"), 0},
		{"kafka.consumer_group.lag", pk("group", "g1", "topic", "orders", "partition", 0), 100},
		{"kafka.consumer_group.offset", pk("group", "g1", "topic", "orders", "partition", 0), 900},
		{"kafka.problems", pk("severity", "severe"), 1},
		{"kafka.problems", pk("severity", "warn"), 2},
		{"kafka.problems", pk("severity", "info"), 1},
		{"kafka.problem.open", pk("problem.id", "broker_lost:4", "problem.kind", "broker_lost", "severity", "severe", "subject", "4"), 1},
	} {
		if got, ok := v.value(c.name, c.key); !ok || got != c.want {
			t.Errorf("%s{%s} = %v (sent: %v), want %v", c.name, c.key, got, ok, c.want)
		}
	}
	// An open delay has no upper bound, a disk that is not reported has no figure.
	for _, c := range []struct{ name, key string }{
		{"kafka.consumer_group.topic.lag_seconds.upper", pk("group", "g2", "topic", "orders")},
		{"kafka.consumer_group.lag_seconds.upper", pk("group", "g2")},
		{"kafka.broker.disk.used", pk("broker", 3, "rack", "c")},
		{"kafka.broker.disk.total", pk("broker", 4, "rack", "d")},
	} {
		if _, ok := v.value(c.name, c.key); ok {
			t.Errorf("%s{%s}: sent", c.name, c.key)
		}
	}

	expectFrame(t, v, f)
	if c := s.Counts(); c.Requests != 1 || c.Points != int64(v.points()) || c.Records != 0 || c.RejectedPoints != 0 {
		t.Errorf("counts: %+v", c)
	}
}

func TestOTLPLeavesOutWhatIsUnknown(t *testing.T) {
	rc := newOTLPFake(t)
	s, _ := otlpTestSink(t, config.ExportOTLP{URL: rc.URL})
	f := Frame{
		Cluster: "c", Name: "C", At: at0,
		Brokers:    []Broker{{ID: 1, DiskUsed: Unknown, DiskTotal: Unknown}},
		Topics:     []Topic{{Name: "t", Bytes: Unknown, Rate: Unknown}},
		Groups:     []Group{{ID: "g", Lag: Unknown}},
		Pairs:      []Pair{{Group: "g", Topic: "t", Lag: Unknown}},
		Partitions: []Partition{{Topic: "t", Leader: 1, Bytes: Unknown, Newest: Unknown, Oldest: Unknown, Rate: Unknown}},
		Positions:  []Position{{Group: "g", Topic: "t", Committed: 5, Lag: Unknown}},
	}
	if err := s.SendMetrics(context.Background(), []Frame{f}); err != nil {
		t.Fatal(err)
	}
	v := rc.metricsOf("C")
	for _, name := range []string{"kafka.broker.disk.used", "kafka.broker.disk.total", "kafka.topic.size", "kafka.topic.produce_rate",
		"kafka.consumer_group.lag_total", "kafka.consumer_group.lag_sum", "kafka.partition.current_offset", "kafka.partition.oldest_offset",
		"kafka.partition.size", "kafka.partition.produce_rate", "kafka.consumer_group.lag"} {
		if v[name] != nil {
			t.Errorf("%s: sent with nothing known: %v", name, v[name].points)
		}
	}
	for _, name := range []string{"kafka.broker.online", "kafka.topic.partitions", "kafka.partition.leader", "kafka.consumer_group.offset", "kafka.consumer_group.members"} {
		if v[name] == nil {
			t.Errorf("%s: left out, it is known", name)
		}
	}
	expectFrame(t, v, f)
	// No KafkaID: no resource attribute for it.
	for _, rm := range rc.requests()[0].metrics {
		if _, ok := otlpResourceAttrs(rm.Resource.Attributes)["kafka.cluster.id"]; ok {
			t.Error("kafka.cluster.id with no Kafka ID")
		}
	}
}

// The frame of a cluster that cannot be read holds the problems and no count: the
// counts of its objects are not sent, and nothing of the levels below.
func TestOTLPSendsTheClusterLevelOfAClusterThatCannotBeRead(t *testing.T) {
	rc := newOTLPFake(t)
	s, _ := otlpTestSink(t, config.ExportOTLP{URL: rc.URL})
	f := Unread("c", "C", []diag.Issue{
		{ID: diag.KindCollectionFailed, Kind: diag.KindCollectionFailed, Severity: diag.Severe, Subject: "deadline"},
		{ID: diag.KindCollectionPartial, Kind: diag.KindCollectionPartial, Severity: diag.Info, Subject: "x", Total: 2},
	})
	if err := s.SendMetrics(context.Background(), []Frame{f}); err != nil {
		t.Fatal(err)
	}
	v := rc.metricsOf("C")
	for _, name := range []string{"kafka.brokers", "kafka.brokers.lost"} {
		if v[name] != nil {
			t.Errorf("%s: a count of a cluster that was never read: %v", name, v[name].points)
		}
	}
	for severity, want := range map[string]float64{"severe": 1, "warn": 0, "info": 1} {
		if got, ok := v.value("kafka.problems", pk("severity", severity)); !ok || got != want {
			t.Errorf("problems %s: %v %v, want %v", severity, got, ok, want)
		}
	}
	if _, ok := v.value("kafka.problem.open", pk("problem.id", diag.KindCollectionFailed, "problem.kind", diag.KindCollectionFailed, "severity", "severe", "subject", "deadline")); !ok {
		t.Errorf("the problem that says why: %v", v["kafka.problem.open"])
	}
	if n := v.points(); n != 5 {
		t.Errorf("%d data points, the 3 counts of problems and the 2 problems expected", n)
	}
}

// bigFrame is a cluster of n partitions with a group on each.
func bigFrame(cluster string, n int) Frame {
	f := Frame{Cluster: cluster, Name: strings.ToUpper(cluster), KafkaID: "kid-" + cluster, At: at0, Period: time.Minute, Totals: Totals{BrokersOnline: 3}}
	for id := int32(1); id <= 3; id++ {
		f.Brokers = append(f.Brokers, Broker{ID: id, Online: true, DiskUsed: 10, DiskTotal: 100, Partitions: n, Leaders: n / 3})
	}
	f.Groups = []Group{{ID: "g", Members: 1, Lag: int64(n), Read: 3}}
	for i := 0; i < n; i++ {
		topic := "topic-" + strconv.Itoa(i/10)
		if i%10 == 0 {
			f.Topics = append(f.Topics, Topic{Name: topic, Partitions: 10, Bytes: int64(i), Rate: 1.5})
			f.Pairs = append(f.Pairs, Pair{Group: "g", Topic: topic, Lag: 10, Read: 1})
		}
		f.Partitions = append(f.Partitions, Partition{Topic: topic, ID: int32(i % 10), Leader: 1, Replicas: []int32{1, 2, 3}, ISR: []int32{1, 2, 3},
			Bytes: int64(i), Newest: int64(i * 7), Oldest: 0, Rate: 0.25})
		f.Positions = append(f.Positions, Position{Group: "g", Topic: topic, Partition: int32(i % 10), Committed: int64(i), Lag: 1})
	}
	return f
}

func TestOTLPCutsAPeriodIntoRequestsAndLosesNothing(t *testing.T) {
	rc := newOTLPFake(t)
	s, _ := otlpTestSink(t, config.ExportOTLP{URL: rc.URL})
	big, small := bigFrame("big", 12_000), bigFrame("small", 5)
	if err := s.SendMetrics(context.Background(), []Frame{big, small}); err != nil {
		t.Fatal(err)
	}
	reqs := rc.requests()
	if len(reqs) < 5 {
		t.Fatalf("%d requests for a period of more than 100,000 data points", len(reqs))
	}
	total := 0
	for i, req := range reqs {
		points := 0
		for _, rm := range req.metrics {
			for _, sm := range rm.ScopeMetrics {
				for _, m := range sm.Metrics {
					switch d := m.Data.(type) {
					case *mpb.Metric_Sum:
						points += len(d.Sum.DataPoints)
					case *mpb.Metric_Gauge:
						points += len(d.Gauge.DataPoints)
					}
				}
			}
		}
		if points > otlpMaxItems {
			t.Errorf("request %d holds %d data points", i, points)
		}
		if req.size > otlpMaxBytes+otlpMaxBytes/4 {
			t.Errorf("request %d holds %d bytes", i, req.size)
		}
		total += points
	}
	// Whatever the cut, every figure of both clusters arrived once.
	vb, vs := rc.metricsOf("BIG"), rc.metricsOf("SMALL")
	expectFrame(t, vb, big)
	expectFrame(t, vs, small)
	if total != vb.points()+vs.points() {
		t.Errorf("%d data points in the requests, %d read", total, vb.points()+vs.points())
	}
	// The small cluster follows the big one in the last request, and a cut metric
	// goes on in the next request under the same name.
	last := reqs[len(reqs)-1].metrics
	if len(last) < 1 || otlpResourceAttrs(last[len(last)-1].Resource.Attributes)["kafka.cluster.alias"] != "SMALL" {
		t.Errorf("the last request does not end with the small cluster")
	}
	if c := s.Counts(); c.Requests != int64(len(reqs)) || c.Points != int64(total) {
		t.Errorf("counts: %+v", c)
	}
}

func TestOTLPCutsBySizeToo(t *testing.T) {
	rc := newOTLPFake(t)
	s, _ := otlpTestSink(t, config.ExportOTLP{URL: rc.URL})
	f := Frame{Cluster: "c", Name: "C", At: at0, Totals: Totals{BrokersOnline: 1}}
	for i := 0; i < 60; i++ {
		f.Groups = append(f.Groups, Group{ID: fmt.Sprintf("%03d-%s", i, strings.Repeat("x", 200_000)), Lag: 1})
	}
	if err := s.SendMetrics(context.Background(), []Frame{f}); err != nil {
		t.Fatal(err)
	}
	reqs := rc.requests()
	if len(reqs) < 3 {
		t.Fatalf("%d requests for 60 groups of 200 kB of name", len(reqs))
	}
	for i, req := range reqs {
		if req.size > otlpMaxBytes+2*200_000*3 {
			t.Errorf("request %d holds %d bytes", i, req.size)
		}
	}
	expectFrame(t, rc.metricsOf("C"), f)
}

func TestOTLPRepairsNamesThatAreNotUTF8(t *testing.T) {
	rc := newOTLPFake(t)
	s, _ := otlpTestSink(t, config.ExportOTLP{URL: rc.URL})
	f := Frame{Cluster: "c", Name: "C", At: at0, Groups: []Group{{ID: "g\xff1", Members: 2, Lag: 3}}}
	if err := s.SendMetrics(context.Background(), []Frame{f}); err != nil {
		t.Fatalf("a group ID that is not UTF-8 stops the period: %v", err)
	}
	if got, ok := rc.metricsOf("C").value("kafka.consumer_group.members", pk("group", "g�1")); !ok || got != 2 {
		t.Errorf("members of the repaired group: %v, %v", got, ok)
	}
	if err := s.SendEvents(context.Background(), []Event{{Cluster: "c", ID: "x", Source: SourceAudit, Message: "bad \xc3(", Fields: map[string]string{"k\xff": "v\xfe"}}}); err != nil {
		t.Fatalf("an event that is not UTF-8 stops the events: %v", err)
	}
}

func TestOTLPRetriesWhatMayPass(t *testing.T) {
	ctx := context.Background()
	t.Run("503 twice then 200", func(t *testing.T) {
		rc := newOTLPFake(t)
		rc.answer = func(n int, _ *http.Request) (int, http.Header, []byte) {
			if n < 3 {
				return http.StatusServiceUnavailable, nil, nil
			}
			return http.StatusOK, nil, nil
		}
		s, waits := otlpTestSink(t, config.ExportOTLP{URL: rc.URL})
		if err := s.SendMetrics(ctx, []Frame{bigFrame("c", 3)}); err != nil {
			t.Fatal(err)
		}
		if len(rc.requests()) != 3 || !slices.Equal(*waits, []time.Duration{time.Second, 2 * time.Second}) {
			t.Errorf("%d requests, waits %v", len(rc.requests()), *waits)
		}
		// The same body each time.
		reqs := rc.requests()
		if reqs[0].size != reqs[2].size || len(reqs[2].metrics) != 1 {
			t.Errorf("the retry does not resend the same period: %d and %d bytes", reqs[0].size, reqs[2].size)
		}
		if c := s.Counts(); c.Requests != 1 {
			t.Errorf("only the request that went through is counted: %+v", c)
		}
	})
	for _, status := range []int{http.StatusTooManyRequests, http.StatusBadGateway, http.StatusGatewayTimeout} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			rc := newOTLPFake(t)
			rc.answer = func(n int, _ *http.Request) (int, http.Header, []byte) {
				if n == 1 {
					return status, nil, nil
				}
				return http.StatusOK, nil, nil
			}
			s, _ := otlpTestSink(t, config.ExportOTLP{URL: rc.URL})
			if err := s.SendEvents(ctx, []Event{{Cluster: "c", ID: "1", Message: "m"}}); err != nil || len(rc.requests()) != 2 {
				t.Errorf("%d requests, %v", len(rc.requests()), err)
			}
		})
	}
	t.Run("Retry-After in seconds", func(t *testing.T) {
		rc := newOTLPFake(t)
		rc.answer = func(n int, _ *http.Request) (int, http.Header, []byte) {
			if n == 1 {
				return http.StatusTooManyRequests, http.Header{"Retry-After": {"7"}}, nil
			}
			return http.StatusOK, nil, nil
		}
		s, waits := otlpTestSink(t, config.ExportOTLP{URL: rc.URL})
		if err := s.SendMetrics(ctx, []Frame{bigFrame("c", 3)}); err != nil || !slices.Equal(*waits, []time.Duration{7 * time.Second}) {
			t.Errorf("waits %v, %v", *waits, err)
		}
	})
	t.Run("Retry-After as a date", func(t *testing.T) {
		rc := newOTLPFake(t)
		rc.answer = func(n int, _ *http.Request) (int, http.Header, []byte) {
			if n == 1 {
				return http.StatusServiceUnavailable, http.Header{"Retry-After": {time.Now().Add(10 * time.Second).UTC().Format(http.TimeFormat)}}, nil
			}
			return http.StatusOK, nil, nil
		}
		s, waits := otlpTestSink(t, config.ExportOTLP{URL: rc.URL})
		if err := s.SendMetrics(ctx, []Frame{bigFrame("c", 3)}); err != nil || len(*waits) != 1 || (*waits)[0] < 7*time.Second || (*waits)[0] > 10*time.Second {
			t.Errorf("waits %v, %v", *waits, err)
		}
	})
	t.Run("a wait past the period is not waited", func(t *testing.T) {
		rc := newOTLPFake(t)
		rc.answer = func(int, *http.Request) (int, http.Header, []byte) {
			return http.StatusTooManyRequests, http.Header{"Retry-After": {"30"}}, nil
		}
		s, waits := otlpTestSink(t, config.ExportOTLP{URL: rc.URL})
		dctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		err := s.SendMetrics(dctx, []Frame{bigFrame("c", 3)})
		if k := otlpKind(t, err); k != KindUnavailable || len(*waits) != 0 || len(rc.requests()) != 1 {
			t.Errorf("kind %q, waits %v, %d requests", k, *waits, len(rc.requests()))
		}
	})
	t.Run("a target that stays down is given up", func(t *testing.T) {
		rc := newOTLPFake(t)
		rc.answer = func(int, *http.Request) (int, http.Header, []byte) { return http.StatusServiceUnavailable, nil, nil }
		s, waits := otlpTestSink(t, config.ExportOTLP{URL: rc.URL})
		err := s.SendMetrics(ctx, []Frame{bigFrame("c", 3)})
		if k := otlpKind(t, err); k != KindUnavailable || len(rc.requests()) != otlpAttempts || len(*waits) != otlpAttempts-1 {
			t.Errorf("kind %q, %d requests, waits %v", k, len(rc.requests()), *waits)
		}
		// The waits double.
		if (*waits)[0] != time.Second || (*waits)[3] != 8*time.Second {
			t.Errorf("waits %v", *waits)
		}
	})
	t.Run("a stop ends the wait", func(t *testing.T) {
		rc := newOTLPFake(t)
		rc.answer = func(int, *http.Request) (int, http.Header, []byte) { return http.StatusServiceUnavailable, nil, nil }
		sink, err := newOTLP(config.ExportOTLP{URL: rc.URL}, quiet())
		if err != nil {
			t.Fatal(err)
		}
		// The stop comes when the sink waits to try again, not on a timer: a timer can come
		// during the first request, whose end by a stop is another error.
		cctx, cancel := context.WithCancel(ctx)
		s := sink.(*otlpSink)
		wait := s.wait
		s.wait = func(ctx context.Context, d time.Duration) error {
			cancel()
			return wait(ctx, d)
		}
		err = sink.SendMetrics(cctx, []Frame{bigFrame("c", 3)})
		// The wait ended with the stop: no second try came after it.
		if otlpKind(t, err) != KindUnavailable || len(rc.requests()) != 1 {
			t.Errorf("%v after %d requests", err, len(rc.requests()))
		}
	})
}

func TestOTLPDoesNotRetryTheRest(t *testing.T) {
	for _, c := range []struct {
		status int
		kind   string
		// permanent says that no new try can mend it: the target refuses the content
		// itself (400, 422). A wrong url, a size limit, the credentials or the time
		// are mended on the side of the target or of the configuration.
		permanent bool
	}{
		{http.StatusBadRequest, KindRejected, true},
		{http.StatusUnprocessableEntity, KindRejected, true},
		{http.StatusRequestEntityTooLarge, KindRejected, false},
		{http.StatusUnauthorized, KindUnauthorized, false},
		{http.StatusForbidden, KindUnauthorized, false},
		{http.StatusRequestTimeout, KindRejected, false},
		{http.StatusNotFound, KindRejected, false},
		{http.StatusMethodNotAllowed, KindRejected, false},
		{http.StatusUnsupportedMediaType, KindRejected, false},
		{http.StatusInternalServerError, KindRejected, false},
		{http.StatusMovedPermanently, KindRejected, false},
	} {
		t.Run(strconv.Itoa(c.status), func(t *testing.T) {
			rc := newOTLPFake(t)
			rc.answer = func(int, *http.Request) (int, http.Header, []byte) {
				return c.status, http.Header{"Location": {"http://elsewhere.invalid/"}}, []byte("sk-leak in the body")
			}
			s, waits := otlpTestSink(t, config.ExportOTLP{URL: rc.URL + "/path-with-secret", Headers: map[string]string{"X-Api-Key": "sk-leak"}})
			err := s.SendMetrics(context.Background(), []Frame{bigFrame("c", 3)})
			if err == nil {
				t.Fatal("no error")
			}
			if k := otlpKind(t, err); k != c.kind || len(rc.requests()) != 1 || len(*waits) != 0 {
				t.Errorf("kind %q, %d requests, waits %v", k, len(rc.requests()), *waits)
			}
			if Permanent(err) != c.permanent {
				t.Errorf("permanent is %v", Permanent(err))
			}
			for _, secret := range []string{"sk-leak", "path-with-secret", strings.TrimPrefix(rc.URL, "http://"), "elsewhere"} {
				if strings.Contains(err.Error(), secret) {
					t.Errorf("the error tells %q: %v", secret, err)
				}
			}
			if !strings.Contains(err.Error(), strconv.Itoa(c.status)) {
				t.Errorf("the error does not say the status: %v", err)
			}
		})
	}
}

func TestOTLPFailureOfTheNetworkTellsItsKindOnly(t *testing.T) {
	rc := newOTLPFake(t)
	url := rc.URL
	rc.Close()
	s, _ := otlpTestSink(t, config.ExportOTLP{URL: url})
	err := s.SendMetrics(context.Background(), []Frame{bigFrame("c", 3)})
	if k := otlpKind(t, err); k != KindConnect {
		t.Errorf("kind %q", k)
	}
	if strings.Contains(err.Error(), strings.TrimPrefix(url, "http://")) {
		t.Errorf("the error tells the address: %v", err)
	}
}

func TestOTLPCountsWhatTheTargetRefuses(t *testing.T) {
	rc := newOTLPFake(t)
	// An ExportMetricsServiceResponse (or ExportLogsServiceResponse) whose
	// partial_success, field 1, says rejected_* (field 1) and a message (field 2).
	answer := func(rejected int64) []byte {
		var inner []byte
		inner = protowire.AppendTag(inner, 1, protowire.VarintType)
		inner = protowire.AppendVarint(inner, uint64(rejected))
		inner = protowire.AppendTag(inner, 2, protowire.BytesType)
		inner = protowire.AppendString(inner, "the target does not like these")
		out := protowire.AppendTag(nil, 1, protowire.BytesType)
		return protowire.AppendBytes(out, inner)
	}
	rc.answer = func(n int, r *http.Request) (int, http.Header, []byte) {
		if strings.HasSuffix(r.URL.Path, "/v1/logs") {
			return http.StatusOK, http.Header{"Content-Type": {"application/x-protobuf"}}, answer(2)
		}
		return http.StatusOK, http.Header{"Content-Type": {"application/x-protobuf"}}, answer(3)
	}
	var logs strings.Builder
	sink, err := newOTLP(config.ExportOTLP{URL: rc.URL}, otlpLogger(&logs))
	if err != nil {
		t.Fatal(err)
	}
	s := sink.(*otlpSink)
	if err := s.SendMetrics(context.Background(), []Frame{bigFrame("c", 3)}); err != nil {
		t.Fatalf("a partial success is not a failure: %v", err)
	}
	if err := s.SendEvents(context.Background(), []Event{{Cluster: "c", ID: "1", Message: "m"}, {Cluster: "c", ID: "2", Message: "n"}}); err != nil {
		t.Fatal(err)
	}
	c := s.Counts()
	if c.RejectedPoints != 3 || c.RejectedRecords != 2 || c.Records != 2 || c.Points == 0 {
		t.Errorf("counts: %+v", c)
	}
	if !strings.Contains(logs.String(), "rejected=3") || !strings.Contains(logs.String(), "rejected=2") {
		t.Errorf("the log does not tell what was refused: %q", logs.String())
	}
	if strings.Contains(logs.String(), "does not like") {
		t.Errorf("the message of the target is in the log: %q", logs.String())
	}
}

func TestOTLPCheck(t *testing.T) {
	ctx := context.Background()
	t.Run("both endpoints", func(t *testing.T) {
		rc := newOTLPFake(t)
		s, _ := otlpTestSink(t, config.ExportOTLP{URL: rc.URL + "/otlp/", Headers: map[string]string{"X-Key": "v"}})
		if err := s.Check(ctx); err != nil {
			t.Fatal(err)
		}
		reqs := rc.requests()
		if len(reqs) != 2 || reqs[0].path != "/otlp/v1/metrics" || reqs[1].path != "/otlp/v1/logs" {
			t.Fatalf("requests: %+v", reqs)
		}
		for _, r := range reqs {
			if r.size != 0 || len(r.metrics)+len(r.logs) != 0 || r.header.Get("X-Key") != "v" {
				t.Errorf("a check sends no figure and the headers: %+v", r)
			}
		}
	})
	t.Run("headers refused", func(t *testing.T) {
		rc := newOTLPFake(t)
		rc.answer = func(int, *http.Request) (int, http.Header, []byte) { return http.StatusUnauthorized, nil, nil }
		s, _ := otlpTestSink(t, config.ExportOTLP{URL: rc.URL})
		if k := otlpKind(t, s.Check(ctx)); k != KindUnauthorized {
			t.Errorf("kind %q", k)
		}
	})
	t.Run("no logs", func(t *testing.T) {
		rc := newOTLPFake(t)
		rc.answer = func(_ int, r *http.Request) (int, http.Header, []byte) {
			if strings.HasSuffix(r.URL.Path, "/v1/logs") {
				return http.StatusNotFound, nil, nil
			}
			return http.StatusOK, nil, nil
		}
		s, _ := otlpTestSink(t, config.ExportOTLP{URL: rc.URL})
		err := s.Check(ctx)
		var e *Error
		if !errors.As(err, &e) || e.Kind != KindRejected || !strings.Contains(e.Detail, "logs") {
			t.Errorf("%v", err)
		}
	})
}

func TestOTLPTrustsTheCAOfTheSection(t *testing.T) {
	rc := newOTLPFakeTLS(t)
	dir := t.TempDir()
	ca := filepath.Join(dir, "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: rc.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	s, _ := otlpTestSink(t, config.ExportOTLP{URL: rc.URL, CAFile: ca})
	if err := s.SendMetrics(ctx, []Frame{bigFrame("c", 3)}); err != nil {
		t.Fatalf("with the CA: %v", err)
	}
	if len(rc.requests()) != 1 {
		t.Errorf("%d requests", len(rc.requests()))
	}

	// Without it the server is not verified, and the kind says so.
	s, _ = otlpTestSink(t, config.ExportOTLP{URL: rc.URL})
	if k := otlpKind(t, s.SendMetrics(ctx, []Frame{bigFrame("c", 3)})); k != KindTLS {
		t.Errorf("without the CA: kind %q", k)
	}

	// A file that is no CA is told at the start, not at the first period.
	bad := filepath.Join(dir, "bad.pem")
	os.WriteFile(bad, []byte("not a certificate"), 0o600)
	if _, err := newOTLP(config.ExportOTLP{URL: rc.URL, CAFile: bad}, quiet()); err == nil {
		t.Error("a CA file with no certificate")
	}
	if _, err := newOTLP(config.ExportOTLP{URL: rc.URL, CAFile: filepath.Join(dir, "missing.pem")}, quiet()); err == nil {
		t.Error("a CA file that is missing")
	}
}

func TestOTLPSendsTheEventsAsLogs(t *testing.T) {
	rc := newOTLPFake(t)
	s, _ := otlpTestSink(t, config.ExportOTLP{URL: rc.URL, Headers: map[string]string{"Authorization": "Bearer s3cret"}})
	ctx := context.Background()
	// The metrics tell the name of the cluster, which the events do not know.
	if err := s.SendMetrics(ctx, []Frame{{Cluster: "prod", Name: "Production", KafkaID: "kid", At: at0}}); err != nil {
		t.Fatal(err)
	}
	events := []Event{
		{Cluster: "prod", ID: "history:1", At: at0, Source: SourceHistory, Type: "partition_offline", Severity: "severe", Subject: "orders/0",
			Message: "Partition orders/0 went offline", Link: "/clusters/prod/topics/orders", Fields: map[string]string{"from": "1", "isr": ""}},
		{Cluster: "other", ID: "action:9", At: at0.Add(time.Second), Source: SourceAction, Type: "reassign", Message: "Plan started"},
		{Cluster: "prod", ID: "alert:2", At: at0.Add(2 * time.Second), Source: SourceAlert, Type: "start", Severity: "warn", Message: "Group g1 is behind"},
		{Cluster: "prod", ID: "history:2", Source: SourceHistory, Type: "topic_created", Severity: "info", Message: "Topic created"},
	}
	before := time.Now()
	if err := s.SendEvents(ctx, events); err != nil {
		t.Fatal(err)
	}
	after := time.Now()
	reqs := rc.requests()
	if len(reqs) != 2 || reqs[1].path != "/v1/logs" || reqs[1].encoding != "gzip" || reqs[1].header.Get("Authorization") != "Bearer s3cret" ||
		reqs[1].header.Get("Content-Type") != "application/x-protobuf" {
		t.Fatalf("requests: %+v", reqs)
	}
	logs := reqs[1].logs
	if len(logs) != 2 {
		t.Fatalf("%d resources, one per cluster expected", len(logs))
	}
	byAlias := map[string]*lpb.ResourceLogs{}
	for _, rl := range logs {
		attrs := otlpResourceAttrs(rl.Resource.Attributes)
		if attrs["service.name"] != "koncierge" || attrs["service.version"] != buildinfo.Version {
			t.Errorf("resource: %v", attrs)
		}
		byAlias[attrs["kafka.cluster.alias"]] = rl
		if len(rl.ScopeLogs) != 1 || rl.ScopeLogs[0].Scope.Name != "koncierge/export" {
			t.Errorf("scope: %+v", rl.ScopeLogs)
		}
	}
	prod, other := byAlias["Production"], byAlias["other"]
	if prod == nil || other == nil {
		t.Fatalf("aliases: %v", slices.Collect(maps.Keys(byAlias)))
	}
	if a := otlpResourceAttrs(prod.Resource.Attributes); a["kafka.cluster.id"] != "kid" || a["koncierge.cluster"] != "prod" {
		t.Errorf("prod: %v", a)
	}
	if a := otlpResourceAttrs(other.Resource.Attributes); a["koncierge.cluster"] != "other" {
		t.Errorf("other: %v", a)
	} else if _, ok := a["kafka.cluster.id"]; ok {
		t.Errorf("other: %v", a)
	}

	recs := prod.ScopeLogs[0].LogRecords
	if len(recs) != 3 {
		t.Fatalf("%d records for prod", len(recs))
	}
	r := recs[0]
	attrs := map[string]string{}
	for _, kv := range r.Attributes {
		attrs[kv.Key] = otlpText(kv.Value)
	}
	wantAttrs := map[string]string{"event.id": "history:1", "event.source": "history", "event.type": "partition_offline", "subject": "orders/0",
		"url.path": "/clusters/prod/topics/orders", "koncierge.from": "1", "koncierge.isr": ""}
	if !maps.Equal(attrs, wantAttrs) {
		t.Errorf("attributes: %v, want %v", attrs, wantAttrs)
	}
	if otlpText(r.Body) != "Partition orders/0 went offline" || r.SeverityNumber != lpb.SeverityNumber_SEVERITY_NUMBER_ERROR || r.SeverityText != "severe" {
		t.Errorf("body %q, severity %v %q", otlpText(r.Body), r.SeverityNumber, r.SeverityText)
	}
	if r.TimeUnixNano != uint64(at0.UnixNano()) || r.ObservedTimeUnixNano < uint64(before.UnixNano()) || r.ObservedTimeUnixNano > uint64(after.UnixNano()) {
		t.Errorf("time %d, observed %d", r.TimeUnixNano, r.ObservedTimeUnixNano)
	}
	if recs[1].SeverityNumber != lpb.SeverityNumber_SEVERITY_NUMBER_WARN || recs[1].SeverityText != "warn" {
		t.Errorf("warn: %v %q", recs[1].SeverityNumber, recs[1].SeverityText)
	}
	if recs[2].SeverityNumber != lpb.SeverityNumber_SEVERITY_NUMBER_INFO || recs[2].TimeUnixNano != 0 {
		t.Errorf("info: %v, time %d", recs[2].SeverityNumber, recs[2].TimeUnixNano)
	}
	// An event with no severity, no link and no subject: information, the three identifiers only.
	o := other.ScopeLogs[0].LogRecords[0]
	if len(o.Attributes) != 3 || o.SeverityNumber != lpb.SeverityNumber_SEVERITY_NUMBER_INFO || o.SeverityText != "" {
		t.Errorf("other: %+v", o)
	}
	if c := s.Counts(); c.Records != 4 {
		t.Errorf("counts: %+v", c)
	}
}

func TestOTLPCutsTheEventsToo(t *testing.T) {
	rc := newOTLPFake(t)
	s, _ := otlpTestSink(t, config.ExportOTLP{URL: rc.URL})
	const n = 2*otlpMaxItems + 10
	events := make([]Event, n)
	for i := range events {
		events[i] = Event{Cluster: "c" + strconv.Itoa(i%2), ID: strconv.Itoa(i), At: at0, Source: SourceHistory, Type: "t", Message: "m"}
	}
	if err := s.SendEvents(context.Background(), events); err != nil {
		t.Fatal(err)
	}
	reqs := rc.requests()
	seen := map[string]bool{}
	for i, req := range reqs {
		records := 0
		for _, rl := range req.logs {
			for _, sl := range rl.ScopeLogs {
				for _, rec := range sl.LogRecords {
					records++
					for _, kv := range rec.Attributes {
						if kv.Key == "event.id" {
							if seen[otlpText(kv.Value)] {
								t.Errorf("event %s sent twice", otlpText(kv.Value))
							}
							seen[otlpText(kv.Value)] = true
						}
					}
				}
			}
		}
		if records > otlpMaxItems {
			t.Errorf("request %d holds %d records", i, records)
		}
	}
	if len(reqs) != 3 || len(seen) != n {
		t.Errorf("%d requests, %d events of %d", len(reqs), len(seen), n)
	}
}

// A request of events that the target refuses for good is not tried again and does
// not stop the ones that follow; the error says it is permanent and how many
// records went with it. Any other failure that comes with it is not permanent.
func TestOTLPARefusedRequestOfEventsHoldsBackNothingElse(t *testing.T) {
	const n = 2*otlpMaxItems + 10
	events := make([]Event, n)
	for i := range events {
		events[i] = Event{Cluster: "c", ID: strconv.Itoa(i), At: at0, Source: SourceHistory, Type: "t", Message: "m"}
	}
	statuses := func(codes ...int) func(int, *http.Request) (int, http.Header, []byte) {
		return func(call int, _ *http.Request) (int, http.Header, []byte) { return codes[call-1], nil, nil }
	}

	rc := newOTLPFake(t)
	rc.answer = statuses(http.StatusOK, http.StatusBadRequest, http.StatusOK)
	s, waits := otlpTestSink(t, config.ExportOTLP{URL: rc.URL})
	err := s.SendEvents(context.Background(), events)
	var e *Error
	if !errors.As(err, &e) || e.Kind != KindRejected || !e.Permanent || e.Refused != otlpMaxItems {
		t.Fatalf("error %#v", err)
	}
	if len(rc.requests()) != 3 || len(*waits) != 0 {
		t.Errorf("%d requests, waits %v: the third was not sent after the second was refused", len(rc.requests()), *waits)
	}
	if c := s.Counts(); c.Records != n-otlpMaxItems || c.Requests != 2 {
		t.Errorf("counts: %+v", c)
	}

	// The credentials are not accepted after a request that was refused for good: that is
	// the failure, and the send stops there.
	rc = newOTLPFake(t)
	rc.answer = statuses(http.StatusBadRequest, http.StatusUnauthorized)
	s, _ = otlpTestSink(t, config.ExportOTLP{URL: rc.URL})
	err = s.SendEvents(context.Background(), events)
	if otlpKind(t, err) != KindUnauthorized || Permanent(err) || len(rc.requests()) != 2 {
		t.Errorf("error %v, %d requests", err, len(rc.requests()))
	}

	// A request that goes through at once is not an error.
	rc = newOTLPFake(t)
	s, _ = otlpTestSink(t, config.ExportOTLP{URL: rc.URL})
	if err := s.SendEvents(context.Background(), events[:10]); err != nil {
		t.Errorf("error %v", err)
	}
}

// An endpoint that does not exist (404), that is not for POST (405) or that does
// not take protobuf (415), or a limit of size (413), is a configuration to mend:
// the events stay where they are, nothing is given up, and they all reach the
// target once it is mended. The kind is the one /metrics shows.
func TestOTLPEventsWaitForAnEndpointThatIsMended(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusUnsupportedMediaType, http.StatusRequestEntityTooLarge} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			rc := newOTLPFake(t)
			var answer atomic.Int64
			answer.Store(int64(status))
			rc.answer = func(int, *http.Request) (int, http.Header, []byte) { return int(answer.Load()), nil, nil }
			s, _ := otlpTestSink(t, config.ExportOTLP{URL: rc.URL})
			f := newFeed("audit")
			r := runnerOf(f, quiet(), s)
			tg, ctx := r.sinks[0], context.Background()
			r.pump(ctx, tg) // the target begins at the end of the stream
			f.add("audit", 3)

			r.pump(ctx, tg)
			r.pump(ctx, tg)
			st := statsOf(r, "otlp")
			if f.place("otlp", "audit") != (Cursor{}) || st.EventsSent != 0 || st.EventsRejected != 0 || st.EventErrors != 2 {
				t.Fatalf("place %+v, stats %+v: events were given up for an endpoint that can be mended", f.place("otlp", "audit"), st)
			}
			if tg.eventFailing["audit"] != KindRejected {
				t.Errorf("failing %q, want %q", tg.eventFailing["audit"], KindRejected)
			}

			answer.Store(http.StatusOK)
			r.pump(ctx, tg)
			st = statsOf(r, "otlp")
			if f.place("otlp", "audit") != (Cursor{ID: 3}) || st.EventsSent != 3 || st.EventsRejected != 0 {
				t.Errorf("place %+v, stats %+v: the events did not follow", f.place("otlp", "audit"), st)
			}
		})
	}
}

// An event that belongs to no cluster, such as an entry of the audit trail, still
// names Koncierge, and says nothing of a cluster it has none of.
func TestOTLPAnEventWithoutClusterStillNamesKoncierge(t *testing.T) {
	rc := newOTLPFake(t)
	s, _ := otlpTestSink(t, config.ExportOTLP{URL: rc.URL})
	events := []Event{{ID: "audit:1", At: at0, Source: SourceAudit, Type: "login", Message: "ana signed in"}, {Cluster: "prod", ID: "history:1", At: at0, Source: SourceHistory, Type: "t", Message: "m"}}
	if err := s.SendEvents(context.Background(), events); err != nil {
		t.Fatal(err)
	}
	logs := rc.requests()[0].logs
	if len(logs) != 2 {
		t.Fatalf("%d resources", len(logs))
	}
	want := map[string]string{"service.name": "koncierge", "service.version": buildinfo.Version}
	if got := otlpResourceAttrs(logs[0].Resource.Attributes); !maps.Equal(got, want) {
		t.Errorf("resource of the audit trail: %v, want %v", got, want)
	}
	if got := otlpResourceAttrs(logs[1].Resource.Attributes); got["service.name"] != "koncierge" || got["koncierge.cluster"] != "prod" {
		t.Errorf("resource of a cluster: %v", got)
	}
}

func TestOTLPSendsNothingToAnEmptyPeriod(t *testing.T) {
	rc := newOTLPFake(t)
	s, _ := otlpTestSink(t, config.ExportOTLP{URL: rc.URL})
	if err := s.SendMetrics(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if err := s.SendEvents(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if n := len(rc.requests()); n != 0 {
		t.Errorf("%d requests for nothing", n)
	}
}

func TestOTLPHostHeaderAndNoRedirect(t *testing.T) {
	var (
		mu   sync.Mutex
		host string
		hits int
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits++
		host = r.Host
		mu.Unlock()
		http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	s, _ := otlpTestSink(t, config.ExportOTLP{URL: srv.URL, Headers: map[string]string{"Host": "collector.internal"}})
	err := s.Check(context.Background())
	mu.Lock()
	defer mu.Unlock()
	if otlpKind(t, err) != KindRejected || hits != 1 || host != "collector.internal" {
		t.Errorf("kind of %v, %d hits, host %q: the redirect was followed or the Host not sent", err, hits, host)
	}
}

// The sink the runner builds from the section sends the periods it is given, and
// the runner counts them.
func TestOTLPThroughTheRunner(t *testing.T) {
	rc := newOTLPFake(t)
	cfg := config.Export{Interval: time.Minute, MaxSeries: 1_000_000,
		OTLP: &config.ExportOTLP{URL: rc.URL, Headers: map[string]string{"X-Token": "t"}}}
	frame := Build(fixture(), cfg.MaxSeries)
	clk := clock.NewManual(at0)
	// Each period reads the cluster again: a frame whose date has not moved is not
	// sent twice.
	var reads atomic.Int64
	src := &fakeSource{frames: func() []Frame {
		f := frame
		f.At = f.At.Add(time.Duration(reads.Add(1)) * time.Minute)
		return []Frame{f}
	}}
	r, err := FromConfig(&cfg, src, clk, quiet())
	if err != nil || r == nil {
		t.Fatalf("%v, %v", r, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.Run(ctx); close(done) }()
	defer func() {
		cancel()
		<-done
	}()
	for i := 1; i <= 2; i++ {
		clk.BlockUntil(1)
		clk.Advance(time.Minute)
		eventually(t, "a period sent", func() bool { return statsOf(r, "otlp").PeriodsSent == int64(i) && idle(r) })
	}
	st := statsOf(r, "otlp")
	if st.Errors != 0 || st.SeriesSent != int64(2*frame.Series) {
		t.Errorf("stats: %+v", st)
	}
	if n := len(rc.requests()); n != 2 {
		t.Errorf("%d requests for two periods", n)
	}
	for _, req := range rc.requests() {
		if req.path != "/v1/metrics" || req.header.Get("X-Token") != "t" {
			t.Errorf("request: %+v", req)
		}
	}

	// When the target fails, the runner tells the kind and nothing else.
	rc.answer = func(int, *http.Request) (int, http.Header, []byte) { return http.StatusUnauthorized, nil, nil }
	clk.BlockUntil(1)
	clk.Advance(time.Minute)
	eventually(t, "a period failed", func() bool { return statsOf(r, "otlp").Errors == 1 && idle(r) })
	if st := statsOf(r, "otlp"); st.LastErrorKind != KindUnauthorized {
		t.Errorf("stats: %+v", st)
	}
}

func otlpLogger(w io.Writer) *slog.Logger { return slog.New(slog.NewTextHandler(w, nil)) }
