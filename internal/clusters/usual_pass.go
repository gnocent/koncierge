package clusters

import (
	"context"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/series"
)

// The usual values of the topics and of the groups, for the lists and the headers: one reading of the
// 7 days before the last slice that is over, of what the screens compare with the habit, kept for
// usualEvery and made again in the background (a list never waits for it: it has the last one, or
// none while the first is read). For each series the pass keeps the mean of the last hour (what is compared)
// and the usual of that same hour (the median of the same hour of the 7 days before, usual_window.go), both
// frozen by the pass, and, for the reading of a group, its 95th percentile.
//
//   - a topic: what is produced, from topic_end (a counter, so a rate);
//   - a group: what it reads, the rates of its group|topic pairs added slot by slot (group_commit), its
//     lag, from group_total, and the 95th percentile of what it reads: its usual speed.
//
// The topics' read and lag (the sums over their groups) are not kept: adding them would need a series
// of 7 days for each topic, 8 KB of memory for each of the 25,000.
const (
	usualEvery = 30 * time.Minute
	// usualRetry is how long a pass that failed is not tried again.
	usualRetry = time.Minute
	// usualMaxAge is how old a pass may be and still be served: if the readings fail on and on, the last one
	// goes on being given with a last hour that is hours old, so after this it is no longer given.
	usualMaxAge = 2 * time.Hour
	// usualBound is how long a pass may take: past it the lists do not serve the usual values (the headers
	// and the flow do, they only look up one object each).
	usualBound = 10 * time.Second
)

// UsualOut is the usual value of a figure, as the API says it. Value is the usual of the last hour, the median
// of the same hour of the 7 days before, absent when it is not known; Now is the mean of the last hour, the
// figure that is compared with the value, absent when half its slots have no measure; Days is how many of the
// 7 days have measures in that hour, known or not. When Value is absent Reason says why: "short_history" (the
// series is younger than the 7 days, AgeDays says how old) or "few_days" (fewer than 5 of the 7 days have
// measures in the hour, Days says how many).
type UsualOut struct {
	Value   *float64 `json:"value,omitempty"`
	Now     *float64 `json:"now,omitempty"`
	Days    int      `json:"days"`
	Reason  string   `json:"reason,omitempty"`
	AgeDays *int     `json:"age_days,omitempty"`
	// Weekly says that Value is the median of the days of the same kind (weekend or working day) of the 14 days before; false,
	// of the last 7 days: the days of that kind are too few, or the series is younger than 9 days.
	Weekly bool `json:"weekly,omitempty"`
}

// out is the usual of the pass for a series.
func (r *usualRef) out() *UsualOut {
	if r == nil {
		return nil
	}
	o := &UsualOut{Days: int(r.days)}
	switch r.why {
	case usualWhyNone:
		v := float64(r.val)
		o.Value, o.Weekly = &v, r.weekly
	case usualWhyHistory:
		age := int(r.age)
		o.Reason, o.AgeDays = "short_history", &age
	case usualWhyDays:
		o.Reason = "few_days"
	}
	if r.hasNow {
		n := float64(r.now)
		o.Now = &n
	}
	return o
}

// TopicUsual is the `usual` of a topic: what is produced into it.
type TopicUsual struct {
	Rate *UsualOut `json:"rate,omitempty"`
}

// GroupUsual is the `usual` of a group: what it reads (msg/s) and its lag (messages) at this hour, and the
// 95th percentile of what it reads over the 7 days, its usual speed (Value and Days only; known from 4 days).
type GroupUsual struct {
	Read    *UsualOut `json:"read,omitempty"`
	Lag     *UsualOut `json:"lag,omitempty"`
	ReadP95 *UsualOut `json:"read_p95,omitempty"`
}

// BrokerUsual is the `usual` of a broker: the bytes per second it takes in (what is produced) and sends out
// (what is read) at this hour, as the agent of the broker says them. A broker without an agent has none.
type BrokerUsual struct {
	BytesIn  *UsualOut `json:"bytes_in,omitempty"`
	BytesOut *UsualOut `json:"bytes_out,omitempty"`
}

// broker gives the usual of a broker; nil for a broker the pass has no series of.
func (p *usualPass) broker(id int32) *BrokerUsual {
	if p == nil {
		return nil
	}
	in, out := p.bytesIn[id], p.bytesOut[id]
	if in == nil && out == nil {
		return nil
	}
	return &BrokerUsual{BytesIn: in.out(), BytesOut: out.out()}
}

