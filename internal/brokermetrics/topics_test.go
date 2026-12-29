package brokermetrics

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type topicRead struct {
	Type      string   `json:"type"`
	MBean     string   `json:"mbean"`
	Attribute []string `json:"attribute"`
}

// topicJolokia answers the main request with a healthy broker and the second one (the reads of the
// topics) with what topics says: the topic is missing from it for a 404.
func topicJolokia(t *testing.T, topics map[string]TopicCount, onTopics func(w http.ResponseWriter) bool, bodies *[][]byte) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if len(body) > 0 && strings.Contains(string(body), "topic=") {
			if bodies != nil {
				*bodies = append(*bodies, body)
			}
			if onTopics != nil && onTopics(w) {
				return
			}
			var reqs []topicRead
			if err := json.Unmarshal(body, &reqs); err != nil {
				t.Errorf("the second request is not a list: %v", err)
			}
			out := make([]map[string]any, len(reqs))
			for i, q := range reqs {
				topic := q.MBean[strings.LastIndex(q.MBean, "topic=")+6:]
				c, ok := topics[topic]
				out[i] = map[string]any{"status": 404, "error": "InstanceNotFoundException"}
				if !ok {
					continue
				}
				v := c.Messages
				if strings.Contains(q.MBean, "BytesInPerSec") {
					v = c.Bytes
				} else if strings.Contains(q.MBean, "TotalProduceRequestsPerSec") {
					v = c.Lots
				}
				out[i] = map[string]any{"status": 200, "value": map[string]any{"Count": v}}
			}
			_ = json.NewEncoder(w).Encode(out)
			return
		}
		_, _ = w.Write(jolokiaAnswer(t, body, jolokia2, byMetric(healthy())))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestJolokiaAsksTheTopicsInOneGroupedRequest(t *testing.T) {
	var bodies [][]byte
	srv := topicJolokia(t, map[string]TopicCount{"orders": {100, 5000, 10}, "logs.app": {7, 70000, 7}}, nil, &bodies)
	r := NewJolokia(Options{})
	defer r.Close()
	s, err := r.ReadTopics(context.Background(), endpointOf(t, srv), []string{"orders", "logs.app", "ghost", "bad,name", "orders"})
	if err != nil || s.TopicsProblem != "" {
		t.Fatalf("%v %q", err, s.TopicsProblem)
	}
	if len(bodies) != 1 {
		t.Fatalf("%d requests for the topics, want 1", len(bodies))
	}
	want := `[` +
		`{"type":"read","mbean":"kafka.server:type=BrokerTopicMetrics,name=MessagesInPerSec,topic=ghost","attribute":["Count"]},` +
		`{"type":"read","mbean":"kafka.server:type=BrokerTopicMetrics,name=BytesInPerSec,topic=ghost","attribute":["Count"]},` +
		`{"type":"read","mbean":"kafka.server:type=BrokerTopicMetrics,name=TotalProduceRequestsPerSec,topic=ghost","attribute":["Count"]},` +
		`{"type":"read","mbean":"kafka.server:type=BrokerTopicMetrics,name=MessagesInPerSec,topic=logs.app","attribute":["Count"]},` +
		`{"type":"read","mbean":"kafka.server:type=BrokerTopicMetrics,name=BytesInPerSec,topic=logs.app","attribute":["Count"]},` +
		`{"type":"read","mbean":"kafka.server:type=BrokerTopicMetrics,name=TotalProduceRequestsPerSec,topic=logs.app","attribute":["Count"]},` +
		`{"type":"read","mbean":"kafka.server:type=BrokerTopicMetrics,name=MessagesInPerSec,topic=orders","attribute":["Count"]},` +
		`{"type":"read","mbean":"kafka.server:type=BrokerTopicMetrics,name=BytesInPerSec,topic=orders","attribute":["Count"]},` +
		`{"type":"read","mbean":"kafka.server:type=BrokerTopicMetrics,name=TotalProduceRequestsPerSec,topic=orders","attribute":["Count"]}]`
	if string(bodies[0]) != want {
		t.Fatalf("request:\n%s\nwant:\n%s", bodies[0], want)
	}
	// The topic that the broker never wrote (404) is simply absent.
	if len(s.Topics) != 2 || s.Topics["orders"] != (TopicCount{100, 5000, 10}) || s.Topics["logs.app"] != (TopicCount{7, 70000, 7}) {
		t.Fatalf("%+v", s.Topics)
	}
	// The main reading is the usual one.
	check(t, s, healthy())
}

