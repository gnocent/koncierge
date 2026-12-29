package brokermetrics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/promtext"
)

var t0 = time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)

// check asserts the content of a sample: every metric of v is there, with its value.
func check(t *testing.T, s Sample, v values) {
	t.Helper()
	for _, d := range catalog {
		want, ok := v[d.Metric]
		var got float64
		var have bool
		if d.Kind == Gauge {
			got, have = s.Gauges[d.Metric]
		} else if d.Kind == MeanOf {
			// the sample keeps the count and the sum: the mean is their quotient
			var c float64
			c, have = s.Counters[d.Metric]
			if sum, hasSum := s.Sums[d.Metric]; hasSum != have {
				t.Errorf("%s: the sum and the count do not go together", d.Metric)
			} else if have {
				got = sum / c
				if wantCount := v[countKey(d.Metric)]; ok && c != wantCount {
					t.Errorf("%s: count %v, want %v", d.Metric, c, wantCount)
				}
			}
		} else {
			got, have = s.Counters[d.Metric]
		}
		if have != ok {
			t.Errorf("%s: present=%v, want %v", d.Metric, have, ok)
			continue
		}
		if ok && math.Abs(got-want) > 1e-9*math.Max(1, math.Abs(want)) {
			t.Errorf("%s = %v, want %v", d.Metric, got, want)
		}
		if missing := slices.Contains(s.Missing, d.Metric); missing == ok {
			t.Errorf("%s: in Missing = %v, but present = %v", d.Metric, missing, ok)
		}
	}
}

func TestPrometheusReadsTheRulesOfKoncierge(t *testing.T) {
	v := healthy()
	srv := fakeProm(t, func() string { return promPage(v, false) })
	r := NewPrometheus(Options{Clock: newStepClock(t0)})
	defer r.Close()
	s, err := r.Read(context.Background(), endpointOf(t, srv))
	if err != nil {
		t.Fatal(err)
	}
	check(t, s, v)
	if s.Source != SourcePrometheus || !s.At.Equal(t0) || len(s.Missing) != 0 {
		t.Fatalf("%+v", s)
	}
	if s.Diag.Entries == 0 || s.Diag.Bytes == 0 || s.Diag.Skipped != 0 {
		t.Fatalf("diag %+v", s.Diag)
	}
}

func TestPrometheusReadsTheKafkaExampleOfTheProject(t *testing.T) {
	v := healthy()
	srv := fakeProm(t, func() string { return promPage(v, true) })
	s, err := NewPrometheus(Options{}).Read(context.Background(), endpointOf(t, srv))
	if err != nil {
		t.Fatal(err)
	}
	// The example has no rule for java.lang:OperatingSystem: the CPU is missing,
	// and it is the only thing.
	// Nor for the means of the requests: only the rules file of Koncierge has them.
	check(t, s, v.without(append([]Metric{ProcessCPU, ProduceMean, FetchConsumerMean, FetchFollowerMean}, since061...)...))
	if !slices.Equal(s.Missing, append([]Metric{ProcessCPU, ProduceMean, FetchConsumerMean, FetchFollowerMean}, since061...)) || !slices.Equal(s.MissingRequired(), []Metric{ProcessCPU}) {
		t.Fatalf("missing %v", s.Missing)
	}
}

func TestAMissingMetricIsReportedAndNeverInvented(t *testing.T) {
	// A broker that is not a controller, on a KRaft cluster: no controller meter.
	v := healthy().without(OfflinePartitions, ActiveController, LeaderElections, UncleanLeaderElections, ProduceP99)
	srv := fakeProm(t, func() string { return promPage(v, false) })
	s, err := NewPrometheus(Options{}).Read(context.Background(), endpointOf(t, srv))
	if err != nil {
		t.Fatal(err)
	}
	check(t, s, v)
	if want := []Metric{LeaderElections, UncleanLeaderElections, ProduceP99, OfflinePartitions, ActiveController}; len(s.Missing) != len(want) {
		t.Fatalf("missing %v", s.Missing)
	}
	// The controller meters are optional, the latency of the produce is not.
	if got := s.MissingRequired(); !slices.Equal(got, []Metric{ProduceP99}) {
		t.Fatalf("required and missing: %v", got)
	}
	if _, ok := s.Gauges[ProduceP99]; ok {
		t.Fatal("the p99 of a produce was invented")
	}
}

