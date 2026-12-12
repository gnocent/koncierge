package brokermetrics

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"koncierge/internal/promtext"
)

// The recordings in testdata are the real answers of one broker (KRaft combined
// mode) of Kafka 3.9.2 and of Kafka 4.4.0, with a producer and a consumer at work,
// two answers ten seconds apart ("a" and "b"):
//
//	kafka39-jolokia-*   Jolokia 1.7.2, the request of JolokiaRequest()
//	kafka44-jolokia-*   Jolokia 2.6.3
//	*-prom-ours-*       jmx_exporter 1.0.1 with banc-consoles/collect/jmx-exporter-kafka.yml
//	*-prom-upstream-classic-a  jmx_exporter 1.0.1 with the Kafka example of its project, as
//	                    it is (banc-consoles/collect/upstream/kafka-2_0_0.yml)
//	*-prom-upstream-kraft-a    the same with the KRaft example (kafka-kraft-3_0_0.yml)
//
// banc-consoles/collect/record.sh records them again. A test that fails after a
// change of the catalog means that they must be.

var versions = []string{"kafka39", "kafka44"}

func recording(t *testing.T, file string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + file)
	if err != nil {
		t.Fatalf("%v (record.sh brokers records it)", err)
	}
	return data
}

// readRecording gives the recording to a reader as the agent would, and reads it.
func readRecording(t *testing.T, r Reader, file string, opts ...func(*Endpoint)) (Sample, error) {
	t.Helper()
	data := recording(t, file)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) { w.Write(data) }))
	defer srv.Close()
	e := endpointOf(t, srv)
	for _, o := range opts {
		o(&e)
	}
	return r.Read(context.Background(), e)
}

// kind describes how a recording is read.
type kind struct {
	name   string
	file   func(version, snap string) string
	reader func() Reader
	// missing is what the recording lacks, and why.
	missing []Metric
}

var kinds = []kind{
	{"jolokia", func(v, s string) string { return v + "-jolokia-" + s + ".json" }, func() Reader { return NewJolokia(Options{}) },
		// KRaft: no ZooKeeper-mode election meter, on 3.9 and on 4.4.
		[]Metric{LeaderElections}},
	{"prometheus with our rules", func(v, s string) string { return v + "-prom-ours-" + s + ".txt" }, func() Reader { return NewPrometheus(Options{}) },
		[]Metric{LeaderElections}},
}

func TestRecordedAnswersGiveTheCompleteNormalizedSet(t *testing.T) {
	for _, v := range versions {
		for _, k := range kinds {
			for _, snap := range []string{"a", "b"} {
				file := k.file(v, snap)
				s, err := readRecording(t, k.reader(), file)
				if err != nil {
					t.Errorf("%s: %v", file, err)
					continue
				}
				if !slices.Equal(s.Missing, k.missing) {
					t.Errorf("%s: missing %v, want %v", file, s.Missing, k.missing)
				}
				if len(s.MissingRequired()) != 0 {
					t.Errorf("%s: required and missing: %v", file, s.MissingRequired())
				}
				if len(s.Gauges)+len(s.Counters) != len(catalog)-len(k.missing) {
					t.Errorf("%s: %d values for %d metrics", file, len(s.Gauges)+len(s.Counters), len(catalog)-len(k.missing))
				}
				if s.Diag.NonNumeric != 0 {
					t.Errorf("%s: %d unusable values (%s)", file, s.Diag.NonNumeric, s.Diag.FirstProblem)
				}
				checkPlausible(t, file, s)
			}
		}
	}
}

