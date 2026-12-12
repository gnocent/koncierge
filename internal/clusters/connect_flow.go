package clusters

import (
	"context"
	"strings"

	"koncierge/internal/collector"
	"koncierge/internal/connect"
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
}

// connectFlowSinkOut is the group of a sink on a topic. Read false: the collection has neither its commits nor its lag.
type connectFlowSinkOut struct {
	Read     bool     `json:"read"`
	ReadRate *float64 `json:"read_rate,omitempty"`
	Lag      *int64   `json:"lag,omitempty"`
	At       int64    `json:"at,omitempty"`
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
	return connectFlow(in)
}
