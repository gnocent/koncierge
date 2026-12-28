package clusters

import (
	"context"
	"slices"
	"strings"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/connect"
	"koncierge/internal/diag"
	"koncierge/internal/series"
)

// The flow of a connector (S-6): for each topic it works on, what the collection saw going into the topic and, for a sink,
// what its group reads and what is left to read. Pure composition: the points are read elsewhere, nothing here asks the time,
// the database or the cluster.

// flowPoint is one point of a series of the collection: at Unix seconds, the value.
type flowPoint struct {
	At int64
	V  int64
}

// flowPair is the last two points of a counter series, the older first; Has says how many of them exist (0, 1 or 2).
type flowPair struct {
	Prev, Last flowPoint
	Has        int
}

// connectFlowIn is what the collection holds for a connector: by topic, the total of the topic (topic_end), and, for a sink,
// the commits of its group on the topic (group_commit) and its lag (group_lag, the last point). A topic absent from a map has no series.
type connectFlowIn struct {
	Sink    bool
	Topics  []string
	Ends    map[string]flowPair
	Commits map[string]flowPair
	Lags    map[string]flowPoint
}

// connectFlowOut is the flow of one topic. Read false says that the collection has no series for the topic: it is not a rate of zero.
type connectFlowOut struct {
	Topic string `json:"topic"`
	Read  bool   `json:"read"`
	// Rate is the messages per second that came into the topic between the last two points; nil when fewer than two points or
	// when the total fell (a topic made again).
	Rate *float64 `json:"rate,omitempty"`
	// At is the last point, Unix ms; 0 without series.
	At   int64               `json:"at,omitempty"`
	Sink *connectFlowSinkOut `json:"sink,omitempty"`
	// NoReader is said only when true, for a source: the topic holds data that no group reads. Absent is not "it has a reader".
	NoReader bool `json:"no_reader,omitempty"`
	// Readers are those of the topic (readers=1), what is wrong first, ReadersTotal how many there are.
	Readers      []connectReaderOut `json:"readers,omitempty"`
	ReadersTotal *int               `json:"readers_total,omitempty"`
	// ReadersPartial: groups may be missing, so the list and its count are lower bounds.
	ReadersPartial bool `json:"readers_partial,omitempty"`
	// The topic itself (readers=1, connect_readers.go): messages kept, mean size in bytes, retention by age in ms (-1: none). Absent: not known.
	Kept        *int64 `json:"kept,omitempty"`
	Partitions  int    `json:"partitions,omitempty"`
	MeanSize    *int64 `json:"mean_size,omitempty"`
	RetentionMs int64  `json:"retention_ms,omitempty"`
	Compacted   bool   `json:"compacted,omitempty"`
}

// connectFlowSinkOut is the group of a sink on a topic. Read false: the collection has neither its commits nor its lag.
type connectFlowSinkOut struct {
	Read     bool     `json:"read"`
	ReadRate *float64 `json:"read_rate,omitempty"`
	Lag      *int64   `json:"lag,omitempty"`
	At       int64    `json:"at,omitempty"`
}

// markNoReader says which topics of a source nobody reads, by the rule of the flows (diag.ReadersUnknown).
func markNoReader(flows []connectFlowOut, in diag.Input) {
	none := diag.NoReaderTopics(in)
	for i := range flows {
		flows[i].NoReader = none[flows[i].Topic]
	}
}

// flowRateOf is the speed of a counter between the last two points of a pair.
func flowRateOf(p flowPair) *float64 {
	dt := p.Last.At - p.Prev.At
	if p.Has < 2 || dt <= 0 || p.Last.V < p.Prev.V {
		return nil
	}
	v := float64(p.Last.V-p.Prev.V) / float64(dt)
	return &v
}

// connectFlow composes the flow of each topic, in the order of in.Topics; no topic gives an empty list, never nil.
func connectFlow(in connectFlowIn) []connectFlowOut {
	out := make([]connectFlowOut, 0, len(in.Topics))
	for _, t := range in.Topics {
		f := connectFlowOut{Topic: t}
		if e, ok := in.Ends[t]; ok && e.Has > 0 {
			f.Read, f.Rate, f.At = true, flowRateOf(e), e.Last.At*1000
		}
		if in.Sink {
			s := &connectFlowSinkOut{}
			if c, ok := in.Commits[t]; ok && c.Has > 0 {
				s.Read, s.ReadRate, s.At = true, flowRateOf(c), c.Last.At*1000
			}
			if l, ok := in.Lags[t]; ok {
				lag := l.V
				s.Read, s.Lag, s.At = true, &lag, max(s.At, l.At*1000)
			}
			f.Sink = s
		}
		out = append(out, f)
	}
	return out
}

