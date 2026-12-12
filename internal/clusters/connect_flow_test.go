package clusters

import "testing"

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