func TestJolokiaWithoutTopicsMakesNoSecondRequest(t *testing.T) {
	var bodies [][]byte
	srv := topicJolokia(t, nil, nil, &bodies)
	if _, err := NewJolokia(Options{}).Read(context.Background(), endpointOf(t, srv)); err != nil || len(bodies) != 0 {
		t.Fatalf("%v, %d", err, len(bodies))
	}
}

func TestAFailureOfTheTopicsReadingNeverFailsTheMainOne(t *testing.T) {
	for name, fail := range map[string]func(w http.ResponseWriter) bool{
		"status":  func(w http.ResponseWriter) bool { http.Error(w, "boom", 500); return true },
		"garbage": func(w http.ResponseWriter) bool { _, _ = io.WriteString(w, "not json"); return true },
		"short":   func(w http.ResponseWriter) bool { _, _ = io.WriteString(w, "[]"); return true },
	} {
		t.Run(name, func(t *testing.T) {
			srv := topicJolokia(t, nil, fail, nil)
			s, err := NewJolokia(Options{}).ReadTopics(context.Background(), endpointOf(t, srv), []string{"orders"})
			if err != nil {
				t.Fatalf("the main reading failed: %v", err)
			}
			check(t, s, healthy())
			if s.TopicsProblem == "" || len(s.Topics) != 0 {
				t.Fatalf("%q %v", s.TopicsProblem, s.Topics)
			}
		})
	}
}

func TestASlowTopicsReadingDoesNotHoldTheMainOneBeyondTheGrace(t *testing.T) {
	release := make(chan struct{})
	var started atomic.Bool
	srv := topicJolokia(t, nil, func(w http.ResponseWriter) bool {
		started.Store(true)
		select {
		case <-release:
		case <-time.After(time.Minute):
		}
		return true
	}, nil)
	defer close(release)
	e := endpointOf(t, srv)
	e.Timeout = time.Minute
	start := time.Now()
	s, err := NewJolokia(Options{}).ReadTopics(context.Background(), e, []string{"orders"})
	if err != nil || s.TopicsProblem == "" {
		t.Fatalf("%v %q", err, s.TopicsProblem)
	}
	// Not a threshold on the speed: the bound is the grace, far from the minute of the agent.
	if d := time.Since(start); d > time.Minute/2 || !started.Load() {
		t.Fatalf("took %v", d)
	}
}

func topicPage(extra string) string {
	return promPage(healthy(), true) + extra
}

func TestPrometheusTakesTheSeriesOfTheTopicsOfTheExampleFromTheSamePage(t *testing.T) {
	var calls atomic.Int32
	page := topicPage(`kafka_server_brokertopicmetrics_messagesin_total{topic="orders"} 100
kafka_server_brokertopicmetrics_bytesin_total{topic="orders"} 5000
kafka_server_brokertopicmetrics_totalproducerequests_total{topic="orders"} 10
kafka_server_brokertopicmetrics_messagesin_total{topic="other"} 1
kafka_server_brokertopicmetrics_bytesin_total{topic="other"} 1
kafka_server_brokertopicmetrics_totalproducerequests_total{topic="other"} 1
kafka_server_brokertopicmetrics_messagesin_total{topic="half"} 1
kafka_server_brokertopicmetrics_bytesin_total{topic="half"} 1
`)
	srv := fakeProm(t, func() string { calls.Add(1); return page })
	s, err := NewPrometheus(Options{}).ReadTopics(context.Background(), endpointOf(t, srv), []string{"orders", "half", "missing"})
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("%d requests, want 1", calls.Load())
	}
	// Only the topics asked, and only those with the three counters.
	if len(s.Topics) != 1 || s.Topics["orders"] != (TopicCount{100, 5000, 10}) {
		t.Fatalf("%+v", s.Topics)
	}
	// The totals of the broker are still the series without a label.
	check(t, s, healthy().without(append([]Metric{ProcessCPU, ProduceMean, FetchConsumerMean, FetchFollowerMean}, since061...)...))
}