// checkPlausible checks what the numbers of a live broker must satisfy.
func checkPlausible(t *testing.T, file string, s Sample) {
	t.Helper()
	g, c := s.Gauges, s.Counters
	if c[MessagesIn] < 5000 || c[BytesIn] < 1e6 || c[BytesOut] < 1e6 {
		t.Errorf("%s: no traffic in the counters: %v", file, c)
	}
	if c[RequestHandlerIdle] < 1e9 {
		t.Errorf("%s: handler idle %v", file, c[RequestHandlerIdle])
	}
	if g[ActiveController] != 1 || g[OfflinePartitions] != 0 || g[UnderReplicatedPartition] != 0 {
		t.Errorf("%s: a healthy single broker: active %v offline %v under-replicated %v", file, g[ActiveController], g[OfflinePartitions], g[UnderReplicatedPartition])
	}
	if idle := g[NetworkIdle]; idle <= 0 || idle > 1 {
		t.Errorf("%s: network idle %v", file, idle)
	}
	if cpu := g[ProcessCPU]; cpu <= 0 || cpu > 1 {
		t.Errorf("%s: process cpu %v", file, cpu)
	}
	if heap := g[HeapUsed]; heap < 5e7 || heap > 6e8 { // -Xmx512m
		t.Errorf("%s: heap %v", file, heap)
	}
	if g[ProduceP99] <= 0 || g[ProduceP99] > 1e5 {
		t.Errorf("%s: produce p99 %v", file, g[ProduceP99])
	}
	if _, ok := g[FetchFollowerP99]; !ok || g[FetchFollowerP99] != 0 {
		t.Errorf("%s: a single broker has no follower: p99 %v", file, g[FetchFollowerP99])
	}
}

// upstreams are the two Kafka examples of the jmx_exporter project: kafka-2_0_0.yml and
// kafka-kraft-3_0_0.yml (which adds the rules of the raft and metadata metrics).
var upstreams = []string{"classic", "kraft"}

func TestRecordedOfficialExamplesHaveEverythingButTheCPU(t *testing.T) {
	for _, v := range versions {
		for _, ex := range upstreams {
			file := v + "-prom-upstream-" + ex + "-a.txt"
			s, err := readRecording(t, NewPrometheus(Options{}), file)
			if err != nil {
				t.Fatalf("%s: %v", file, err)
			}
			// The examples have no rule for java.lang:OperatingSystem, and the agent's own
			// process_cpu_seconds_total is a number of cores, not a share of the machine. Nor do
			// they have the mean of the requests: only the rules file of Koncierge does.
			if !slices.Equal(s.Missing, []Metric{LeaderElections, ProcessCPU, ProduceMean, FetchConsumerMean, FetchFollowerMean}) || !slices.Equal(s.MissingRequired(), []Metric{ProcessCPU}) {
				t.Errorf("%s: missing %v", file, s.Missing)
			}
			if s.Diag.Entries < 3000 || s.Diag.Skipped != 0 {
				t.Errorf("%s: diag %+v", file, s.Diag)
			}
			checkPlausible(t, file, withCPU(s))
			// The page of the generic rules is large: a limit that is too small says so.
			_, err = readRecording(t, NewPrometheus(Options{MaxBytes: 64 << 10}), file)
			if !errors.Is(err, promtext.ErrTooLarge) || !strings.Contains(err.Error(), "rules file of Koncierge") {
				t.Errorf("%s with a small limit: %v", file, err)
			}
		}
	}
}

// The two examples differ in rules the reader does not use (the kraft one adds those of
// the raft and metadata metrics): they give the same normalized metrics, from the same series.
func TestTheTwoOfficialExamplesGiveTheSameMetrics(t *testing.T) {
	for _, v := range versions {
		classic, err := readRecording(t, NewPrometheus(Options{}), v+"-prom-upstream-classic-a.txt")
		if err != nil {
			t.Fatal(err)
		}
		kraft, err := readRecording(t, NewPrometheus(Options{}), v+"-prom-upstream-kraft-a.txt")
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(classic.Missing, kraft.Missing) || len(classic.Gauges) != len(kraft.Gauges) || len(classic.Counters) != len(kraft.Counters) || classic.AllPools != kraft.AllPools {
			t.Errorf("%s: classic %+v, kraft %+v", v, classic, kraft)
		}
		if kraft.Diag.Entries <= classic.Diag.Entries {
			t.Errorf("%s: the kraft example should export more series: %d, %d", v, kraft.Diag.Entries, classic.Diag.Entries)
		}
	}
}