func TestPrometheusIgnoresTheSeriesOfATopicAndOtherLabels(t *testing.T) {
	page := `koncierge_broker_bytes_in_total{topic="orders"} 999
koncierge_broker_bytes_in_total 42
koncierge_broker_request_time_p99_ms{request="Metadata"} 7
koncierge_broker_request_time_p99_ms{request="Produce",extra="x"} 8
koncierge_broker_request_time_p99_ms{request="Produce"} 9
koncierge_broker_request_time_p99_ms 77
kafka_network_requestmetrics_totaltimems{request="FetchConsumer"} 78
kafka_network_requestmetrics_totaltimems{request="FetchConsumer",quantile="0.5"} 79
`
	srv := fakeProm(t, func() string { return page })
	s, err := NewPrometheus(Options{}).Read(context.Background(), endpointOf(t, srv))
	if err != nil {
		t.Fatal(err)
	}
	if s.Counters[BytesIn] != 42 || s.Gauges[ProduceP99] != 9 {
		t.Fatalf("%+v", s)
	}
	if _, ok := s.Gauges[FetchConsumerP99]; ok {
		t.Fatalf("a latency of another request or quantile was taken: %v", s.Gauges)
	}
	if _, ok := s.Gauges[FetchFollowerP99]; ok {
		t.Fatalf("a series without its labels was taken: %v", s.Gauges)
	}
}

func TestPrometheusPrefersTheBrokerPoolForTheHandlerIdleTime(t *testing.T) {
	read := func(page string) Sample {
		srv := fakeProm(t, func() string { return page })
		s, err := NewPrometheus(Options{}).Read(context.Background(), endpointOf(t, srv))
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	// Kafka 4.x, the rules of the example: three counters, the broker's is taken.
	s := read(`kafka_server_kafkarequesthandlerpool_requesthandleravgidlepercent_count_total 30
kafka_server_kafkarequesthandlerpool_brokerrequesthandleravgidlepercent_count_total 10
kafka_server_kafkarequesthandlerpool_controllerrequesthandleravgidlepercent_count_total 20
`)
	if s.Counters[RequestHandlerIdle] != 10 {
		t.Fatalf("got %v, want the broker pool's 10", s.Counters[RequestHandlerIdle])
	}
	// Kafka 3.9: only the counter of all the pools.
	s = read(`kafka_server_kafkarequesthandlerpool_requesthandleravgidlepercent_count_total 30
`)
	if s.Counters[RequestHandlerIdle] != 30 {
		t.Fatalf("got %v, want 30", s.Counters[RequestHandlerIdle])
	}
	// Our rules, whatever the order of the lines.
	s = read(`koncierge_broker_request_handler_idle_ns_total{pool="all"} 30
koncierge_broker_request_handler_idle_ns_total{pool="broker"} 11
`)
	if s.Counters[RequestHandlerIdle] != 11 {
		t.Fatalf("got %v, want 11", s.Counters[RequestHandlerIdle])
	}
	// An older jmx_exporter does not add _total to a counter that ends in _count.
	s = read(`kafka_server_kafkarequesthandlerpool_requesthandleravgidlepercent_count 31
`)
	if s.Counters[RequestHandlerIdle] != 31 {
		t.Fatalf("got %v, want 31", s.Counters[RequestHandlerIdle])
	}
}

func TestPrometheusOurRulesWinOverTheExample(t *testing.T) {
	page := `kafka_server_brokertopicmetrics_bytesin_total 1
koncierge_broker_bytes_in_total 2
`
	srv := fakeProm(t, func() string { return page })
	s, err := NewPrometheus(Options{}).Read(context.Background(), endpointOf(t, srv))
	if err != nil || s.Counters[BytesIn] != 2 {
		t.Fatalf("%v %+v", err, s.Counters)
	}
}

func TestUnusableValuesAreIgnoredAndCounted(t *testing.T) {
	page := `koncierge_broker_bytes_in_total NaN
koncierge_broker_bytes_out_total +Inf
koncierge_broker_messages_in_total -5
koncierge_broker_process_cpu_ratio -1
koncierge_broker_request_queue_size 3
`
	srv := fakeProm(t, func() string { return page })
	s, err := NewPrometheus(Options{}).Read(context.Background(), endpointOf(t, srv))
	if err != nil {
		t.Fatal(err)
	}
	if s.Diag.NonNumeric != 4 || s.Diag.FirstProblem == "" {
		t.Fatalf("diag %+v", s.Diag)
	}
	if len(s.Counters) != 0 || len(s.Gauges) != 1 || s.Gauges[RequestQueueSize] != 3 {
		t.Fatalf("%+v %+v", s.Counters, s.Gauges)
	}
	for _, m := range []Metric{BytesIn, BytesOut, MessagesIn, ProcessCPU} {
		if !slices.Contains(s.Missing, m) {
			t.Errorf("%s should be missing", m)
		}
	}
}

func TestPrometheusInvalidLinesAreCountedNotFatal(t *testing.T) {
	page := "koncierge_broker_bytes_in_total 5\nthis is not a metric\nkoncierge_broker_bytes_out_total 6\n"
	srv := fakeProm(t, func() string { return page })
	s, err := NewPrometheus(Options{}).Read(context.Background(), endpointOf(t, srv))
	if err != nil || s.Counters[BytesIn] != 5 || s.Counters[BytesOut] != 6 {
		t.Fatalf("%v %+v", err, s.Counters)
	}
	if s.Diag.Skipped != 1 || !strings.HasPrefix(s.Diag.FirstProblem, "line 2:") {
		t.Fatalf("diag %+v", s.Diag)
	}
}

func TestPrometheusSendsTheCredentialsAndUsesTheDefaultPath(t *testing.T) {
	var user, pass, path, accept string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, _ = r.BasicAuth()
		path, accept = r.URL.Path, r.Header.Get("Accept")
		io.WriteString(w, "koncierge_broker_bytes_in_total 1\n")
	}))
	defer srv.Close()
	e := endpointOf(t, srv)
	e.Username, e.Password = "koncierge", "pw"
	if _, err := NewPrometheus(Options{}).Read(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	if user != "koncierge" || pass != "pw" || path != "/metrics" || !strings.HasPrefix(accept, "text/plain") {
		t.Fatalf("user %q pass %q path %q accept %q", user, pass, path, accept)
	}
}

