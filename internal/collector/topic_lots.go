package collector

import (
	"cmp"
	"slices"
	"sync"
	"time"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/source"
)

const (
	// LotsWindow is the span over which the lots of the topics are averaged.
	LotsWindow = 15 * time.Minute
	// LotsTopics is how many topics are read at each broker: the most written of the cluster.
	LotsTopics = brokermetrics.MaxTopics
	// lotsMaxGap is the longest span between two readings of a broker that is taken as one
	// interval: past it (rounds missed), the second reading is a new start.
	lotsMaxGap = 5 * time.Minute
)

// TopicLots is what the brokers say of the writes of a topic over the window, added up over
// every broker that leads one of its partitions, per second.
type TopicLots struct {
	Topic    string
	Messages float64 // messages received per second
	Bytes    float64 // bytes received per second
	Lots     float64 // produce requests per second: one batch per partition written
	// Covered is the span the rates stand on (at most LotsWindow).
	Covered time.Duration
}

// TopicLotsView is what the collector knows of the lots of a cluster.
type TopicLotsView struct {
	// Measured says that agents gave the counters of the topics within the window. When it is
	// false (no agent, or agents without these counters) nothing is known, and Topics is empty.
	Measured bool
	Window   time.Duration
	// Topics are the topics with at least one interval, most messages first. A topic that left
	// the most written keeps its figures until its window is empty.
	Topics []TopicLots
	// Cluster is the lots per second of all the brokers that answered, over the same window as
	// the topics (every produce request, of any topic); nil when nothing is read. ClusterCovered is
	// the time of the window that they cover: a topic may be read over less of it.
	Cluster        *float64
	ClusterCovered time.Duration
	// Partial says that more topics are written than are read (LotsTopics at most), as of the last round.
	Partial bool
}

type lotPoint struct {
	at int64 // ms
	c  brokermetrics.TopicCount
}

// lotSpan is the growth of the counters of a topic at one broker between two readings.
type lotSpan struct {
	broker   int32
	from, to int64 // ms
	d        brokermetrics.TopicCount
}

// lotsStore keeps, in memory only, the last counters of each broker for each topic it leads and
// the intervals of the window.
type lotsStore struct {
	mu    sync.Mutex
	prev  map[int32]map[string]lotPoint
	spans map[string][]lotSpan
	// cprev and cspans are the same for the produce requests of each broker that answered,
	// whatever the topics asked of it.
	cprev    map[int32]lotPoint
	cspans   []lotSpan
	lastSeen int64 // ms, the last round in which some broker gave counters
	// more is true when the last round left written topics unread (see writtenTopics).
	more bool
}

// setMore keeps, at each round, whether more topics are written than were asked.
func (l *lotsStore) setMore(more bool) {
	l.mu.Lock()
	l.more = more
	l.mu.Unlock()
}

func newLotsStore() *lotsStore {
	return &lotsStore{prev: map[int32]map[string]lotPoint{}, spans: map[string][]lotSpan{}, cprev: map[int32]lotPoint{}}
}

// reset forgets the last counters (not the intervals), as the other references of the agents.
func (l *lotsStore) reset() {
	l.mu.Lock()
	l.prev = map[int32]map[string]lotPoint{}
	l.cprev = map[int32]lotPoint{}
	l.mu.Unlock()
}

// absorb takes a round. asked is what each broker was asked; read gives the sample of the brokers
// that answered. A broker that did not answer keeps its last counters: the interval that follows
// is a long one, taken as one if it is not past lotsMaxGap. A counter that went back (restart), a
// topic that the broker gave no counters for, or that it was not asked (it no longer leads it), starts
// again from its next reading: no interval is made of two readings that do not follow each other.
func (l *lotsStore) absorb(at time.Time, asked map[int32][]string, read map[int32]brokermetrics.Sample) {
	now := at.UnixMilli()
	l.mu.Lock()
	defer l.mu.Unlock()
	for id := range l.prev {
		if _, ok := asked[id]; !ok {
			delete(l.prev, id)
		}
	}
	for id, topics := range asked {
		s, ok := read[id]
		if !ok {
			continue
		}
		old := l.prev[id]
		cur := make(map[string]lotPoint, len(topics))
		for _, t := range topics {
			c, ok := s.Topics[t]
			if !ok {
				continue
			}
			l.lastSeen = now
			cur[t] = lotPoint{now, c}
			p, had := old[t]
			if !had || now <= p.at || now-p.at > lotsMaxGap.Milliseconds() ||
				c.Messages < p.c.Messages || c.Bytes < p.c.Bytes || c.Lots < p.c.Lots {
				continue
			}
			l.spans[t] = append(l.spans[t], lotSpan{id, p.at, now, brokermetrics.TopicCount{
				Messages: c.Messages - p.c.Messages, Bytes: c.Bytes - p.c.Bytes, Lots: c.Lots - p.c.Lots}})
		}
		l.prev[id] = cur
	}
	for id, s := range read {
		n, ok := s.Counters[brokermetrics.ProduceRequests]
		if !ok {
			delete(l.cprev, id)
			continue
		}
		if p, had := l.cprev[id]; had && now > p.at && now-p.at <= lotsMaxGap.Milliseconds() && n >= p.c.Lots {
			l.cspans = append(l.cspans, lotSpan{id, p.at, now, brokermetrics.TopicCount{Lots: n - p.c.Lots}})
		}
		l.cprev[id] = lotPoint{now, brokermetrics.TopicCount{Lots: n}}
	}
	for id, p := range l.cprev { // a broker gone for longer than a gap starts again
		if now-p.at > lotsMaxGap.Milliseconds() {
			delete(l.cprev, id)
		}
	}
	cut := now - LotsWindow.Milliseconds()
	l.cspans = slices.DeleteFunc(l.cspans, func(x lotSpan) bool { return x.to <= cut })
	for t, sp := range l.spans {
		sp = slices.DeleteFunc(sp, func(x lotSpan) bool { return x.to <= cut })
		if len(sp) == 0 {
			delete(l.spans, t)
			continue
		}
		l.spans[t] = sp
	}
}