// Kafka 3.9 has one counter for the idle time of every request handler pool of the JVM,
// Kafka 4.x a counter of the broker's own pool: the sample says which one it holds, the
// collector needs it to read the ratio of a node that is a controller too.
func TestTheSampleSaysWhichPoolsTheIdleTimeCounts(t *testing.T) {
	for _, v := range versions {
		want := v == "kafka39"
		files := map[string]Reader{
			v + "-jolokia-a.json":              NewJolokia(Options{}),
			v + "-prom-ours-a.txt":             NewPrometheus(Options{}),
			v + "-prom-upstream-classic-a.txt": NewPrometheus(Options{}),
			v + "-prom-upstream-kraft-a.txt":   NewPrometheus(Options{}),
		}
		for file, r := range files {
			s, err := readRecording(t, r, file)
			if err != nil {
				t.Fatalf("%s: %v", file, err)
			}
			if s.AllPools != want {
				t.Errorf("%s: AllPools %v, want %v", file, s.AllPools, want)
			}
		}
	}
}

// withCPU adds the value that the official example cannot give, for checkPlausible.
func withCPU(s Sample) Sample {
	g := map[Metric]float64{ProcessCPU: 0.5}
	for k, v := range s.Gauges {
		g[k] = v
	}
	s.Gauges = g
	return s
}

// The request that the Jolokia reader posts is the one the recordings answered:
// same MBeans (whatever the order of their keys), same attributes, same order.
func TestRecordedJolokiaAnswersTheCurrentRequest(t *testing.T) {
	for _, v := range versions {
		file := v + "-jolokia-a.json"
		var entries []struct {
			Request struct {
				MBean     string
				Attribute json.RawMessage
			}
			Status int
		}
		if err := json.Unmarshal(recording(t, file), &entries); err != nil {
			t.Fatal(err)
		}
		if len(entries) != len(jolokiaReads) {
			t.Fatalf("%s: %d answers, %d reads: record again", file, len(entries), len(jolokiaReads))
		}
		for i, r := range jolokiaReads {
			e := entries[i]
			if canonicalName(e.Request.MBean) != canonicalName(r.MBean) {
				t.Errorf("%s read %d: %s, want %s", file, i, e.Request.MBean, r.MBean)
			}
			attr := strings.Trim(string(e.Request.Attribute), `[]"`)
			if attr != r.Attribute {
				t.Errorf("%s read %d: attribute %s, want %s", file, i, attr, r.Attribute)
			}
		}
		// The two generations say an absent MBean in their own way.
		for _, e := range entries {
			if e.Status != 200 && e.Status != 404 {
				t.Errorf("%s: status %d for %s", file, e.Status, e.Request.MBean)
			}
		}
	}
}

// canonicalName orders the keys of an MBean name, as Jolokia's canonical naming does.
func canonicalName(name string) string {
	domain, props, _ := strings.Cut(name, ":")
	keys := strings.Split(props, ",")
	slices.Sort(keys)
	return domain + ":" + strings.Join(keys, ",")
}