func TestPrometheusPageThatIsNotAKafkaBroker(t *testing.T) {
	for name, page := range map[string]string{
		"html":          "<html><body>Welcome to nginx!</body></html>\n",
		"empty":         "",
		"other metrics": "node_cpu_seconds_total{cpu=\"0\",mode=\"idle\"} 1\n",
	} {
		srv := fakeProm(t, func() string { return page })
		s, err := NewPrometheus(Options{}).Read(context.Background(), endpointOf(t, srv))
		if !errors.Is(err, ErrNoMetric) {
			t.Errorf("%s: err = %v, want ErrNoMetric", name, err)
		}
		if len(s.Missing) != len(catalog) {
			t.Errorf("%s: %d missing", name, len(s.Missing))
		}
	}
}

func TestPrometheusTruncatedAnswers(t *testing.T) {
	// The server announces more than it sends: the transport reports it.
	cut := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100000")
		io.WriteString(w, "koncierge_broker_bytes_in_total 1\nkoncierge_broker_bytes_out_total 2\n")
	}))
	defer cut.Close()
	_, err := NewPrometheus(Options{}).Read(context.Background(), endpointOf(t, cut))
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("err = %v, want an unexpected EOF", err)
	}
	// The page ends in the middle of a line: what the complete lines said is kept,
	// the cut line is not, and the error says so.
	page := "koncierge_broker_bytes_in_total 1\nkoncierge_broker_bytes_out_total 2000"
	srv := fakeProm(t, func() string { return page })
	s, err := NewPrometheus(Options{}).Read(context.Background(), endpointOf(t, srv))
	if !errors.Is(err, ErrTruncated) {
		t.Fatalf("err = %v, want ErrTruncated", err)
	}
	if s.Counters[BytesIn] != 1 || !s.Diag.Truncated {
		t.Fatalf("%+v", s)
	}
	if _, ok := s.Counters[BytesOut]; ok {
		t.Fatal("the cut line was used")
	}
}

func TestPrometheusPageLargerThanTheLimit(t *testing.T) {
	srv := fakeProm(t, func() string { return strings.Repeat("some_series{partition=\"1\"} 1\n", 1000) })
	_, err := NewPrometheus(Options{MaxBytes: 4096}).Read(context.Background(), endpointOf(t, srv))
	if !errors.Is(err, promtext.ErrTooLarge) {
		t.Fatalf("err = %v", err)
	}
}

func TestAgentErrorsAreClassified(t *testing.T) {
	for _, kind := range []string{"prometheus", "jolokia"} {
		for _, code := range []int{401, 403, 404, 500} {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no", code) }))
			var err error
			if kind == "prometheus" {
				_, err = NewPrometheus(Options{}).Read(context.Background(), endpointOf(t, srv))
			} else {
				_, err = NewJolokia(Options{}).Read(context.Background(), endpointOf(t, srv))
			}
			srv.Close()
			var se *promtext.StatusError
			if !errors.As(err, &se) || se.Code != code {
				t.Fatalf("%s %d: err = %v", kind, code, err)
			}
			if want := code == 401 || code == 403; errors.Is(err, promtext.ErrUnauthorized) != want {
				t.Fatalf("%s %d: ErrUnauthorized = %v", kind, code, !want)
			}
		}
	}
}

