package clusters

import (
	"context"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/series"
	"koncierge/internal/source"
)

const (
	// ratesKeep is how long the 24 hours of rates of a cluster are kept before the history is read again.
	ratesKeep = 5 * time.Minute
	// ratesKeepWeek is the same for the 7 days, which cost more to read and move less.
	ratesKeepWeek = time.Hour
	// ratesBucket is the width of a point of the curves of 24 hours: the same half-hours as the band.
	ratesBucket = int64(bandWindow/time.Second) / bandBuckets
)

// weekSlot is the queue of the curves of 7 days: one computation at a time for the whole fleet, so that a page of many
// clusters does not read all their weeks at once. Each request is taken once and waits its turn.
var weekSlot = make(chan struct{}, 1)

// FleetRates are the flow of a cluster over a span (24 h in half-hours, or 7 days in slots of 3 hours), in msg/s, the
// last point ending now. A point without a measure is null, never zero.
type FleetRates struct {
	// To is when the last point ends (Unix ms).
	To       int64      `json:"to"`
	Produced []*float64 `json:"produced"`
	Read     []*float64 `json:"read"`
	// The same in bytes per second, estimated from the mean size of the messages of each topic (meanSizes). A slot is null
	// where no topic of a known size moved; Partial says that some topics that moved have no known size (compacted, tiered,
	// empty, deleted): the figures are floors. Absent when no size is known.
	ProducedBytes        []*int64 `json:"produced_bytes,omitempty"`
	ReadBytes            []*int64 `json:"read_bytes,omitempty"`
	ProducedBytesPartial bool     `json:"produced_bytes_partial,omitempty"`
	ReadBytesPartial     bool     `json:"read_bytes_partial,omitempty"`
}

// Why a block has no rates: they are on their way, or they cannot be had (no history, or it could not be read).
const (
	ratesComputing   = "computing"
	ratesUnavailable = "unavailable"
)

// ratesMemo keeps the rates of a cluster for ratesKeep. running says that a refresh is under way (one at a time), wg
// that it is waited for, runs counts the refreshes started.
type ratesMemo struct {
	mu     sync.Mutex
	at     int64
	items  *FleetRates
	failed bool // the last refresh could not read the history
	// unsized is how many times in a row the rates were computed while no size of message was known: just after a start they are
	// kept for the short duration only, so that the week does not stay without its bytes for an hour (stale).
	unsized int
	// blind says that they were computed before the first full reading of the cluster: they stand until it comes (stale).
	blind   bool
	running bool
	runs    int
	wg      sync.WaitGroup
}

// SettleRates waits for the refreshes of the rates under way or queued, if any: a reader that needs them (a test, the end
// of a run) waits for them rather than reading a memory still empty.
func (c *Cluster) SettleRates() {
	c.flowRates.wg.Wait()
	c.weekRates.wg.Wait()
}

// ratesMemoOf is the memory of the curves of a span (a key of levelSpans) and how long it is kept.
func (c *Cluster) ratesMemoOf(span string) (*ratesMemo, time.Duration) {
	if span == "7d" {
		return &c.weekRates, ratesKeepWeek
	}
	return &c.flowRates, ratesKeep
}

// unsizedTries is how many times in a row rates without any size are kept for the short duration only: the sizes come with the
// first full readings, and a cluster that will never have any (compacted topics alone) must not have its week read every five minutes.
const unsizedTries = 6

// stale says that the rates in memory are to be computed again, the mutex held; full says that the cluster has been read in full.
func (m *ratesMemo) stale(now int64, keep time.Duration, full bool) bool {
	if m.unsized > 0 && m.unsized <= unsizedTries {
		keep = ratesKeep
	}
	return m.at == 0 || now-m.at >= keep.Milliseconds() || now < m.at || (m.blind && full)
}

// readInFull says that a cluster has been read with its topics and the positions of its groups, what the sizes rest on.
func readInFull(snap collector.Snapshot) bool { return snap.Topology != nil && snap.Offsets != nil }

