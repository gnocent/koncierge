package brokermetrics

import (
	"slices"
	"testing"
	"time"
)

// The idle time of the request threads is a ratio of the time, and means something only between two
// readings of the same counter: Kafka 3.9 has one that adds up every pool of the JVM, Kafka 4.x one for
// the pool of the broker. A broker that was upgraded between two readings, or an agent that was changed,
// has two counters that are not one: no ratio is made of them, and no reset is told. The other counters go on.
func TestNoIdleRatioBetweenTwoReadingsOfAnotherCounter(t *testing.T) {
	sample := func(at time.Duration, allPools bool, src Source, idle, bytesIn float64) Sample {
		return Sample{
			At: t0.Add(at), Source: src, AllPools: allPools,
			Counters: map[Metric]float64{RequestHandlerIdle: idle, BytesIn: bytesIn},
		}
	}
	for _, c := range []struct {
		name       string
		prev, cur  Sample
		wantRatio  bool
		wantReset  bool
		wantBytesS float64
	}{
		{"the same counter", sample(0, true, SourcePrometheus, 0, 0), sample(time.Minute, true, SourcePrometheus, 60e9, 6000), true, false, 100},
		{"a counter of the pools that becomes the broker's own", sample(0, true, SourcePrometheus, 100e9, 0), sample(time.Minute, false, SourcePrometheus, 50e9, 6000), false, false, 100},
		{"a counter of the broker's own that becomes the pools'", sample(0, false, SourcePrometheus, 50e9, 0), sample(time.Minute, true, SourcePrometheus, 200e9, 6000), false, false, 100},
		{"an agent that changes", sample(0, false, SourcePrometheus, 0, 0), sample(time.Minute, false, SourceJolokia, 60e9, 6000), false, false, 100},
		{"a real restart of the same counter", sample(0, false, SourceJolokia, 100e9, 0), sample(time.Minute, false, SourceJolokia, 10e9, 6000), false, true, 100},
	} {
		rs := Rates(c.prev, c.cur)
		_, ratio := rs.Values[RequestHandlerIdle]
		if ratio != c.wantRatio {
			t.Errorf("%s: a ratio %v (%v), want %v", c.name, ratio, rs.Values[RequestHandlerIdle], c.wantRatio)
		}
		if reset := slices.Contains(rs.Reset, RequestHandlerIdle); reset != c.wantReset {
			t.Errorf("%s: reset %v, want %v", c.name, reset, c.wantReset)
		}
		if got := rs.Values[BytesIn]; got != c.wantBytesS {
			t.Errorf("%s: bytes in %v a second, want %v", c.name, got, c.wantBytesS)
		}
	}
}