func TestADeadOrSlowAgent(t *testing.T) {
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer slow.Close()
	defer close(release)
	e := endpointOf(t, slow)
	e.Timeout = 80 * time.Millisecond
	for name, r := range map[string]Reader{"prometheus": NewPrometheus(Options{}), "jolokia": NewJolokia(Options{})} {
		start := time.Now()
		_, err := r.Read(context.Background(), e)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s: err = %v", name, err)
		}
		if d := time.Since(start); d > 3*time.Second {
			t.Errorf("%s: took %v", name, d)
		}
	}
	dead := httptest.NewServer(http.NotFoundHandler())
	e = endpointOf(t, dead)
	dead.Close()
	for name, r := range map[string]Reader{"prometheus": NewPrometheus(Options{}), "jolokia": NewJolokia(Options{})} {
		if _, err := r.Read(context.Background(), e); err == nil {
			t.Errorf("%s: no error from a closed port", name)
		}
	}
}

// --- Jolokia ---

func TestJolokiaReadsTheBulkAnswerOfEveryGeneration(t *testing.T) {
	for name, style := range map[string]jolokiaStyle{"1.x": jolokia1, "2.x": jolokia2, "2.x with an error object": jolokia2Error} {
		t.Run(name, func(t *testing.T) {
			v := healthy().without(append([]Metric{LeaderElections, OfflinePartitions}, since061...)...) // absent MBeans
			srv := fakeJolokia(t, func() values { return v }, style)
			r := NewJolokia(Options{Clock: newStepClock(t0)})
			defer r.Close()
			s, err := r.Read(context.Background(), endpointOf(t, srv))
			if err != nil {
				t.Fatal(err)
			}
			check(t, s, v)
			if s.Source != SourceJolokia || !s.At.Equal(t0) {
				t.Fatalf("%+v", s)
			}
			if !slices.Equal(s.Missing, append([]Metric{LeaderElections, OfflinePartitions}, since061...)) {
				t.Fatalf("missing %v", s.Missing)
			}
			if len(s.MissingRequired()) != 0 {
				t.Fatalf("an optional metric is required: %v", s.MissingRequired())
			}
			if s.Diag.Entries == 0 || s.Diag.Skipped == 0 {
				t.Fatalf("diag %+v", s.Diag)
			}
		})
	}
}

func TestJolokiaUsesTheBrokerPoolWhenThereIsOneAndTheOtherWhenNot(t *testing.T) {
	// Kafka 4.x has both MBeans, and they say different things.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Write(jolokiaAnswer(t, body, jolokia2, func(r jolokiaRead) (float64, bool) {
			if r.def.Metric != RequestHandlerIdle {
				return 0, false
			}
			return float64(7 + r.rank), true // the broker pool says 7, the older MBean 8
		}))
	}))
	defer srv.Close()
	s, err := NewJolokia(Options{}).Read(context.Background(), endpointOf(t, srv))
	if err != nil || s.Counters[RequestHandlerIdle] != 7 {
		t.Fatalf("%v %+v", err, s.Counters)
	}
	// Kafka 3.9: only the older MBean exists.
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Write(jolokiaAnswer(t, body, jolokia1, func(r jolokiaRead) (float64, bool) {
			return 8, r.def.Metric == RequestHandlerIdle && r.rank == 1
		}))
	}))
	defer srv2.Close()
	s, err = NewJolokia(Options{}).Read(context.Background(), endpointOf(t, srv2))
	if err != nil || s.Counters[RequestHandlerIdle] != 8 {
		t.Fatalf("%v %+v", err, s.Counters)
	}
}

func TestJolokiaPostsOneBulkRequestWithTheCredentials(t *testing.T) {
	var posts atomic.Int32
	var user, pass, ctype string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		posts.Add(1)
		user, pass, _ = r.BasicAuth()
		ctype = r.Header.Get("Content-Type")
		body, _ := io.ReadAll(r.Body)
		w.Write(jolokiaAnswer(t, body, jolokia2, byMetric(healthy())))
	}))
	defer srv.Close()
	e := endpointOf(t, srv)
	e.Username, e.Password = "u", "p"
	if _, err := NewJolokia(Options{}).Read(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	if posts.Load() != 1 || user != "u" || pass != "p" || ctype != "application/json" {
		t.Fatalf("posts %d user %q pass %q type %q", posts.Load(), user, pass, ctype)
	}
}

