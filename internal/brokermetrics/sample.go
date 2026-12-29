package brokermetrics

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/promtext"
)

// Endpoint is where the agent of a broker listens (see promtext.Endpoint). An
// empty Path means the default of the reader: "/metrics" for the jmx_exporter,
// "/jolokia/" for Jolokia.
type Endpoint = promtext.Endpoint

// Source names the kind of agent a sample was read from.
type Source string

const (
	SourcePrometheus Source = "prometheus"
	SourceJolokia    Source = "jolokia"
)

// Sample is what one agent said at one moment, under the normalized names.
type Sample struct {
	// At is the moment the answer was complete, by the clock of the reader.
	At     time.Time
	Source Source
	// Gauges are the values of the Gauge metrics as read.
	Gauges map[Metric]float64
	// Counters are the cumulative counts of the Counter and IdleCounter metrics
	// (idle time in nanoseconds), as read: Rates turns two of them into rates.
	Counters map[Metric]float64
	// Sums are the cumulative sums (mean times count) of the MeanOf metrics, whose
	// count is in Counters; Rates makes the mean of the interval of the two.
	Sums map[Metric]float64
	// Missing lists, in catalog order, the normalized metrics that the agent did not
	// give: never invented, never zero. MissingRequired leaves out those whose
	// absence is normal on some brokers.
	Missing []Metric
	// AllPools says that RequestHandlerIdle was read from the counter that adds up every
	// request handler pool of the JVM (Kafka 3.9), not from the broker's own pool (Kafka
	// 4.x): in KRaft combined mode it then also counts the pool of the controller.
	AllPools bool
	// Version is the software version of the broker ("3.9.1") that the agent says through
	// the rule of Koncierge on the MBean app-info; empty when the page has no such series
	// (an agent without that rule, or a Jolokia reader, which does not read it): the
	// version is then not read, which is not the absence of an agent.
	Version string
	// Topics holds the counters of the topics that were asked (ReadTopics), the ones the agent
	// gave; a topic that the broker never wrote is not there. TopicsProblem says why the reading
	// of the topics failed (it never fails the reading of the rest).
	Topics        map[string]TopicCount
	TopicsProblem string
	Diag          Diag
}

// Diag says how the read went, for the line that explains a surprise.
type Diag struct {
	Bytes    int64         // size of the answer
	Duration time.Duration // time the call took
	// Entries is what the answer held: series for the jmx_exporter, reads answered
	// (200) for Jolokia.
	Entries int
	// Skipped is what the reader could not use: invalid lines for the jmx_exporter,
	// reads that Jolokia refused or did not find for Jolokia.
	Skipped int
	// NonNumeric counts the values of known metrics that were ignored because they
	// are not a finite number, or are negative (a ProcessCpuLoad of -1 means "not
	// available").
	NonNumeric int
	// Truncated is true when a Prometheus page ended in the middle of a line.
	Truncated bool
	// FirstProblem names the first line or read that could not be used.
	FirstProblem string
}

var (
	// ErrNoMetric is the error of an answer in which no normalized metric was found:
	// not the agent of a Kafka broker, or rules that export none of the MBeans.
	ErrNoMetric = errors.New("no known broker metric in the answer")
	// ErrTruncated is the error of a Prometheus page that ends in the middle of a
	// line. The Sample that comes with it holds what the complete lines said.
	ErrTruncated = errors.New("the answer is cut short")
)

// MissingRequired is Missing without the optional metrics.
func (s Sample) MissingRequired() []Metric {
	var out []Metric
	for _, m := range s.Missing {
		if d, ok := Lookup(m); ok && !d.Optional {
			out = append(out, m)
		}
	}
	return out
}

// Reader reads the metrics of a broker from its agent. Both readers are safe for
// concurrent use. When the error is not nil the Sample holds the Diag and the time
// only, except for ErrTruncated (see there).
type Reader interface {
	Read(ctx context.Context, e Endpoint) (Sample, error)
}

// Options tune a reader; the zero value is right.
type Options struct {
	// Clock gives the time of the samples (the real one when nil).
	Clock clock.Clock
	// MaxBytes bounds an answer (promtext.DefaultMaxBytes, 16 MiB, when not positive).
	MaxBytes int64
}

// readerBase is what the two readers share.
type readerBase struct {
	opts  Options
	fetch promtext.Fetcher
}

func (b *readerBase) now() time.Time {
	if b.opts.Clock == nil {
		return clock.Real{}.Now()
	}
	return b.opts.Clock.Now()
}

func (b *readerBase) limit() int64 {
	if b.opts.MaxBytes > 0 {
		return b.opts.MaxBytes
	}
	return promtext.DefaultMaxBytes
}

// Close drops the idle connections to the agents.
func (b *readerBase) Close() { b.fetch.Close() }

// valid says whether a value can be kept: all the normalized metrics are counts,
// sizes, ratios or durations, so a negative or non-finite value is not one.
func valid(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 }

// builder gathers the values found for the metrics of the catalog, with the rank
// of the source each came from, and keeps the best.
type builder struct {
	rank map[Metric]int
	s    Sample
	// means and counts hold the two halves of the MeanOf metrics, joined by done.
	means, counts map[Metric]float64
	meanRank      map[Metric]int
	countRank     map[Metric]int
}

func newBuilder(src Source) *builder {
	return &builder{
		rank: map[Metric]int{},
		s:    Sample{Source: src, Gauges: map[Metric]float64{}, Counters: map[Metric]float64{}},

		means: map[Metric]float64{}, counts: map[Metric]float64{},
		meanRank: map[Metric]int{}, countRank: map[Metric]int{},
	}
}

