package collector

import (
	"testing"
	"time"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/source"
)

// The Produce requests a second come from the count behind the mean of Produce, not from the lots (which count the commits of offsets).
func TestProduceCallsAreTheRateOfTheProduceCount(t *testing.T) {
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	mk := func(d time.Duration, n float64, has bool) brokermetrics.Sample {
		s := brokermetrics.Sample{At: at.Add(d), Counters: map[brokermetrics.Metric]float64{}}
		if has {
			s.Counters[brokermetrics.ProduceMean] = n
		}
		return s
	}
	topo := &source.Topology{}
	for _, c := range []struct {
		name    string
		a, b    brokermetrics.Sample
		want    float64
		wantNil bool
	}{
		{"a rate", mk(0, 100, true), mk(10*time.Second, 120, true), 2, false},
		{"first reading", brokermetrics.Sample{}, mk(10*time.Second, 120, true), 0, true},
		{"count missing", mk(0, 100, true), mk(10*time.Second, 0, false), 0, true},
		{"counter went back", mk(0, 100, true), mk(10*time.Second, 5, true), 0, true},
	} {
		rec := &brokerRec{}
		absorbBroker(rec, topo, 1, c.a)
		absorbBroker(rec, topo, 1, c.b)
		switch {
		case c.wantNil && rec.ProduceCalls != nil:
			t.Errorf("%s: %v, want nil", c.name, *rec.ProduceCalls)
		case !c.wantNil && (rec.ProduceCalls == nil || *rec.ProduceCalls != c.want):
			t.Errorf("%s: %v, want %v", c.name, rec.ProduceCalls, c.want)
		}
	}
}