func TestJolokiaUnreadableAnswers(t *testing.T) {
	cases := map[string]string{
		"not json":          "<html>oops</html>",
		"cut short":         `[{"status":200,"value":{"Value":1}},{"status":2`,
		"an error object":   `{"status":400,"error":"bad request","error_type":"java.lang.IllegalArgumentException"}`,
		"too few answers":   `[{"status":200,"value":{"Value":1}}]`,
		"an empty list":     `[]`,
		"null":              `null`,
		"a list of strings": `["a","b"]`,
	}
	for name, body := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, body) }))
		_, err := NewJolokia(Options{}).Read(context.Background(), endpointOf(t, srv))
		srv.Close()
		if err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestJolokiaCutOffAtTheTransportLevel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100000")
		io.WriteString(w, `[{"status":200,`)
	}))
	defer srv.Close()
	_, err := NewJolokia(Options{}).Read(context.Background(), endpointOf(t, srv))
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("err = %v", err)
	}
}

func TestJolokiaWhereNothingIsReadable(t *testing.T) {
	// Every read refused by the access policy of the agent.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var n int
		var reqs []any
		if err := json.Unmarshal(body, &reqs); err == nil {
			n = len(reqs)
		}
		var sb strings.Builder
		sb.WriteString("[")
		for i := 0; i < n; i++ {
			if i > 0 {
				sb.WriteString(",")
			}
			sb.WriteString(`{"status":403,"error":"Operation not allowed by policy","error_type":"java.lang.SecurityException"}`)
		}
		sb.WriteString("]")
		io.WriteString(w, sb.String())
	}))
	defer srv.Close()
	s, err := NewJolokia(Options{}).Read(context.Background(), endpointOf(t, srv))
	if !errors.Is(err, ErrNoMetric) || !strings.Contains(err.Error(), "403") {
		t.Fatalf("err = %v", err)
	}
	if len(s.Missing) != len(catalog) {
		t.Fatalf("missing %d", len(s.Missing))
	}
}

func TestJolokiaNonNumericValues(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var sb strings.Builder
		sb.WriteString("[")
		for i, rd := range jolokiaReads {
			if i > 0 {
				sb.WriteString(",")
			}
			switch rd.def.Metric {
			case BytesIn:
				fmt.Fprintf(&sb, `{"status":200,"value":{"Count":"NaN"}}`)
			case BytesOut:
				fmt.Fprintf(&sb, `{"status":200,"value":{"Count":null}}`)
			case MessagesIn:
				fmt.Fprintf(&sb, `{"status":200,"value":{"Count":{"nested":1}}}`)
			case ProcessCPU:
				fmt.Fprintf(&sb, `{"status":200,"value":{"ProcessCpuLoad":-1.0}}`)
			case HeapUsed:
				fmt.Fprintf(&sb, `{"status":200,"value":{"HeapMemoryUsage":{"max":5}}}`) // no "used"
			case RequestQueueSize:
				fmt.Fprintf(&sb, `{"status":200,"value":{"Value":4}}`)
			default:
				fmt.Fprintf(&sb, `{"status":404,"error":"gone"}`)
			}
		}
		sb.WriteString("]")
		io.WriteString(w, sb.String())
	}))
	defer srv.Close()
	s, err := NewJolokia(Options{}).Read(context.Background(), endpointOf(t, srv))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Counters) != 0 || len(s.Gauges) != 1 || s.Gauges[RequestQueueSize] != 4 {
		t.Fatalf("%+v %+v", s.Counters, s.Gauges)
	}
	if s.Diag.NonNumeric != 1 || s.Diag.FirstProblem == "" {
		t.Fatalf("diag %+v", s.Diag)
	}
}

func TestJolokiaAnswerLargerThanTheLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "["+strings.Repeat(`{"status":404},`, 2000)+`{"status":404}]`)
	}))
	defer srv.Close()
	_, err := NewJolokia(Options{MaxBytes: 1024}).Read(context.Background(), endpointOf(t, srv))
	if !errors.Is(err, promtext.ErrTooLarge) {
		t.Fatalf("err = %v", err)
	}
}