// Kafka 4.x counts the broker's own request handler pool apart; 3.9 only has the
// counter of all the pools of the process.
func TestRecordedHandlerIdleComesFromTheBrokerPoolWhenThereIsOne(t *testing.T) {
	for _, v := range versions {
		raw := recording(t, v+"-jolokia-a.json")
		var entries []struct {
			Request struct{ MBean string }
			Value   map[string]json.RawMessage
		}
		if err := json.Unmarshal(raw, &entries); err != nil {
			t.Fatal(err)
		}
		by := map[string]float64{}
		for _, e := range entries {
			if raw, ok := e.Value["Count"]; ok && strings.Contains(e.Request.MBean, "RequestHandlerAvgIdlePercent") {
				var f float64
				if err := json.Unmarshal(raw, &f); err != nil {
					t.Fatal(err)
				}
				by[canonicalName(e.Request.MBean)] = f
			}
		}
		broker := by["kafka.server:name=BrokerRequestHandlerAvgIdlePercent,type=KafkaRequestHandlerPool"]
		all := by["kafka.server:name=RequestHandlerAvgIdlePercent,type=KafkaRequestHandlerPool"]
		s, err := readRecording(t, NewJolokia(Options{}), v+"-jolokia-a.json")
		if err != nil {
			t.Fatal(err)
		}
		want := all
		if v == "kafka44" {
			want = broker
			if broker == 0 || broker == all {
				t.Fatalf("%s: the recording should have both counters: %v", v, by)
			}
		} else if broker != 0 {
			t.Fatalf("%s: Kafka 3.9 has no broker pool counter: %v", v, by)
		}
		if s.Counters[RequestHandlerIdle] != want {
			t.Errorf("%s jolokia: %v, want %v", v, s.Counters[RequestHandlerIdle], want)
		}
		// The jmx_exporter: with our rules and with the example.
		ours, err := readRecording(t, NewPrometheus(Options{}), v+"-prom-ours-a.txt")
		if err != nil {
			t.Fatal(err)
		}
		ourSeries := `koncierge_broker_request_handler_idle_ns_total{pool="all"}`
		exampleSeries := `kafka_server_kafkarequesthandlerpool_requesthandleravgidlepercent_count_total`
		if v == "kafka44" {
			ourSeries = `koncierge_broker_request_handler_idle_ns_total{pool="broker"}`
			exampleSeries = `kafka_server_kafkarequesthandlerpool_brokerrequesthandleravgidlepercent_count_total`
		}
		wantOurs := firstValue(t, recording(t, v+"-prom-ours-a.txt"), ourSeries)
		if ours.Counters[RequestHandlerIdle] != wantOurs {
			t.Errorf("%s: ours %v (%v)", v, ours.Counters[RequestHandlerIdle], wantOurs)
		}
		for _, ex := range upstreams {
			file := v + "-prom-upstream-" + ex + "-a.txt"
			off, err := readRecording(t, NewPrometheus(Options{}), file)
			if err != nil {
				t.Fatal(err)
			}
			if wantOff := firstValue(t, recording(t, file), exampleSeries); off.Counters[RequestHandlerIdle] != wantOff {
				t.Errorf("%s: example %v (%v)", file, off.Counters[RequestHandlerIdle], wantOff)
			}
		}
	}
}