// ratesNow is ratesFor the 24 hours.
func (c *Cluster) ratesNow() *FleetRates { return c.ratesFor("24h") }

// ratesStated is ratesFor and, when it gives nothing, which of the two it is.
func (c *Cluster) ratesStated(span string) (*FleetRates, string) {
	if rates := c.ratesFor(span); rates != nil {
		return rates, ""
	}
	if c.coll == nil || c.hist == nil {
		return nil, ratesUnavailable
	}
	m, _ := c.ratesMemoOf(span)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failed {
		return nil, ratesUnavailable
	}
	return nil, ratesComputing
}

// ratesFor is what a request gives: the last rates of the span in memory, or nil while there are none, or when they
// ended more than a slot ago. It never computes:
// a memory that is missing or too old starts one refresh in the background (never two at once) that a later request
// finds; those of 7 days queue for weekSlot.
func (c *Cluster) ratesFor(span string) *FleetRates {
	if c.coll == nil || c.hist == nil {
		return nil
	}
	now, full := c.clk.Now().UnixMilli(), readInFull(c.coll.Latest())
	m, keep := c.ratesMemoOf(span)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stale(now, keep, full) && !m.running {
		m.running = true
		m.runs++
		m.wg.Add(1)
		go func() {
			defer m.wg.Done()
			defer func() {
				recover() // a broken refresh must not take the server down; the next request tries again
				m.mu.Lock()
				m.running = false
				m.mu.Unlock()
			}()
			if span == "7d" {
				weekSlot <- struct{}{}
				defer func() { <-weekSlot }()
			}
			c.ratesOver(context.Background(), span)
		}()
	}
	slot := levelSpans[span].window / time.Duration(levelSpans[span].slots)
	if m.items != nil && now-m.items.To > slot.Milliseconds() {
		return nil
	}
	return m.items
}

// keepRates has the curves of both spans ready before anyone asks for them: the loop that keeps the memo of the home screen
// calls it (follow), and a refresh starts only when they are missing or too old (ratesFor). Without it, the first to open the
// screen after half an hour without a visit was given none.
//
// Measured on the VM (30/12, under nice): 3 to 4 s for the day, every five minutes, and 17 s for the week, every hour, at 25,000
// topics and 11,577 pairs of a group and a topic; 2 s for the weeks of the fourteen clusters of the demo together.
func (c *Cluster) keepRates() {
	c.ratesFor("24h")
	c.ratesFor("7d")
}

// rates24h is ratesOver the 24 hours.
func (c *Cluster) rates24h(ctx context.Context) *FleetRates { return c.ratesOver(ctx, "24h") }