// Both readers give the same numbers of the same broker.
func TestBothAgentsGiveTheSameSample(t *testing.T) {
	v := healthy()
	prom := fakeProm(t, func() string { return promPage(v, false) })
	jol := fakeJolokia(t, func() values { return v }, jolokia2)
	a, err := NewPrometheus(Options{}).Read(context.Background(), endpointOf(t, prom))
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewJolokia(Options{}).Read(context.Background(), endpointOf(t, jol))
	if err != nil {
		t.Fatal(err)
	}
	check(t, a, v)
	check(t, b, v)
}

// --- ReadAll ---

func TestReadAllIsolatesTheFailingBrokers(t *testing.T) {
	good := fakeProm(t, func() string { return promPage(healthy(), false) })
	unauthorized := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no", 401) }))
	defer unauthorized.Close()
	release := make(chan struct{})
	hang := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer hang.Close()
	defer close(release)
	closed := httptest.NewServer(http.NotFoundHandler())
	closedEP := endpointOf(t, closed)
	closed.Close()

	hangEP := endpointOf(t, hang)
	hangEP.Timeout = 150 * time.Millisecond
	endpoints := map[int32]Endpoint{
		1: endpointOf(t, good), 2: endpointOf(t, unauthorized), 3: hangEP, 4: closedEP, 5: endpointOf(t, good),
	}
	start := time.Now()
	res := ReadAll(context.Background(), NewPrometheus(Options{}), endpoints, 0)
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("took %v: a broker held up the others", d)
	}
	if len(res) != 5 {
		t.Fatalf("%d results", len(res))
	}
	for _, id := range []int32{1, 5} {
		if res[id].Err != nil || res[id].Sample.Counters[BytesIn] == 0 {
			t.Errorf("broker %d: %+v", id, res[id])
		}
	}
	if !errors.Is(res[2].Err, promtext.ErrUnauthorized) {
		t.Errorf("broker 2: %v", res[2].Err)
	}
	if !errors.Is(res[3].Err, context.DeadlineExceeded) {
		t.Errorf("broker 3: %v", res[3].Err)
	}
	if res[4].Err == nil {
		t.Errorf("broker 4: no error from a closed port")
	}
}

func TestReadAllBoundsTheConcurrency(t *testing.T) {
	var inflight, peak atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := inflight.Add(1)
		defer inflight.Add(-1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
		io.WriteString(w, promPage(healthy(), false))
	}))
	defer srv.Close()
	endpoints := map[int32]Endpoint{}
	for i := int32(1); i <= 40; i++ {
		endpoints[i] = endpointOf(t, srv)
	}
	for _, limit := range []int{3, 0} {
		peak.Store(0)
		res := ReadAll(context.Background(), NewPrometheus(Options{}), endpoints, limit)
		for id, r := range res {
			if r.Err != nil {
				t.Fatalf("broker %d: %v", id, r.Err)
			}
		}
		want := int32(limit)
		if limit == 0 {
			want = DefaultConcurrency
		}
		if p := peak.Load(); p > want || p < 2 {
			t.Fatalf("limit %d: peak %d", limit, p)
		}
	}
}

func TestReadAllStopsWithItsContext(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	endpoints := map[int32]Endpoint{}
	for i := int32(1); i <= 6; i++ {
		endpoints[i] = endpointOf(t, srv)
	}
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(60*time.Millisecond, cancel)
	start := time.Now()
	res := ReadAll(ctx, NewPrometheus(Options{}), endpoints, 2)
	if time.Since(start) > 3*time.Second || len(res) != 6 {
		t.Fatalf("took %v, %d results", time.Since(start), len(res))
	}
	for id, r := range res {
		if !errors.Is(r.Err, context.Canceled) {
			t.Errorf("broker %d: %v", id, r.Err)
		}
	}
	if got := ReadAll(context.Background(), NewPrometheus(Options{}), nil, 4); len(got) != 0 {
		t.Fatalf("%v", got)
	}
}

// --- Rates ---

func at(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }

func TestRates(t *testing.T) {
	prev := Sample{At: at(0), Counters: map[Metric]float64{
		BytesIn: 1000, MessagesIn: 10, RequestHandlerIdle: 5e9, IsrShrinks: 0, LeaderElections: 3,
	}}
	cur := Sample{At: at(20), Counters: map[Metric]float64{
		BytesIn: 3000, MessagesIn: 10, RequestHandlerIdle: 5e9 + 19e9, IsrShrinks: 0, UncleanLeaderElections: 1,
	}}
	rs := Rates(prev, cur)
	if rs.Interval != 20*time.Second || len(rs.Reset) != 0 {
		t.Fatalf("%+v", rs)
	}
	want := map[Metric]float64{BytesIn: 100, MessagesIn: 0, RequestHandlerIdle: 0.95, IsrShrinks: 0}
	if len(rs.Values) != len(want) {
		t.Fatalf("values %v, want %v", rs.Values, want)
	}
	for m, w := range want {
		if math.Abs(rs.Values[m]-w) > 1e-12 {
			t.Errorf("%s = %v, want %v", m, rs.Values[m], w)
		}
	}
}