func TestPrometheusWithoutTheSeriesOfTheTopicsIsNotAnError(t *testing.T) {
	srv := fakeProm(t, func() string { return promPage(healthy(), false) })
	s, err := NewPrometheus(Options{}).ReadTopics(context.Background(), endpointOf(t, srv), []string{"orders"})
	if err != nil || len(s.Topics) != 0 || s.TopicsProblem != "" {
		t.Fatalf("%v %+v %q", err, s.Topics, s.TopicsProblem)
	}
}

func TestOnlyFiftyTopicsAreAsked(t *testing.T) {
	var topics []string
	for i := 0; i < 80; i++ {
		topics = append(topics, fmt.Sprintf("t%02d", i))
	}
	var bodies [][]byte
	srv := topicJolokia(t, nil, nil, &bodies)
	if _, err := NewJolokia(Options{}).ReadTopics(context.Background(), endpointOf(t, srv), topics); err != nil {
		t.Fatal(err)
	}
	var reqs []topicRead
	if err := json.Unmarshal(bodies[0], &reqs); err != nil || len(reqs) != 150 {
		t.Fatalf("%v, %d reads", err, len(reqs))
	}
}

func TestTheSizeOfTheTopicsRequestAndAnswerForFiftyTopics(t *testing.T) {
	var topics []string
	all := map[string]TopicCount{}
	for i := 0; i < 50; i++ {
		n := fmt.Sprintf("logs.application-%02d", i)
		topics = append(topics, n)
		all[n] = TopicCount{123456789012, 98765432109876, 1234567890}
	}
	var bodies [][]byte
	srv := topicJolokia(t, all, nil, &bodies)
	if _, err := NewJolokia(Options{}).ReadTopics(context.Background(), endpointOf(t, srv), topics); err != nil {
		t.Fatal(err)
	}
	resp, err := http.Post(srv.URL+DefaultJolokiaPath, "application/json", strings.NewReader(string(bodies[0])))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	t.Logf("request: %d bytes, answer: %d bytes (50 topics, 150 reads)", len(bodies[0]), len(data))
}

func TestReadAllTopicsAsksEachBrokerItsOwnTopics(t *testing.T) {
	var a, b [][]byte
	sa := topicJolokia(t, map[string]TopicCount{"x": {1, 2, 3}}, nil, &a)
	sb := topicJolokia(t, map[string]TopicCount{"y": {4, 5, 6}}, nil, &b)
	got := ReadAllTopics(context.Background(), NewJolokia(Options{}),
		map[int32]Endpoint{1: endpointOf(t, sa), 2: endpointOf(t, sb), 3: endpointOf(t, sa)},
		map[int32][]string{1: {"x"}, 2: {"y"}}, 4)
	if got[1].Sample.Topics["x"].Lots != 3 || got[2].Sample.Topics["y"].Lots != 6 || len(got[3].Sample.Topics) != 0 {
		t.Fatalf("%+v", got)
	}
	if len(a) != 1 || len(b) != 1 {
		t.Fatalf("%d %d second requests, want 1 each (broker 3 asks none)", len(a), len(b))
	}
}