// connectFlowWindow is how far back the last points are looked for: six slots of the collection.
const connectFlowWindow = 30 * 60

// lastPoints keeps the last two measured points of a block.
func lastPoints(b series.Block) flowPair {
	var p flowPair
	for i, v := range b.Vals {
		if v == series.Missing {
			continue
		}
		p.Prev, p.Last = p.Last, flowPoint{At: b.Start + int64(i)*int64(b.Step), V: v}
		p.Has = min(p.Has+1, 2)
	}
	return p
}

// flowTopics are the topics whose flow is told: those of the connector, and the one a source names in `topic`, which Connect lists
// only once something was written to it. A reference (${file:…}) names none.
func flowTopics(cn connect.Connector, topics []string) []string {
	t := strings.TrimSpace(cn.Config["topic"])
	if cn.Type != connect.Source || t == "" || strings.Contains(t, "${") || slices.Contains(topics, t) {
		return topics
	}
	out := append(slices.Clone(topics), t)
	slices.Sort(out)
	return out
}

// flowsOf is the flow of the topics of a connector, from the series of the collection (topic_end, and for a sink group_commit and
// group_lag of its group): nothing is asked of Connect or of the cluster. A series that cannot be read is a series that is not there.
func (c *Cluster) flowsOf(ctx context.Context, cn connect.Connector, topics []string) []connectFlowOut {
	in := connectFlowIn{Sink: cn.Type == connect.Sink, Topics: topics}
	if c.coll != nil && len(topics) > 0 {
		to := c.clk.Now().Unix()
		from := to - connectFlowWindow
		read := func(kind string, keys []string) map[string]series.Block {
			m, err := c.coll.SeriesOf(ctx, kind, keys, collector.StepAgg, from, to)
			if err != nil {
				return nil
			}
			return m
		}
		in.Ends, in.Commits, in.Lags = map[string]flowPair{}, map[string]flowPair{}, map[string]flowPoint{}
		for t, b := range read(collector.KindTopicEnd, topics) {
			in.Ends[t] = lastPoints(b)
		}
		if in.Sink {
			keys := make([]string, len(topics))
			for i, t := range topics {
				keys[i] = cn.Group() + "|" + t
			}
			for k, b := range read(collector.KindGroupCommit, keys) {
				in.Commits[strings.TrimPrefix(k, cn.Group()+"|")] = lastPoints(b)
			}
			for k, b := range read(collector.KindGroupLag, keys) {
				if p := lastPoints(b); p.Has > 0 {
					in.Lags[strings.TrimPrefix(k, cn.Group()+"|")] = p.Last
				}
			}
		}
	}
	out := connectFlow(in)
	// The series keep one reading per five minutes: while the offsets are read, the rates are not taken from them.
	if c.coll != nil {
		if last := c.coll.Latest().Offsets; last != nil && c.clk.Now().Sub(time.UnixMilli(last.At)) < time.Duration(collector.StepAgg)*time.Second {
			liveSpeeds(out, cn.Group(), c.coll.Live())
		}
	}
	return out
}

// liveSpeeds gives the flows the rates of the page of the topic, taken between two readings at their own hour.
func liveSpeeds(flows []connectFlowOut, group string, a collector.Aggregates) {
	read := map[string]float64{}
	for _, l := range a.Lags {
		if l.Group == group && !l.RateUnknown {
			read[l.Topic] = l.Rate
		}
	}
	for i := range flows {
		f := &flows[i]
		f.Rate = nil
		if r, ok := a.Rates[f.Topic]; ok && !a.RateUnknown[f.Topic] {
			f.Rate = &r
		}
		if f.Sink == nil {
			continue
		}
		f.Sink.ReadRate = nil
		if r, ok := read[f.Topic]; ok {
			f.Sink.ReadRate = &r
		}
	}
}