// firstValue finds the value of a series by its exact name and labels in a page.
func firstValue(t *testing.T, page []byte, series string) float64 {
	t.Helper()
	for _, line := range strings.Split(string(page), "\n") {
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

// The agents are interrogated a few hundred milliseconds apart, with traffic at
// 440 KB/s: the counters agree within what that moves, the rates within a few percent.
func TestRecordedAgentsAgree(t *testing.T) {
	for _, v := range versions {
		for _, snap := range []string{"a", "b"} {
			j, err := readRecording(t, NewJolokia(Options{}), v+"-jolokia-"+snap+".json")
			if err != nil {
				t.Fatal(err)
			}
			p, err := readRecording(t, NewPrometheus(Options{}), v+"-prom-ours-"+snap+".txt")
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range []Metric{BytesIn, BytesOut, MessagesIn, RequestHandlerIdle} {
				if rel := relDiff(j.Counters[m], p.Counters[m]); rel > 0.12 {
					t.Errorf("%s-%s %s: jolokia %v, prometheus %v", v, snap, m, j.Counters[m], p.Counters[m])
				}
			}
			for _, m := range []Metric{BytesRejected, ProduceFailed, FetchFailed, IsrShrinks, IsrExpands, UncleanLeaderElections} {
				if j.Counters[m] != p.Counters[m] {
					t.Errorf("%s-%s %s: jolokia %v, prometheus %v", v, snap, m, j.Counters[m], p.Counters[m])
				}
			}
			for _, m := range []Metric{ActiveController, OfflinePartitions, UnderReplicatedPartition, RequestQueueSize, FetchFollowerP99} {
				if j.Gauges[m] != p.Gauges[m] {
					t.Errorf("%s-%s %s: jolokia %v, prometheus %v", v, snap, m, j.Gauges[m], p.Gauges[m])
				}
			}
		}
	}
}

func relDiff(a, b float64) float64 {
	if a == b {
		return 0
	}
	return math.Abs(a-b) / math.Max(math.Abs(a), math.Abs(b))
}

func recordedPair(t *testing.T, r Reader, version, name string, ext string) (Sample, Sample) {
	t.Helper()
	a, err := readRecording(t, r, version+"-"+name+"-a."+ext)
	if err != nil {
		t.Fatal(err)
	}
	b, err := readRecording(t, r, version+"-"+name+"-b."+ext)
	if err != nil {
		t.Fatal(err)
	}
	// The second answer was recorded ten seconds after the first.
	a.At, b.At = t0, t0.Add(10*time.Second)
	return a, b
}

func TestRecordedRates(t *testing.T) {
	type agent struct {
		name, ext string
		reader    Reader
	}
	for _, v := range versions {
		var all []RateSet
		for _, ag := range []agent{{"jolokia", "json", NewJolokia(Options{})}, {"prom-ours", "txt", NewPrometheus(Options{})}} {
			a, b := recordedPair(t, ag.reader, v, ag.name, ag.ext)
			rs := Rates(a, b)
			all = append(all, rs)
			w := v + " " + ag.name
			if rs.Interval != 10*time.Second || len(rs.Reset) != 0 {
				t.Errorf("%s: %+v", w, rs)
			}
			// 2,000 messages of 200 bytes per second were produced, and consumed.
			if m := rs.Values[MessagesIn]; m < 1500 || m > 2600 {
				t.Errorf("%s: %v messages/s", w, m)
			}
			if in := rs.Values[BytesIn]; in < 3e5 || in > 7e5 {
				t.Errorf("%s: %v bytes in/s", w, in)
			}
			if out := rs.Values[BytesOut]; out < 3e5 || out > 8e5 {
				t.Errorf("%s: %v bytes out/s", w, out)
			}
			for _, m := range []Metric{BytesRejected, ProduceFailed, FetchFailed, IsrShrinks, IsrExpands, UncleanLeaderElections} {
				if x, ok := rs.Values[m]; !ok || x != 0 {
					t.Errorf("%s: %s = %v (%v), want 0", w, m, x, ok)
				}
			}
			idle := rs.Values[RequestHandlerIdle]
			if v == "kafka39" {
				// One counter for the two pools of the process (broker and controller in
				// the same JVM), which both add their idle time to it: nearly 2 when idle.
				if idle < 1.5 || idle > 2.1 {
					t.Errorf("%s: handler idle %v, want about 2 (two pools)", w, idle)
				}
			} else if idle < 0.5 || idle > 1.05 {
				t.Errorf("%s: handler idle %v, want below 1 (the broker pool)", w, idle)
			}
			if _, ok := rs.Values[LeaderElections]; ok {
				t.Errorf("%s: a rate for a meter that does not exist", w)
			}
		}
		for _, m := range []Metric{BytesIn, BytesOut, MessagesIn, RequestHandlerIdle} {
			if rel := relDiff(all[0].Values[m], all[1].Values[m]); rel > 0.1 {
				t.Errorf("%s %s: jolokia %v, prometheus %v", v, m, all[0].Values[m], all[1].Values[m])
			}
		}
	}
}

// A broker that restarted between two reads: the counters start again from nearly
// zero. Played backwards (the recorded "a" after the "b"), the real counters do
// just that.
func TestRecordedRestartGivesNoNegativeRate(t *testing.T) {
	for _, v := range versions {
		a, b := recordedPair(t, NewJolokia(Options{}), v, "jolokia", "json")
		// The same agent after the restart: its counters, of the same kind, start again.
		restarted := a
		restarted.At = b.At.Add(60 * time.Second)
		rs := Rates(b, restarted)
		for _, m := range []Metric{BytesIn, BytesOut, MessagesIn, RequestHandlerIdle} {
			if !slices.Contains(rs.Reset, m) {
				t.Errorf("%s: %s is not reported as reset", v, m)
			}
			if _, ok := rs.Values[m]; ok {
				t.Errorf("%s: %s has a rate after a restart", v, m)
			}
		}
		for m, x := range rs.Values {
			if x < 0 {
				t.Errorf("%s: %s = %v", v, m, x)
			}
		}
	}
}