func TestACounterThatGoesDownIsARestartNotANegativeRate(t *testing.T) {
	prev := Sample{At: at(0), Counters: map[Metric]float64{BytesIn: 9e9, BytesOut: 5, RequestHandlerIdle: 8e11}}
	cur := Sample{At: at(60), Counters: map[Metric]float64{BytesIn: 1e6, BytesOut: 5, RequestHandlerIdle: 3e10}}
	rs := Rates(prev, cur)
	if !slices.Equal(rs.Reset, []Metric{BytesIn, RequestHandlerIdle}) {
		t.Fatalf("reset %v", rs.Reset)
	}
	if _, ok := rs.Values[BytesIn]; ok {
		t.Fatal("a rate was made from a restart")
	}
	if _, ok := rs.Values[RequestHandlerIdle]; ok {
		t.Fatal("an idle ratio was made from a restart")
	}
	if v, ok := rs.Values[BytesOut]; !ok || v != 0 {
		t.Fatalf("a counter that stayed at its value has a rate of 0: %v %v", v, ok)
	}
	for m, v := range rs.Values {
		if v < 0 {
			t.Errorf("%s = %v", m, v)
		}
	}
}

func TestRatesNeedTwoSamplesInOrder(t *testing.T) {
	a := Sample{At: at(10), Counters: map[Metric]float64{BytesIn: 1}}
	b := Sample{At: at(20), Counters: map[Metric]float64{BytesIn: 2}}
	for name, rs := range map[string]RateSet{
		"reversed":  Rates(b, a),
		"same time": Rates(a, a),
		"no first":  Rates(Sample{}, b),
	} {
		if len(rs.Values) != 0 || rs.Interval != 0 || len(rs.Reset) != 0 {
			t.Errorf("%s: %+v", name, rs)
		}
	}
	// A counter present in one sample only has no rate.
	rs := Rates(a, Sample{At: at(20), Counters: map[Metric]float64{BytesOut: 2}})
	if len(rs.Values) != 0 {
		t.Fatalf("%+v", rs)
	}
}

func TestRatesOfTwoReads(t *testing.T) {
	v := healthy()
	srv := fakeProm(t, func() string { return promPage(v, false) })
	clk := newStepClock(t0)
	r := NewPrometheus(Options{Clock: clk})
	e := endpointOf(t, srv)
	first, err := r.Read(context.Background(), e)
	if err != nil {
		t.Fatal(err)
	}
	clk.advance(60 * time.Second)
	v = v.with(BytesIn, 1_000_000+6_000_000).with(RequestHandlerIdle, 9e9+57e9)
	second, err := r.Read(context.Background(), e)
	if err != nil {
		t.Fatal(err)
	}
	rs := Rates(first, second)
	if rs.Interval != 60*time.Second || math.Abs(rs.Values[BytesIn]-100_000) > 1e-6 || math.Abs(rs.Values[RequestHandlerIdle]-0.95) > 1e-9 {
		t.Fatalf("%+v", rs)
	}
}

func TestCatalogDefinesTheNormalizedSet(t *testing.T) {
	seen := map[Metric]bool{}
	for _, d := range Catalog() {
		if seen[d.Metric] {
			t.Errorf("%s twice", d.Metric)
		}
		seen[d.Metric] = true
		if d.Unit == "" || d.Doc == "" || len(d.Jolokia) == 0 || len(d.Prometheus) == 0 {
			t.Errorf("%s is not fully described: %+v", d.Metric, d)
		}
		if got, ok := Lookup(d.Metric); !ok || got.Metric != d.Metric {
			t.Errorf("Lookup(%s)", d.Metric)
		}
	}
	if len(seen) != 34 {
		t.Fatalf("%d metrics", len(seen))
	}
	if _, ok := Lookup("nope"); ok {
		t.Fatal("Lookup of nothing")
	}
}

