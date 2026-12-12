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

// The dead letter queue of a sink: the topic its settings name, and what came into it. The entries are counted from the series of
// the total of the topic (topic_end, steps of 5 minutes) once for each reading of Connect, in the background, for the topics of the
// queues only; no route does it.

// dlqOpenFor is how long a problem stays open after the end of the step of the last entry.
const dlqOpenFor = 15 * time.Minute

const (
	dlqSpan  = 24 * time.Hour
	dlqHours = 24
)

// dlqTopicKey is the setting of a sink that names its queue.
const dlqTopicKey = "errors.deadletterqueue.topic.name"

// dlqStat is what is known of the topic of a queue, as of at (Unix ms).
type dlqStat struct {
	At int64
	// TopologyRead says that the topology was read: only then does Exists (the topic is in it) mean anything, absent included.
	// RetentionMs is the retention of the topic when it was read (0 otherwise).
	TopologyRead bool
	Exists       bool
	RetentionMs  int64
	// In1h and In24h are the entries of the last hour and day; Hourly the entries of each of the 24 last hours, the oldest first.
	In1h, In24h int64
	Hourly      []int64
	// Since is the date the series starts from, when it does not cover the 24 hours (0 when it does).
	Since int64
	// LastBy is the end of the step of the last entry, Unix ms: the entry came before it, not at a known minute. 0 for none.
	LastBy int64
	// LastPoint is the last point of the series, Unix ms (0 for a series with none); Stale says that it is older than three steps, or
	// that there is none: the collection is down, and 0 entries then means not read, not none.
	LastPoint int64
	Stale     bool
}

// open says whether the queue took an entry in a step that ended 15 minutes ago at most.
func (s dlqStat) open() bool { return s.LastBy > 0 && s.At-s.LastBy <= dlqOpenFor.Milliseconds() }

// dlqTopicOf is the queue of a sink: "" for a source, and for a sink that sets none.
func dlqTopicOf(cn connect.Connector) string {
	if cn.Type != connect.Sink {
		return ""
	}
	return strings.TrimSpace(cn.Config[dlqTopicKey])
}

// dlqCount counts the entries of a topic over the last 24 hours up to now, from the rises of its total: a fall (a topic made again)
// is no entry, and a hole in the series carries the rise over it to the next point.
func (c *Cluster) dlqCount(ctx context.Context, topic string, now time.Time) (dlqStat, error) {
	out, err := c.dlqCounts(ctx, []string{topic}, now)
	return out[topic], err
}

// dlqCounts counts the queues of several topics with one reading of the series (one per topic every 30 s was too many).
func (c *Cluster) dlqCounts(ctx context.Context, topics []string, now time.Time) (map[string]dlqStat, error) {
	type run struct {
		st                dlqStat
		first, last, prev int64
		n                 int
	}
	runs := make(map[string]*run, len(topics))
	for _, t := range topics {
		runs[t] = &run{st: dlqStat{At: now.UnixMilli(), Hourly: make([]int64, dlqHours)}}
	}
	to, step := now.Unix(), int64(collector.StepAgg)
	from := to - int64(dlqSpan/time.Second)
	err := c.coll.FoldSeries(ctx, collector.KindTopicEnd, topics, collector.StepAgg, from-step, to, func(key string, b series.Block) {
		r := runs[key]
		if r == nil {
			return
		}
		for i, v := range b.Vals {
			t := b.Start + int64(i)*int64(b.Step)
			if v == series.Missing || t > to || (r.n > 0 && t <= r.last) {
				continue
			}
			if r.n == 0 {
				r.first = t
			} else if end := t + step; v > r.prev && end > from {
				r.st.In24h += v - r.prev
				if end > to-3600 {
					r.st.In1h += v - r.prev
				}
				r.st.LastBy = end * 1000
				h := dlqHours - 1 - int(max(0, to-end)/3600)
				r.st.Hourly[max(0, h)] += v - r.prev
			}
			r.last, r.prev = t, v
			r.n++
		}
	})
	if err != nil {
		return nil, err
	}
	out := make(map[string]dlqStat, len(runs))
	for t, r := range runs {
		if r.n == 0 {
			r.st.Since = r.st.At
		} else if r.first > from+step {
			r.st.Since = r.first * 1000
		}
		if r.n > 0 {
			r.st.LastPoint = r.last * 1000
		}
		r.st.Stale = r.n == 0 || to-r.last > 3*step
		out[t] = r.st
	}
	return out, nil
}