// ratesOver gives the curves of the block over a span. The source is the 5-minute series of the history that the collection keeps
// for every topic (topic_end, a counter of the messages written) and for every group and topic (group_commit, a
// counter of the messages read): the cheapest source, a handful of reads of one series per topic or per group and
// topic, where the fine series are one per partition. The curves of the partitions would only say more than the
// slots show. Internal topics are left out of the produced, as ratesOf does for the summary, so that the last
// point agrees with it. Kept as ratesMemoOf says; nil when there is no history. It reads the history: a request goes
// through ratesFor.
func (c *Cluster) ratesOver(ctx context.Context, span string) *FleetRates {
	if c.coll == nil || c.hist == nil {
		return nil
	}
	now, snap := c.clk.Now().UnixMilli(), c.coll.Latest()
	full := readInFull(snap)
	m, keep := c.ratesMemoOf(span)
	m.mu.Lock()
	items, stale := m.items, m.stale(now, keep, full)
	m.mu.Unlock()
	if !stale {
		return items
	}
	// Without a topology (a cluster unreachable since the start), the history alone says the topics.
	var topics []source.Topic
	if snap.Topology != nil {
		topics = snap.Topology.Topics
	}
	failed := func() *FleetRates {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.failed = true
		return items // the last one stands
	}
	to := now / 1000
	var ends, commits []string
	internal := map[string]bool{}
	for _, t := range topics {
		internal[t.Name] = t.Internal
		if !t.Internal {
			ends = append(ends, t.Name)
		}
	}
	if snap.Offsets != nil {
		for g, topics := range snap.Offsets.Commits {
			for t := range topics {
				commits = append(commits, g+"|"+t)
			}
		}
	}
	out := &FleetRates{To: to * 1000}
	n := levelSpans[span].slots
	width := int64(levelSpans[span].window/time.Second) / int64(n)
	// The topics and the positions that the history holds over the period count too, even deleted since. One that the
	// cluster no longer has is internal by its name.
	past, err := c.hist.SeriesKeys(ctx, collector.KindTopicEnd, to-width*int64(n), to, collector.StepAgg)
	if err != nil {
		return failed()
	}
	for _, name := range past {
		if _, known := internal[name]; !known && !strings.HasPrefix(name, "__") {
			ends = append(ends, name)
		}
	}
	past, err = c.hist.SeriesKeys(ctx, collector.KindGroupCommit, to-width*int64(n), to, collector.StepAgg)
	if err != nil {
		return failed()
	}
	commits = append(commits, past...)
	slices.Sort(commits)
	commits = slices.Compact(commits)
	var means map[string]int64
	if full {
		means = c.topicMeans(snap.Topology, snap.Offsets)
	}
	var made, read *ratesAcc
	if made, err = c.ratesAccOver(ctx, collector.KindTopicEnd, ends, to, width, n, means, false); err == nil {
		read, err = c.ratesAccOver(ctx, collector.KindGroupCommit, commits, to, width, n, means, true)
	}
	if err != nil {
		return failed()
	}
	out.Produced, out.Read = made.points(), read.points()
	out.ProducedBytes, out.ProducedBytesPartial = made.bytesPoints()
	out.ReadBytes, out.ReadBytesPartial = read.bytesPoints()
	m.mu.Lock()
	m.at, m.items, m.failed, m.blind = now, out, false, !full
	if full && len(means) == 0 && len(ends) > 0 {
		m.unsized++
	} else {
		m.unsized = 0
	}
	m.mu.Unlock()
	return out
}

// counterRates adds up the rates of the counters of the keys into the n slots of width seconds that end at to
// (seconds), in msg/s. A rate is cut as a grid cuts it (gridCellsOver): the rise of the slot over the time its pairs
// cover, the slice in progress at the time it has lasted; a pair further apart than two steps (a hole), or that goes
// down (a reset, a deleted topic), counts for nothing. A slot that no pair fell into is null. The rate of the slot is
// the sum of those of its keys.
func (c *Cluster) counterRates(ctx context.Context, kind string, keys []string, to, width int64, n int) ([]*float64, error) {
	acc, err := c.ratesAccOver(ctx, kind, keys, to, width, n, nil, false)
	if err != nil {
		return nil, err
	}
	return acc.points(), acc.err
}

// ratesAccOver reads the counters of the keys into an accumulator (see counterRates); with means, it adds up the bytes too.
// The key of a position of a group is « group|topic »: the topic is what follows the last bar.
func (c *Cluster) ratesAccOver(ctx context.Context, kind string, keys []string, to, width int64, n int, means map[string]int64, positions bool) (*ratesAcc, error) {
	from := to - width*int64(n)
	acc := newRatesAcc(from, to, n)
	if means != nil {
		acc.mean = func(key string) (int64, bool) {
			if positions {
				key = key[strings.LastIndex(key, "|")+1:]
			}
			m, ok := means[key]
			return m, ok
		}
	}
	acc.cut = c.curveCutter(ctx, kind, collector.StepAgg, false, c.clk.Now().Unix())
	if len(keys) > 0 {
		if err := c.coll.FoldSeries(ctx, kind, keys, collector.StepAgg, from, to, acc.add); err != nil {
			return nil, err
		}
	}
	acc.closeKey()
	if acc.err != nil {
		return nil, acc.err
	}
	return acc, nil
}