// BrokerWrite is the usual of the time a write takes on a broker, in milliseconds, at this hour. Usual is nil for a broker with no series.
type BrokerWrite struct {
	Usual *UsualOut
}

type brokerWrite struct {
	ref *usualRef
}

// writeMeans gives, for every broker that has an agent and a series of produce_mean_ms, its usual;
// the pass has read it, nothing is calculated here. The map is empty when there is no pass.
func (p *usualPass) writeMeans() map[int32]BrokerWrite {
	out := map[int32]BrokerWrite{}
	if p == nil {
		return out
	}
	for id, w := range p.writes {
		out[id] = BrokerWrite{Usual: w.ref.out()}
	}
	return out
}

// usualPass is the result of a reading.
type usualPass struct {
	at     time.Time
	loc    *time.Location
	topics map[string]*usualRef
	read   map[string]*usualRef
	lag    map[string]*usualRef
	p95    map[string]Usual
	// bytesIn and bytesOut are the usual of the bytes taken in and sent out by each broker that has an agent.
	bytesIn, bytesOut map[int32]*usualRef
	// writes is, for each broker that has an agent, the usual of the time a write takes (produce_mean_ms, a delay).
	writes map[int32]*brokerWrite
	// slow says that the pass took more than usualBound.
	slow bool
}

// topic gives the usual of a topic; nil for a topic the pass has no series of.
func (p *usualPass) topic(name string) *TopicUsual {
	if p == nil {
		return nil
	}
	h, ok := p.topics[name]
	if !ok {
		return nil
	}
	return &TopicUsual{Rate: h.out()}
}

// group gives the usual of a group; nil for a group the pass has no series of.
func (p *usualPass) group(name string) *GroupUsual {
	if p == nil {
		return nil
	}
	r, l, s := p.read[name], p.lag[name], p.p95[name]
	if r == nil && l == nil && s.Days == 0 {
		return nil
	}
	g := &GroupUsual{Read: r.out(), Lag: l.out()}
	if r != nil || s.Days > 0 {
		g.ReadP95 = &UsualOut{Days: s.Days}
		if s.Known {
			v := s.Value
			g.ReadP95.Value = &v
		}
	}
	return g
}

// usualFor is the pass the lists and headers of a view read: the last one, live only; nil at a date, and until
// the first is read. It starts the next in the background when the last has run out.
func (c *Cluster) usualFor(v *view) *usualPass {
	if !v.Live {
		return nil
	}
	return c.usualPassNow()
}

// usualForList is the pass the lists read: usualFor, unless the pass cost too much.
func (c *Cluster) usualForList(v *view) *usualPass {
	if p := c.usualFor(v); p != nil && !p.slow {
		return p
	}
	return nil
}