// liveRates gives the growth of every broker over the intervals that end within the window, and the
// time that at least one of them covers: a leader that takes over from another is not added to it,
// brokers that write together are. An interval that begins before the window counts whole, growth and time.
func liveRates(sp []lotSpan, cut int64) (brokermetrics.TopicCount, int64) {
	var live []lotSpan
	var d brokermetrics.TopicCount
	for _, x := range sp {
		if x.to > cut {
			live = append(live, x)
			d.Messages += x.d.Messages
			d.Bytes += x.d.Bytes
			d.Lots += x.d.Lots
		}
	}
	slices.SortFunc(live, func(a, b lotSpan) int { return cmp.Compare(a.from, b.from) })
	var ms, end int64
	for _, x := range live {
		from := max(x.from, end)
		if x.to > from {
			ms += x.to - from
		}
		end = max(end, x.to)
	}
	return d, ms
}

// firstTopic is when the first interval of a topic that ends within the window begins, 0 without any. The brokers are read before the
// topics to ask them are known: the lots of that time would count in the total of the cluster only.
func (l *lotsStore) firstTopic(cut int64) int64 {
	var first int64
	for _, sp := range l.spans {
		for _, x := range sp {
			if x.to > cut && (first == 0 || x.from < first) {
				first = x.from
			}
		}
	}
	return first
}

// view works out the rates: the growth of every broker, over the time that at least one of them covers.
func (l *lotsStore) view(now time.Time) TopicLotsView {
	l.mu.Lock()
	defer l.mu.Unlock()
	cut := now.UnixMilli() - LotsWindow.Milliseconds()
	v := TopicLotsView{Window: LotsWindow, Measured: l.lastSeen > cut, Partial: l.more}
	if d, ms := liveRates(l.cspans, max(cut, l.firstTopic(cut))); ms > 0 {
		r := d.Lots / (float64(ms) / 1000)
		v.Cluster = &r
		v.ClusterCovered = min(time.Duration(ms)*time.Millisecond, LotsWindow)
	}
	if !v.Measured {
		return v
	}
	for t, sp := range l.spans {
		d, ms := liveRates(sp, cut)
		out := TopicLots{Topic: t}
		if ms > 0 {
			sec := float64(ms) / 1000
			out.Messages, out.Bytes, out.Lots = d.Messages/sec, d.Bytes/sec, d.Lots/sec
			out.Covered = min(time.Duration(ms)*time.Millisecond, LotsWindow)
		}
		if out.Covered > 0 {
			v.Topics = append(v.Topics, out)
		}
	}
	slices.SortFunc(v.Topics, func(a, b TopicLots) int {
		if c := cmp.Compare(b.Messages, a.Messages); c != 0 {
			return c
		}
		return cmp.Compare(a.Topic, b.Topic)
	})
	return v
}

// TopicLots gives the lots of the topics, as the agents counted them over the last 15 minutes.
func (c *Cluster) TopicLots() TopicLotsView {
	if c.agents == nil || c.agents.lots == nil {
		return TopicLotsView{Window: LotsWindow}
	}
	return c.agents.lots.view(c.clk.Now())
}

// writtenTopics gives the topics to read at the brokers: the LotsTopics most written ones, by
// the end offsets of the offsets collection (messages per second, the internal topics left out,
// a rate not yet measured counting for nothing), and for each broker those of them that it leads
// at least one partition of. more says that other topics are written and left unread.
func (c *Cluster) writtenTopics(topo *source.Topology) (out map[int32][]string, more bool) {
	type tr struct {
		name string
		rate float64
	}
	c.bufMu.RLock()
	var ranked []tr
	for name, t := range c.topics {
		if p := counterPace(t.ends, c.readEvery()); p.known && p.rate > 0 {
			ranked = append(ranked, tr{name, p.rate})
		}
	}
	c.bufMu.RUnlock()
	slices.SortFunc(ranked, func(a, b tr) int {
		if c := cmp.Compare(b.rate, a.rate); c != 0 {
			return c
		}
		return cmp.Compare(a.name, b.name)
	})
	byName := make(map[string]*source.Topic, len(topo.Topics))
	for i := range topo.Topics {
		byName[topo.Topics[i].Name] = &topo.Topics[i]
	}
	out = map[int32][]string{}
	n := 0
	for _, r := range ranked {
		t := byName[r.name]
		if t == nil || t.Internal || !brokermetrics.ValidTopic(r.name) {
			continue
		}
		if n++; n > LotsTopics {
			more = true
			break
		}
		seen := map[int32]bool{}
		for _, p := range t.Partitions {
			if p.Leader >= 0 && !seen[p.Leader] {
				seen[p.Leader] = true
				out[p.Leader] = append(out[p.Leader], r.name)
			}
		}
	}
	return out, more
}
