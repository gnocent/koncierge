package clusters

import (
	"slices"
	"testing"

	"koncierge/internal/collector"
	"koncierge/internal/connect"
	"koncierge/internal/diag"
)

func TestConnectFlow(t *testing.T) {
	end := func(a, va, b, vb int64) flowPair {
		return flowPair{Prev: flowPoint{a, va}, Last: flowPoint{b, vb}, Has: 2}
	}
	f := func(v float64) *float64 { return &v }
	n := func(v int64) *int64 { return &v }
	cases := []struct {
		name string
		in   connectFlowIn
		want []connectFlowOut
	}{
		{"source", connectFlowIn{Topics: []string{"a"}, Ends: map[string]flowPair{"a": end(1000, 100, 1300, 700)}},
			[]connectFlowOut{{Topic: "a", Read: true, Rate: f(2), At: 1300000}}},
		{"sink", connectFlowIn{Sink: true, Topics: []string{"a"}, Ends: map[string]flowPair{"a": end(1000, 100, 1300, 700)},
			Commits: map[string]flowPair{"a": end(1000, 50, 1300, 350)}, Lags: map[string]flowPoint{"a": {1300, 350}}},
			[]connectFlowOut{{Topic: "a", Read: true, Rate: f(2), At: 1300000, Sink: &connectFlowSinkOut{Read: true, ReadRate: f(1), Lag: n(350), At: 1300000}}}},
		{"topic without series", connectFlowIn{Sink: true, Topics: []string{"a", "b"}, Ends: map[string]flowPair{"a": {Last: flowPoint{1300, 5}, Has: 1}}},
			[]connectFlowOut{{Topic: "a", Read: true, At: 1300000, Sink: &connectFlowSinkOut{}}, {Topic: "b", Sink: &connectFlowSinkOut{}}}},
		{"a total that fell", connectFlowIn{Topics: []string{"a"}, Ends: map[string]flowPair{"a": end(1000, 900, 1300, 10)}},
			[]connectFlowOut{{Topic: "a", Read: true, At: 1300000}}},
		{"no topic", connectFlowIn{}, []connectFlowOut{}},
	}
	eqF := func(a, b *float64) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }
	eqN := func(a, b *int64) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }
	for _, c := range cases {
		got := connectFlow(c.in)
		if got == nil || len(got) != len(c.want) {
			t.Errorf("%s: %+v", c.name, got)
			continue
		}
		for i, w := range c.want {
			g := got[i]
			if g.Topic != w.Topic || g.Read != w.Read || g.At != w.At || !eqF(g.Rate, w.Rate) || (g.Sink == nil) != (w.Sink == nil) {
				t.Errorf("%s: %+v want %+v", c.name, g, w)
				continue
			}
			if w.Sink != nil && (g.Sink.Read != w.Sink.Read || g.Sink.At != w.Sink.At || !eqF(g.Sink.ReadRate, w.Sink.ReadRate) || !eqN(g.Sink.Lag, w.Sink.Lag)) {
				t.Errorf("%s sink: %+v want %+v", c.name, *g.Sink, *w.Sink)
			}
		}
	}
}

// A slot holds the last reading of its five minutes under the hour it starts: between the last two slots, a slot read for a quarter
// gives a quarter of the rate. The rate of a connector is the one of the page of the topic.
func TestConnectRatesAreNotThoseOfAHalfFilledSlot(t *testing.T) {
	pair := flowPair{Prev: flowPoint{600, 1_000_000}, Last: flowPoint{900, 1_000_000 + 1000*75}, Has: 2}
	flows := connectFlow(connectFlowIn{Sink: true, Topics: []string{"a", "b"}, Ends: map[string]flowPair{"a": pair, "b": pair}, Commits: map[string]flowPair{"a": pair}})
	liveSpeeds(flows, "g", collector.Aggregates{Rates: map[string]float64{"a": 1000}, Lags: []diag.GroupLag{{Group: "g", Topic: "a", Rate: 900}}})
	if r := flows[0].Rate; r == nil || *r != 1000 {
		t.Fatalf("written: got %v, want 1000", orZero(r))
	}
	if r := flows[0].Sink.ReadRate; r == nil || *r != 900 {
		t.Fatalf("read: got %v, want 900", orZero(r))
	}
	if flows[1].Rate != nil {
		t.Fatalf("a topic the collection does not measure has no rate, got %v", *flows[1].Rate)
	}
}

// A FileStream source names its topic in `topic`: its flow is told before the first record, when Connect lists none yet.
func TestTheFlowOfASourceNamesTheTopicOfItsSettings(t *testing.T) {
	for _, x := range []struct {
		kind, topic string
		known, want []string
	}{
		{connect.Source, " orders ", nil, []string{"orders"}},
		{connect.Source, "orders", []string{"orders", "zz"}, []string{"orders", "zz"}},
		{connect.Source, "orders", []string{"audit", "zz"}, []string{"audit", "orders", "zz"}},
		{connect.Source, "${file:/etc/x:topic}", nil, nil},
		{connect.Sink, "orders", []string{"zz"}, []string{"zz"}},
	} {
		cn := connect.Connector{Name: "one", Type: x.kind, Config: map[string]string{"topic": x.topic}}
		if got := flowTopics(cn, x.known); !slices.Equal(got, x.want) {
			t.Errorf("%s, topic %q, known %v: %v, not %v", x.kind, x.topic, x.known, got, x.want)
		}
	}
}