// usualOfFlow gives the usual of the topic and group nodes of a flow, by node id (the nodes that stand for
// several topics or groups, and the others, have none); nil when there is none.
func (c *Cluster) usualOfFlow(v *view, f diag.Flow) map[string]any {
	p := c.usualFor(v)
	if p == nil {
		return nil
	}
	out := map[string]any{}
	for _, n := range f.Topics {
		if u := p.topic(n.Name); u != nil && n.Kind == diag.NodeTopic {
			out[n.ID] = u
		}
	}
	for _, n := range f.Groups {
		if u := p.group(n.Name); u != nil && n.Kind == diag.NodeGroup {
			out[n.ID] = u
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// usualLocation is the zone of the server: the one of the hours of the day.
func (c *Cluster) usualLocation() *time.Location {
	if c.usualZone != nil {
		return c.usualZone
	}
	return time.Local
}

// usualMemo is the last pass of a cluster and the state of the one that makes the next.
type usualMemo struct {
	mu      sync.Mutex
	pass    *usualPass
	tried   time.Time // when the last pass was started
	retry   time.Duration
	running bool
	reads   int // the passes made, for the tests
	// stale and slow say that the journal has told the last pass was too old, too long: once each time.
	stale, slow bool
	// read makes a pass; nil is readUsual. The tests put theirs in its place.
	read func(ctx context.Context, at time.Time) (*usualPass, error)
}

// usualPassNow gives the last pass; none while the first is being read, or when the cluster is not open.
// It starts a pass in the background when the last is older than usualEvery (or none is there), one at a
// time: the caller never waits.
func (c *Cluster) usualPassNow() *usualPass {
	m := &c.usual
	m.mu.Lock()
	defer m.mu.Unlock()
	now := c.clk.Now()
	if m.pass != nil && now.Sub(m.pass.at) > usualMaxAge {
		if !m.stale {
			c.log.Warn("usual values: the last reading is too old to be served, the readings fail", "cluster", c.Cfg.ID, "at", m.pass.at, "max_age", usualMaxAge)
			m.stale = true
		}
		m.pass = nil
	}
	if c.coll == nil || m.running || (m.pass != nil && now.Sub(m.pass.at) < usualEvery) || (!m.tried.IsZero() && now.Sub(m.tried) < m.retry) {
		return m.pass
	}
	m.running, m.tried, m.retry = true, now, usualEvery
	replay := c.replaying() // the rules start passes during a replay as well
	if !c.background(func() {
		read := m.read
		if read == nil {
			read = c.readUsual
		}
		p, err := read(c.bgCtx, now)
		took := c.clk.Now().Sub(now)
		m.mu.Lock()
		defer m.mu.Unlock()
		m.running = false
		m.reads++
		if err != nil {
			if c.bgCtx.Err() == nil {
				c.log.Warn("usual values: the series could not be read", "cluster", c.Cfg.ID, "err", err)
			}
			m.retry = usualRetry
			return
		}
		p.slow = took > usualBound && !replay
		if p.slow && !m.slow {
			c.log.Warn("usual values: the reading took too long, the lists do not show them", "cluster", c.Cfg.ID, "took", took, "bound", usualBound)
		}
		m.pass, m.stale, m.slow = p, false, p.slow
	}) {
		m.running = false
	}
	return m.pass
}

// readUsual makes a pass: the series of 5 minutes of the 7 local days before the day of at, up to the last
// slice that is over, the three kinds read together.
func (c *Cluster) readUsual(ctx context.Context, at time.Time) (*usualPass, error) {
	loc := c.usualLocation()
	// The slice that is over: the one before the slice under way, a slice that has just closed being
	// given a minute to be written (relGrace).
	to := (at.Unix()-int64(relGrace.Seconds()))/usualSlot*usualSlot - usualSlot
	w := newUsualWindows(at.Unix(), to, loc)
	from := w.readFrom
	p := &usualPass{at: at, loc: loc}
	var wg sync.WaitGroup
	var errs [4]error
	wg.Add(4)
	go func() {
		defer wg.Done()
		p.topics, errs[0] = c.usualOfKind(ctx, collector.KindTopicEnd, true, w, from, to)
	}()
	go func() {
		defer wg.Done()
		p.lag, errs[1] = c.usualOfKind(ctx, collector.KindGroupTotal, false, w, from, to)
	}()
	go func() { defer wg.Done(); p.read, p.p95, errs[2] = c.usualOfReads(ctx, at, w, from, to, loc) }()
	go func() { defer wg.Done(); p.bytesIn, p.bytesOut, p.writes, errs[3] = c.usualOfBrokers(ctx, w, from, to) }()
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	return p, nil
}

// usualOfKind reads a kind of series, one key a series, into the hours of each key.
func (c *Cluster) usualOfKind(ctx context.Context, kind string, rate bool, w *usualWindows, from, to int64) (map[string]*usualRef, error) {
	accs := map[string]*usualWin{}
	var cur *usualWin
	var last string
	err := c.coll.EachBlock(ctx, kind, collector.StepAgg, from, to, func(key string, b series.Block) {
		if cur == nil || key != last {
			if cur = accs[key]; cur == nil {
				cur = newUsualWin(w, rate)
				cur.low = usualIsDelay(kind, "")
				accs[key] = cur
			}
			last = key
		}
		for i, v := range b.Vals {
			if t := b.Start + int64(i)*int64(b.Step); t >= from && t <= to {
				cur.Add(t, v)
			}
		}
	})
	if err != nil {
		return nil, err
	}
	out := make(map[string]*usualRef, len(accs))
	for key, a := range accs {
		if r := a.Ref(); r != nil {
			out[key] = r
		}
	}
	return out, nil
}

// usualOfReads reads what the groups read: the rate of each group|topic pair of group_commit, added up by
// group slot by slot (the rate of a group is that of its pairs together), then the hours of that sum and its
// 95th percentile. The sum of a group is 8 KB while it is read, whatever its topics.
func (c *Cluster) usualOfReads(ctx context.Context, at time.Time, w *usualWindows, from, to int64, loc *time.Location) (map[string]*usualRef, map[string]Usual, error) {
	n := int((to-from)/usualSlot) + 1
	streams := map[string]*rateStream{}
	sums := map[string][]float32{}
	var cur *rateStream
	var curSum []float32
	var last string
	err := c.coll.EachBlock(ctx, collector.KindGroupCommit, collector.StepAgg, from, to, func(key string, b series.Block) {
		if cur == nil || key != last {
			// A group ID may hold "|", a topic name cannot: the last one splits.
			i := strings.LastIndexByte(key, '|')
			if i < 0 {
				cur, curSum, last = nil, nil, ""
				return
			}
			if cur = streams[key]; cur == nil {
				cur = &rateStream{}
				streams[key] = cur
			}
			if curSum = sums[key[:i]]; curSum == nil {
				curSum = make([]float32, n)
				for j := range curSum {
					curSum[j] = float32(math.NaN())
				}
				sums[key[:i]] = curSum
			}
			last = key
		}
		for i, v := range b.Vals {
			t := b.Start + int64(i)*int64(b.Step)
			if v == series.Missing || t < from || t > to {
				continue
			}
			rate, ok, _ := cur.next(t, v)
			if !ok {
				continue
			}
			j := int((t - from) / usualSlot)
			if x := curSum[j]; x != x {
				curSum[j] = float32(rate)
			} else {
				curSum[j] = x + float32(rate)
			}
		}
	})
	if err != nil {
		return nil, nil, err
	}
	reads := make(map[string]*usualRef, len(sums))
	p95 := make(map[string]Usual, len(sums))
	today, _ := localDay(at.Unix(), loc)
	var rates []float32
	for group, sum := range sums {
		a := newUsualWin(w, false)
		rates = rates[:0]
		var seen uint8
		var curTo int64
		var inWeek bool
		for j, x := range sum {
			if x != x {
				continue
			}
			t := from + int64(j)*usualSlot
			a.AddValue(t, float64(x))
			if t >= curTo {
				d, _ := localDay(t, loc)
				inWeek, curTo = today-d >= 1 && today-d <= usualDays, hourStart(t, loc)+3600
				if inWeek {
					seen |= 1 << (today - d - 1)
				}
			}
			if inWeek {
				rates = append(rates, x)
			}
		}
		if r := a.Ref(); r != nil {
			reads[group] = r
		}
		p95[group] = p95Of(rates, seen)
	}
	return reads, p95, nil
}

// usualOfBrokers reads the bytes in and out and the time of a write of each broker that has an agent, the keys of each
// one by one (never the whole kind of the metrics of the agents, which holds a series for each metric of each
// broker). The values are kept in thousandths (MetricScale) and given as they are said. The time of a write is a
// delay: its usual is a quiet day (usualIsDelay).
func (c *Cluster) usualOfBrokers(ctx context.Context, w *usualWindows, from, to int64) (in, out map[int32]*usualRef, writes map[int32]*brokerWrite, err error) {
	in, out, writes = map[int32]*usualRef{}, map[int32]*usualRef{}, map[int32]*brokerWrite{}
	for _, a := range c.coll.Agents().Brokers {
		n, err := strconv.Atoi(a.Name)
		if err != nil {
			continue
		}
		for _, name := range []string{"bytes_in", "bytes_out", usualProduceMean} {
			key := strconv.Itoa(n) + "|" + name
			b, err := c.coll.Series(ctx, collector.KindBrokerMetric, key, collector.StepAgg, from, to)
			if err != nil {
				return nil, nil, nil, err
			}
			r, _, _ := usualOfBlock(b, w, usualIsDelay(collector.KindBrokerMetric, key), from, to)
			switch {
			case r == nil:
			case name == usualProduceMean:
				writes[int32(n)] = &brokerWrite{ref: r}
			case name == "bytes_in":
				in[int32(n)] = r
			default:
				out[int32(n)] = r
			}
		}
	}
	return in, out, writes, nil
}

// usualOfBlock is the usual of a series of a broker kept in thousandths, as a pass reads it, and the value of its slice at to when it
// has one. delay says the usual is that of a quiet day (usualIsDelay).
func usualOfBlock(b series.Block, w *usualWindows, delay bool, from, to int64) (ref *usualRef, last float64, hasLast bool) {
	win := newUsualWin(w, false)
	win.low = delay
	for i, v := range b.Vals {
		if t := b.Start + int64(i)*int64(b.Step); v != series.Missing && t >= from && t <= to {
			win.AddValue(t, float64(v)/collector.MetricScale)
			last, hasLast = float64(v)/collector.MetricScale, t == to
		}
	}
	return win.Ref(), last, hasLast
}
