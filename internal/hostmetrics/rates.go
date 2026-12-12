package hostmetrics

import (
	"cmp"
	"context"
	"slices"
	"time"

	"koncierge/internal/promtext"
)

// RateSet is what Rates makes of two samples.
type RateSet struct {
	// Interval is the time between the samples.
	Interval time.Duration
	// Values are the rates per second of the counters (bytes per second, and the
	// busy fraction of a disk), and CPUBusy, the fraction of the CPU time that was
	// busy.
	Values map[Key]float64
	// Reset lists the counters that went down between the samples: the machine
	// rebooted. They have no value.
	Reset []Key
}

// Rates computes the rates between two samples of one machine. It gives nothing
// when the samples are not in time order, and no value for a counter that went
// down (or that one of the samples lacks: a disk that appeared in between).
func Rates(prev, cur Sample) RateSet {
	rs := RateSet{Values: map[Key]float64{}}
	if prev.At.IsZero() || !cur.At.After(prev.At) {
		return rs
	}
	rs.Interval = cur.At.Sub(prev.At)
	secs := rs.Interval.Seconds()
	for k, after := range cur.Counters {
		if k.Metric == CPUBusySeconds || k.Metric == CPUTotalSeconds {
			continue
		}
		before, ok := prev.Counters[k]
		if !ok {
			continue
		}
		if after < before {
			rs.Reset = append(rs.Reset, k)
			continue
		}
		rs.Values[k] = (after - before) / secs
	}
	busy0, ok1 := prev.Counters[Key{Metric: CPUBusySeconds}]
	busy1, ok2 := cur.Counters[Key{Metric: CPUBusySeconds}]
	total0, ok3 := prev.Counters[Key{Metric: CPUTotalSeconds}]
	total1, ok4 := cur.Counters[Key{Metric: CPUTotalSeconds}]
	if ok1 && ok2 && ok3 && ok4 {
		switch {
		case busy1 < busy0 || total1 < total0:
			rs.Reset = append(rs.Reset, Key{Metric: CPUBusy})
		case total1 > total0:
			rs.Values[Key{Metric: CPUBusy}] = (busy1 - busy0) / (total1 - total0)
		}
	}
	slices.SortFunc(rs.Reset, func(a, b Key) int {
		return cmp.Or(cmp.Compare(a.Metric, b.Metric), cmp.Compare(a.Item, b.Item))
	})
	return rs
}

// DefaultConcurrency is the number of machines read at the same time when the
// caller gives none.
const DefaultConcurrency = promtext.DefaultConcurrency

// Result is what ReadAll got from one machine.
type Result = promtext.Result[Sample]

// ReadAll reads every machine with r, at most concurrency at a time; a machine
// that fails holds up no other (see promtext.ReadAll). The result has an entry for
// each machine; K is whatever names a machine to the caller (its host name).
func ReadAll[K comparable](ctx context.Context, r Reader, endpoints map[K]Endpoint, concurrency int) map[K]Result {
	return promtext.ReadAll(ctx, r.Read, endpoints, concurrency)
}