func TestAnAgentWithoutTheTotalsAndTheDescriptorsIsNotIncomplete(t *testing.T) {
	// A rules file of before v31: none of the four metrics added in v31 (nor the three means of v32), and no fault of the agent.
	v := healthy().without(append([]Metric{ProduceRequests, FetchRequests, OpenFDs, MaxFDs, ProduceMean, FetchConsumerMean, FetchFollowerMean}, since061...)...)
	srv := fakeProm(t, func() string { return promPage(v, false) })
	s, err := NewPrometheus(Options{}).Read(context.Background(), endpointOf(t, srv))
	if err != nil {
		t.Fatal(err)
	}
	check(t, s, v)
	if len(s.MissingRequired()) != 0 || len(s.Missing) != 13 {
		t.Fatalf("missing %v, required %v", s.Missing, s.MissingRequired())
	}
}

func TestTheMeanOfTheIntervalComesFromTheSumAndTheCountOfTwoReadings(t *testing.T) {
	clk := newStepClock(t0)
	v := healthy()
	r := NewJolokia(Options{Clock: clk})
	defer r.Close()
	srv := fakeJolokia(t, func() values { return v }, jolokia2)
	e := endpointOf(t, srv)
	read := func() Sample {
		t.Helper()
		s, err := r.Read(context.Background(), e)
		if err != nil {
			t.Fatal(err)
		}
		clk.advance(time.Minute)
		return s
	}
	first := read()
	if got := Rates(Sample{}, first); len(got.Values) != 0 {
		t.Fatalf("a first reading has no rate: %v", got.Values)
	}
	// 1000 requests at a mean of 1.5 ms, then 500 more that took 4 ms on average: the
	// cumulative mean is 2.333..., the mean of the interval 4.
	v = v.with(ProduceMean, (1.5*1000+4*500)/1500.0).with(countKey(ProduceMean), 1500)
	second := read()
	rs := Rates(first, second)
	if got := rs.Values[ProduceMean]; math.Abs(got-4) > 1e-9 {
		t.Fatalf("mean of the interval %v, want 4", got)
	}
	// Nothing came in on the other two (counts unchanged): no value, and no reset.
	if _, ok := rs.Values[FetchConsumerMean]; ok || len(rs.Reset) != 0 {
		t.Fatalf("no request, no mean: %+v", rs)
	}
	// The broker restarted: the count went down.
	v = v.with(ProduceMean, 0.8).with(countKey(ProduceMean), 40)
	third := read()
	rs = Rates(second, third)
	if _, ok := rs.Values[ProduceMean]; ok || !slices.Equal(rs.Reset, []Metric{ProduceMean}) {
		t.Fatalf("after a restart: %+v", rs)
	}
	// And the next pair is right again.
	v = v.with(ProduceMean, (0.8*40+2*60)/100).with(countKey(ProduceMean), 100)
	if got := Rates(third, read()).Values[ProduceMean]; math.Abs(got-2) > 1e-9 {
		t.Fatalf("after the restart %v, want 2", got)
	}
}

func TestAMeanWithoutItsCountIsMissing(t *testing.T) {
	v := healthy().without(countKey(ProduceMean))
	srv := fakeProm(t, func() string { return promPage(v, false) })
	s, err := NewPrometheus(Options{}).Read(context.Background(), endpointOf(t, srv))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Counters[ProduceMean]; ok || !slices.Contains(s.Missing, ProduceMean) || len(s.MissingRequired()) != 0 {
		t.Fatalf("%+v", s)
	}
}

// The version comes from the series of the rule of Koncierge; a page without it says
// "not read" (empty), and still reads the metrics.
func TestPrometheusReadsTheVersionOfTheBrokerWhenTheRuleIsThere(t *testing.T) {
	v := healthy()
	with := fakeProm(t, func() string {
		return promPage(v, false) + "# TYPE koncierge_broker_version gauge\nkoncierge_broker_version{version=\"3.9.1\"} 1.0\n"
	})
	s, err := NewPrometheus(Options{}).Read(context.Background(), endpointOf(t, with))
	if err != nil || s.Version != "3.9.1" {
		t.Fatalf("version %q, err %v", s.Version, err)
	}
	check(t, s, v)
	without := fakeProm(t, func() string { return promPage(v, false) })
	s, err = NewPrometheus(Options{}).Read(context.Background(), endpointOf(t, without))
	if err != nil || s.Version != "" {
		t.Fatalf("a page without the rule gave version %q, err %v", s.Version, err)
	}
	empty := fakeProm(t, func() string {
		return promPage(v, false) + "koncierge_broker_version{version=\"\"} 1.0\n"
	})
	if s, _ = NewPrometheus(Options{}).Read(context.Background(), endpointOf(t, empty)); s.Version != "" {
		t.Fatalf("an empty label gave %q", s.Version)
	}
}