// putMeanOf records one half of a MeanOf metric: the mean, or the count when count is true.
func (b *builder) putMeanOf(def *Def, rank int, count bool, v float64) {
	if !valid(v) {
		b.s.Diag.NonNumeric++
		b.problem(fmt.Sprintf("%s: %v is not a usable value", def.Metric, v))
		return
	}
	vals, ranks := b.means, b.meanRank
	if count {
		vals, ranks = b.counts, b.countRank
	}
	if r, ok := ranks[def.Metric]; ok && r <= rank {
		return
	}
	ranks[def.Metric], vals[def.Metric] = rank, v
}

// put records a value for the metric, read from its source number rank (the lower
// the better); a value from a worse source never replaces one from a better.
func (b *builder) put(def *Def, rank int, v float64) {
	if !valid(v) {
		b.s.Diag.NonNumeric++
		b.problem(fmt.Sprintf("%s: %v is not a usable value", def.Metric, v))
		return
	}
	if r, ok := b.rank[def.Metric]; ok && r <= rank {
		return
	}
	b.rank[def.Metric] = rank
	if def.Metric == RequestHandlerIdle {
		b.s.AllPools = rank >= allPoolsFrom[b.s.Source]
	}
	if def.Kind == Gauge {
		b.s.Gauges[def.Metric] = v
	} else {
		b.s.Counters[def.Metric] = v
	}
}

func (b *builder) problem(what string) {
	if b.s.Diag.FirstProblem == "" {
		b.s.Diag.FirstProblem = what
	}
}

// done lists what is missing.
func (b *builder) done() Sample {
	for m, mean := range b.means {
		if c, ok := b.counts[m]; ok { // a mean without its count is of no use
			b.rank[m] = 0
			if b.s.Sums == nil {
				b.s.Sums = map[Metric]float64{}
			}
			b.s.Sums[m], b.s.Counters[m] = mean*c, c
		}
	}
	for i := range catalog {
		if _, ok := b.rank[catalog[i].Metric]; !ok {
			b.s.Missing = append(b.s.Missing, catalog[i].Metric)
		}
	}
	return b.s
}

// RateSet is what Rates makes of two samples.
type RateSet struct {
	// Interval is the time between the samples.
	Interval time.Duration
	// Values are the rates per second of the Counter metrics, and the idle fraction
	// of the IdleCounter ones (0 to 1, more in the cases the Doc of the metric says).
	Values map[Metric]float64
	// Reset lists the counters that went down between the samples: the broker
	// restarted (or the agent registered the meter anew). They have no value, and a
	// restart only shows on the counters that moved: one that stayed at 0 has its
	// rate, 0, all the same.
	Reset []Metric
}

// Rates computes the rates between two samples of one broker. It gives nothing
// (an empty RateSet) when the samples are not in time order, and no value for a
// counter that went down. A counter that restarted from 0 and already passed its
// previous value is not seen: the interval between samples is a minute, a broker
// does not climb that fast, and the next pair is right again.
//
// The idle ratio of the request threads is made of two readings of one counter only: of the same
// agent, and of the same kind of counter (the pools of the JVM or the broker's own, see
// Sample.AllPools). Two readings of different counters give no ratio, and no reset either.
func Rates(prev, cur Sample) RateSet {
	rs := RateSet{Values: map[Metric]float64{}}
	if prev.At.IsZero() || !cur.At.After(prev.At) {
		return rs
	}
	rs.Interval = cur.At.Sub(prev.At)
	for i := range catalog {
		d := &catalog[i]
		if d.Kind == Gauge {
			continue
		}
		if d.Kind == MeanOf {
			c1, ok1 := prev.Counters[d.Metric]
			c2, ok2 := cur.Counters[d.Metric]
			s1, ok3 := prev.Sums[d.Metric]
			s2, ok4 := cur.Sums[d.Metric]
			switch {
			case !ok1 || !ok2 || !ok3 || !ok4:
			case c2 < c1 || s2 < s1:
				rs.Reset = append(rs.Reset, d.Metric)
			case c2 > c1:
				rs.Values[d.Metric] = (s2 - s1) / (c2 - c1)
			}
			continue
		}
		if d.Kind == IdleCounter && (prev.AllPools != cur.AllPools || prev.Source != cur.Source) {
			continue
		}
		before, ok1 := prev.Counters[d.Metric]
		after, ok2 := cur.Counters[d.Metric]
		if !ok1 || !ok2 {
			continue
		}
		if after < before {
			rs.Reset = append(rs.Reset, d.Metric)
			continue
		}
		if d.Kind == IdleCounter {
			rs.Values[d.Metric] = (after - before) / float64(rs.Interval.Nanoseconds())
		} else {
			rs.Values[d.Metric] = (after - before) / rs.Interval.Seconds()
		}
	}
	return rs
}

// DefaultConcurrency is the number of brokers read at the same time when the
// caller gives none.
const DefaultConcurrency = promtext.DefaultConcurrency

// Result is what ReadAll got from one broker.
type Result = promtext.Result[Sample]

// ReadAll reads every broker with r, at most concurrency at a time; a broker that
// fails holds up no other (see promtext.ReadAll). The result has an entry for each
// broker.
func ReadAll(ctx context.Context, r Reader, endpoints map[int32]Endpoint, concurrency int) map[int32]Result {
	return promtext.ReadAll(ctx, r.Read, endpoints, concurrency)
}
