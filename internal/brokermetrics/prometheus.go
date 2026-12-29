package brokermetrics

import (
	"context"
	"errors"
	"fmt"
	"io"

	"koncierge/internal/promtext"
)

// DefaultPrometheusPath is where the jmx_exporter serves its page.
const DefaultPrometheusPath = "/metrics"

// Prometheus reads the page of a jmx_exporter. It knows the series of the rules
// that Koncierge ships (bench/collect/jmx-exporter-kafka.yml) and those of
// the Kafka example of the jmx_exporter project; a series of any other name is
// ignored, and a metric that no known series gives is in Sample.Missing.
type Prometheus struct{ readerBase }

// NewPrometheus returns the reader of the jmx_exporter.
func NewPrometheus(o Options) *Prometheus { return &Prometheus{readerBase{opts: o}} }

// VersionSeries is the series of the rule of Koncierge on kafka.server:type=app-info: value 1,
// label version (the jmx_exporter drops the suffix _info of an information series).
const VersionSeries = "koncierge_broker_version"

// A candidate is a series that gives a metric, and its rank among the sources of
// the metric.
type promCandidate struct {
	def    *Def
	rank   int
	labels map[string]string
	// count is true for the series of the count of a MeanOf metric.
	count bool
}

// promIndex finds the candidates of a series by its name.
var promIndex = func() map[string][]promCandidate {
	idx := map[string][]promCandidate{}
	for i := range catalog {
		for rank, s := range catalog[i].Prometheus {
			idx[s.Name] = append(idx[s.Name], promCandidate{&catalog[i], rank, s.Labels, false})
		}
		for rank, s := range catalog[i].CountPrometheus {
			idx[s.Name] = append(idx[s.Name], promCandidate{&catalog[i], rank, s.Labels, true})
		}
	}
	return idx
}()

// matches says whether the series has exactly the labels of the candidate.
func (c promCandidate) matches(s promtext.Sample) bool {
	if len(s.Labels) != len(c.labels) {
		return false
	}
	for _, l := range s.Labels {
		if v, ok := c.labels[l.Name]; !ok || v != l.Value {
			return false
		}
	}
	return true
}

// Read fetches the page and extracts the normalized metrics. The error is that of
// the call (network, status, timeout, a page that is too large or cut short), or
// ErrNoMetric when the page holds none of the metrics.
func (p *Prometheus) Read(ctx context.Context, e Endpoint) (Sample, error) {
	return p.ReadTopics(ctx, e, nil)
}

// ReadTopics is Read, with the counters of the topics taken from the same page: the series
// with a label topic of the Kafka example of the jmx_exporter project, for the topics asked
// only. No request is added; a page without them gives none, which is not an error.
func (p *Prometheus) ReadTopics(ctx context.Context, e Endpoint, topics []string) (Sample, error) {
	if e.Path == "" {
		e.Path = DefaultPrometheusPath
	}
	start := p.now()
	b := newBuilder(SourcePrometheus)
	var st promtext.Stats
	var want map[string]bool
	var set topicSet
	if topics = cleanTopics(topics); len(topics) > 0 {
		want, set = make(map[string]bool, len(topics)), topicSet{}
		for _, t := range topics {
			want[t] = true
		}
	}
	err := p.fetch.Do(ctx, e, promtext.Request{Accept: "text/plain;version=0.0.4;q=1,*/*;q=0.1"}, func(body io.Reader) error {
		var err error
		st, err = promtext.Scan(body, p.limit(), func(sm promtext.Sample) {
			if sm.Name == VersionSeries {
				if v, ok := sm.Label("version"); ok && v != "" && b.s.Version == "" {
					b.s.Version = v
				}
				return
			}
			if want != nil {
				var i int
				switch sm.Name {
				case topicMessagesSeries:
					i = 0
				case topicBytesSeries:
					i = 1
				case topicLotsSeries:
					i = 2
				default:
					i = -1
				}
				if t, ok := sm.Label("topic"); i >= 0 && ok {
					if want[t] {
						set.put(t, i, sm.Value)
					}
					return
				}
			}
			for _, c := range promIndex[sm.Name] {
				if c.matches(sm) {
					if c.def.Kind == MeanOf {
						b.putMeanOf(c.def, c.rank, c.count, sm.Value)
					} else {
						b.put(c.def, c.rank, sm.Value)
					}
				}
			}
		})
		return err
	})
	end := p.now()
	b.s.At = end
	b.s.Diag.Duration = end.Sub(start)
	b.s.Diag.Bytes, b.s.Diag.Entries, b.s.Diag.Skipped, b.s.Diag.Truncated = st.Bytes, st.Samples, st.Skipped, st.Truncated
	if b.s.Diag.FirstProblem == "" {
		b.s.Diag.FirstProblem = st.FirstSkipped
	}
	if err != nil {
		if errors.Is(err, promtext.ErrTooLarge) {
			err = fmt.Errorf("the page is larger than %d MiB (the generic rules of the jmx_exporter export every MBean: use the rules file of Koncierge): %w", p.limit()>>20, err)
		}
		return Sample{At: end, Source: SourcePrometheus, Diag: b.s.Diag}, err
	}
	s := b.done()
	if want != nil {
		s.Topics = set.counts()
	}
	if len(b.rank) == 0 {
		s.Gauges, s.Counters = nil, nil
		return s, fmt.Errorf("%w (%d series, %d invalid lines%s)", ErrNoMetric, st.Samples, st.Skipped, suffix(s.Diag.FirstProblem))
	}
	if st.Truncated {
		return s, fmt.Errorf("%w: the last line has no line feed", ErrTruncated)
	}
	return s, nil
}

func suffix(first string) string {
	if first == "" {
		return ""
	}
	return ", first: " + first
}
