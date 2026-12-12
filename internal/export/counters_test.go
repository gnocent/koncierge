package export

import (
	"context"
	"maps"
	"regexp"
	"testing"

	"koncierge/internal/clock"
	"koncierge/internal/config"
)

// The counters of the sinks become metrics named after their keys: each key is
// documented, valid in a metric name, and has one meaning, so that two sinks do
// not share a metric whose figures would not be the same thing.
func TestSinkCountersAreDocumentedAndDoNotOverlap(t *testing.T) {
	rc := newOTLPFake(t)
	o, _ := otlpTestSink(t, config.ExportOTLP{URL: rc.URL})
	es := newFakeES(t)
	e := esSink(t, esConfig(es.url()))

	valid := regexp.MustCompile(`^[a-z][a-z_]*$`)
	owner := map[string]string{}
	for name, c := range map[string]Counter{"otlp": o, "elastic": e} {
		for key := range c.Counters() {
			if !valid.MatchString(key) {
				t.Errorf("%s: %q is not a word of a metric name", name, key)
			}
			if CounterHelp[key] == "" {
				t.Errorf("%s: the key %q has no HELP line", name, key)
			}
			if other, taken := owner[key]; taken {
				t.Errorf("the key %q is that of %s and of %s", key, other, name)
			}
			owner[key] = name
		}
	}
	for key := range CounterHelp {
		if owner[key] == "" {
			t.Errorf("HELP line for %q, which no sink counts", key)
		}
	}
}

func TestSinkCountersCountWhatWasSent(t *testing.T) {
	ctx := context.Background()
	rc := newOTLPFake(t)
	o, _ := otlpTestSink(t, config.ExportOTLP{URL: rc.URL})
	if err := o.SendMetrics(ctx, []Frame{bigFrame("c", 3)}); err != nil {
		t.Fatal(err)
	}
	if err := o.SendEvents(ctx, []Event{{Cluster: "c", ID: "1", Message: "m"}, {Cluster: "c", ID: "2", Message: "n"}}); err != nil {
		t.Fatal(err)
	}
	c := o.Counts()
	want := map[string]int64{"requests": 2, "points": c.Points, "records": 2, "rejected_points": 0, "rejected_records": 0}
	if got := o.Counters(); !maps.Equal(got, want) || c.Points == 0 {
		t.Errorf("otlp: %v, want %v", got, want)
	}

	es := newFakeES(t)
	e := esSink(t, esConfig(es.url()))
	events := []Event{{Cluster: "prod", ID: "e1", At: at0, Message: "a"}, {Cluster: "prod", ID: "e2", At: at0, Message: "b"}}
	for range 2 { // the second time they are there already
		if err := e.SendEvents(ctx, events); err != nil {
			t.Fatal(err)
		}
	}
	want = map[string]int64{"bulk_requests": 2, "docs": 2, "docs_duplicate": 2, "docs_rejected": 0, "docs_retried": 0}
	if got := e.Counters(); !maps.Equal(got, want) {
		t.Errorf("elastic: %v, want %v", got, want)
	}
}

// The runner gives the counters of a sink that has them with the state of its
// target, and none for one that does not.
func TestStatsCarryTheCountersOfTheSinks(t *testing.T) {
	counting := &countingSink{memSink: memSink{name: "counting"}, counters: map[string]int64{"docs": 7}}
	plain := &memSink{name: "plain"}
	r := NewRunner(testConfig(), &fakeSource{frames: oneFrame}, clock.NewManual(at0), quiet(), counting, plain)
	if got := statsOf(r, "counting").Counters; !maps.Equal(got, map[string]int64{"docs": 7}) {
		t.Errorf("counters %v", got)
	}
	if got := statsOf(r, "plain").Counters; got != nil {
		t.Errorf("counters %v for a sink that counts nothing", got)
	}
}

type countingSink struct {
	memSink
	counters map[string]int64
}

func (s *countingSink) Counters() map[string]int64 { return s.counters }