// ratesAcc adds up the rates of counters read block by block, one key after the other, in time order for a key.
type ratesAcc struct {
	from, to int64
	n        int
	pts      []series.Point // the points of the key being read
	rates    []float64      // the rates of the keys read before, added up
	seen     []bool         // a key gave a rate to the slot
	last     string
	// cut turns the points of a key into the speeds that a column is made of; nil, as they are.
	cut func(string, []series.Point) ([]CurvePoint, func(int64) int64, error)
	err error
	// mean gives the mean size of a message of a key, when known; nil, no bytes are added up.
	mean   func(key string) (int64, bool)
	bytes  []float64 // the bytes per second of the keys of a known size, added up
	sized  []bool    // a key of a known size gave a rate to the slot
	missed []bool    // a key of unknown size moved in the slot
}

func newRatesAcc(from, to int64, n int) *ratesAcc {
	return &ratesAcc{from: from, to: to, n: n, rates: make([]float64, n), seen: make([]bool, n),
		bytes: make([]float64, n), sized: make([]bool, n), missed: make([]bool, n)}
}

func (a *ratesAcc) add(key string, b series.Block) {
	if key != a.last {
		a.closeKey()
		a.last, a.pts = key, a.pts[:0]
	}
	for i, v := range b.Vals {
		if v == series.Missing {
			continue
		}
		t := b.Start + int64(i)*int64(b.Step)
		if len(a.pts) > 0 && t <= a.pts[len(a.pts)-1].T { // out of order (a block waiting in memory): no duration, no rate
			continue
		}
		a.pts = append(a.pts, series.Point{T: t, V: v})
	}
}

// closeKey adds the rates of the key being read to the slots.
func (a *ratesAcc) closeKey() {
	if len(a.pts) == 0 || a.err != nil {
		a.pts = a.pts[:0]
		return
	}
	var points []CurvePoint
	var covers func(int64) int64
	if a.cut != nil {
		if points, covers, a.err = a.cut(a.last, a.pts); a.err != nil {
			return
		}
	} else {
		points, covers = curveValues(a.pts, true), speedCovers(a.pts, int64(collector.StepAgg))
	}
	// A slot is ]start, end]: the rise between two points is put in the slot of the later one.
	var m int64
	var known bool
	if a.mean != nil {
		m, known = a.mean(a.last)
	}
	for k, cell := range gridCellsOver(points, covers, a.from+1, a.to+1, a.n, foldRate) {
		if cell != nil {
			a.rates[k] += *cell
			a.seen[k] = true
			switch {
			case a.mean == nil:
			case known:
				a.bytes[k] += *cell * float64(m)
				a.sized[k] = true
			case *cell > 0:
				a.missed[k] = true
			}
		}
	}
	a.pts = a.pts[:0]
}

func (a *ratesAcc) points() []*float64 {
	a.closeKey()
	out := make([]*float64, len(a.rates))
	for k := range out {
		if a.seen[k] {
			r := a.rates[k]
			out[k] = &r
		}
	}
	return out
}

// bytesPoints gives the bytes per second of the slots, and whether some are floors. A slot whose bytes are zero, or round to it, while
// messages moved says nothing (null), not « zero » nor « at least zero »; nothing at all without a mean size.
func (a *ratesAcc) bytesPoints() ([]*int64, bool) {
	if a.mean == nil {
		return nil, false
	}
	out := make([]*int64, a.n)
	any, partial := false, false
	for k := range out {
		b := int64(math.Round(a.bytes[k]))
		if !a.sized[k] || (b == 0 && a.rates[k] > 0) {
			continue
		}
		out[k], any, partial = &b, true, partial || a.missed[k]
	}
	if !any {
		return nil, false
	}
	return out, partial
}