// readDLQs counts the queues of the sinks of a reading. A queue that cannot be counted is left out.
func (c *Cluster) readDLQs(ctx context.Context, rd connectReading, now time.Time) map[string]dlqStat {
	if c.coll == nil {
		return nil
	}
	var topics []string
	for _, cn := range rd.list {
		if t := dlqTopicOf(cn); t != "" && !slices.Contains(topics, t) {
			topics = append(topics, t)
		}
	}
	if len(topics) == 0 {
		return nil
	}
	topo := c.coll.Latest().Topology
	counts, err := c.dlqCounts(ctx, topics, now)
	if err != nil {
		return nil
	}
	out := make(map[string]dlqStat, len(topics))
	for _, t := range topics {
		st := counts[t]
		if topo != nil {
			st.TopologyRead = true
			if tp := topo.Topic(t); tp != nil {
				st.Exists = true
				if tp.RetentionRead {
					st.RetentionMs = tp.RetentionMs
				}
			}
		}
		out[t] = st
	}
	return out
}

// connectDLQOut is the queue of a sink in its detail. Topic is empty for a sink that has none; Read says that the entries were
// counted (the collection or the series failed otherwise).
type connectDLQOut struct {
	Topic string `json:"topic"`
	Read  bool   `json:"read"`
	// Exists is left out when the topology was not read: an unknown, not an absence.
	Exists      *bool   `json:"exists,omitempty"`
	RetentionMs int64   `json:"retention_ms,omitempty"`
	In1h        int64   `json:"in_1h"`
	In24h       int64   `json:"in_24h"`
	Hourly      []int64 `json:"hourly"`
	// Since, when set, is the start of the series, later than 24 hours ago; LastBy the end of the step of the last entry.
	Since  int64 `json:"since,omitempty"`
	LastBy int64 `json:"last_by,omitempty"`
	// LastPoint is the last point of the series, Unix ms; Stale that it is older than three steps (or none): the counts are then not read.
	LastPoint int64 `json:"last_point,omitempty"`
	Stale     bool  `json:"stale"`
	// SharedWith are the other sinks (<connect>/<connector>) that name the same topic: their entries cannot be told apart.
	SharedWith []string `json:"shared_with"`
	// SharedTotal is how many they are: the list of a page of connectors keeps the first dlqSharedShown names only.
	SharedTotal int `json:"shared_total"`
}

// dlqSharedShown bounds the names of SharedWith in the list of connectors (the detail of a connector gives them all).
const dlqSharedShown = 20

// dlqShares names, by topic of a queue, the sinks (<connect>/<connector>) of every Connect of the cluster that set it: computed once
// for a response, not for each connector.
func (c *Cluster) dlqShares() map[string][]string {
	out := map[string][]string{}
	for _, cc := range c.connects {
		for _, cn := range cc.snapshot().list {
			if t := dlqTopicOf(cn); t != "" {
				out[t] = append(out[t], cc.cfg.Name+"/"+cn.Name)
			}
		}
	}
	return out
}

// dlqOutOf gives the queue of a sink, nil for a source.
func (c *Cluster) dlqOutOf(connectName string, cn connect.Connector) *connectDLQOut {
	return c.dlqOutFrom(c.dlqShares(), connectName, cn)
}

// dlqOutFrom is dlqOutOf with the shares already computed (dlqShares).
func (c *Cluster) dlqOutFrom(shares map[string][]string, connectName string, cn connect.Connector) *connectDLQOut {
	if cn.Type != connect.Sink {
		return nil
	}
	out := &connectDLQOut{Topic: dlqTopicOf(cn), Hourly: []int64{}, SharedWith: []string{}}
	if out.Topic == "" {
		return out
	}
	self := connectName + "/" + cn.Name
	for _, name := range shares[out.Topic] {
		if name != self {
			out.SharedWith = append(out.SharedWith, name)
		}
	}
	slices.Sort(out.SharedWith)
	out.SharedTotal = len(out.SharedWith)
	for _, cc := range c.connects {
		if cc.cfg.Name != connectName {
			continue
		}
		if st, ok := cc.snapshot().dlq[out.Topic]; ok {
			out.Read, out.RetentionMs, out.In1h, out.In24h, out.Hourly, out.Since, out.LastBy = true, st.RetentionMs, st.In1h, st.In24h, st.Hourly, st.Since, st.LastBy
			out.LastPoint, out.Stale = st.LastPoint, st.Stale
			if st.TopologyRead {
				out.Exists = &st.Exists
			}
		}
	}
	return out
}

// dlqIssues gives a problem to each sink whose queue took an entry lately.
func dlqIssues(connectName string, rd connectReading) []diag.Issue {
	var out []diag.Issue
	for _, cn := range rd.list {
		st, ok := rd.dlq[dlqTopicOf(cn)]
		if !ok || !st.open() {
			continue
		}
		subject := connectName + "/" + cn.Name
		out = append(out, diag.Issue{ID: diag.KindConnectorDLQ + ":" + subject, Kind: diag.KindConnectorDLQ, Severity: diag.Warn,
			Subject: subject, Counts: diag.Counts{DeadLetters: st.In1h}, Total: 1, Detail: dlqTopicOf(cn)})
	}
	return out
}
