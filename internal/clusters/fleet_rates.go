package clusters

import (
	"context"
	"sync"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/series"
)

const (
	// ratesKeep is how long the 24 hours of rates of a cluster are kept before the history is read again.
	ratesKeep = 5 * time.Minute
	// ratesBucket is the width of a point of the curves: the same half-hours as the band.
	ratesBucket = int64(bandWindow/time.Second) / bandBuckets
)

// FleetRates are the last 24 hours of the flow of a cluster, in msg/s, one point per half-hour (the last one ends
// now). A point without a measure is null, never zero.
type FleetRates struct {
	Produced []*float64 `json:"produced"`
	Read     []*float64 `json:"read"`
}

// ratesMemo keeps the rates of a cluster for ratesKeep. running says that a refresh is under way (one at a time), wg
// that it is waited for, runs counts the refreshes started.
type ratesMemo struct {
	mu      sync.Mutex
	at      int64
	items   *FleetRates
	running bool
	runs    int
	wg      sync.WaitGroup
}

// SettleRates waits for the refresh of the rates under way, if any: a reader that needs them (a test, the end of a run)
// waits for it rather than reading a memory still empty.
func (c *Cluster) SettleRates() { c.flowRates.wg.Wait() }

// ratesNow is what a request gives: the last rates in memory, or nil while there are none. It never computes: a memory
// that is missing or older than ratesKeep starts one refresh in the background (never two at once) that the next
// request finds.
func (c *Cluster) ratesNow() *FleetRates {
	if c.coll == nil || c.hist == nil {
		return nil
	}
	now := c.clk.Now().UnixMilli()
	m := &c.flowRates
	m.mu.Lock()
	defer m.mu.Unlock()
	if (m.at == 0 || now-m.at >= ratesKeep.Milliseconds() || now < m.at) && !m.running {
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
			c.rates24h(context.Background())
		}()
	}
	return m.items
}

// rates24h gives the curves of the block. The source is the 5-minute series of the history that the collection keeps
// for every topic (topic_end, a counter of the messages written) and for every group and topic (group_commit, a
// counter of the messages read): the cheapest source, a handful of reads of one series per topic or per group and
// topic, where the fine series are one per partition. The curves of the partitions would only say more than the
// half-hours show. Internal topics are left out of the produced, as ratesOf does for the summary, so that the last
// point agrees with it. Read again after ratesKeep at most; nil when there is no history. It reads the history: a request goes through ratesNow.
func (c *Cluster) rates24h(ctx context.Context) *FleetRates {
	if c.coll == nil || c.hist == nil {
		return nil
	}
	now := c.clk.Now().UnixMilli()
	c.flowRates.mu.Lock()
	at, items := c.flowRates.at, c.flowRates.items
	c.flowRates.mu.Unlock()
	if at != 0 && now-at < ratesKeep.Milliseconds() && now >= at {
		return items
	}
	snap := c.coll.Latest()
	if snap.Topology == nil {
		return items
	}
	var ends, commits []string
	for _, t := range snap.Topology.Topics {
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
	to := now / 1000
	out := &FleetRates{}
	var err error
	if out.Produced, err = c.counterRates(ctx, collector.KindTopicEnd, ends, to); err == nil {
		out.Read, err = c.counterRates(ctx, collector.KindGroupCommit, commits, to)
	}
	if err != nil {
		return items // the last one stands
	}
	c.flowRates.mu.Lock()
	c.flowRates.at, c.flowRates.items = now, out
	c.flowRates.mu.Unlock()
	return out
}

// counterRates sums the growth of the counters of the keys into the half-hours of the 24 hours that end at to
// (seconds), in msg/s. The growth between two consecutive points is put in the half-hour of the later one; a pair
// further apart than two steps (a hole), or that goes down (a reset, a deleted topic), counts for nothing. A half-hour
// that no pair fell into is null. The rate of a half-hour is the growth over the time that its pairs cover, so that a
// half-hour cut by a hole is not diluted.
func (c *Cluster) counterRates(ctx context.Context, kind string, keys []string, to int64) ([]*float64, error) {
	from := to - int64(bandWindow/time.Second)
	acc := newRatesAcc(from, to)
	if len(keys) > 0 {
		if err := c.coll.FoldSeries(ctx, kind, keys, collector.StepAgg, from, to, acc.add); err != nil {
			return nil, err
		}
	}
	return acc.points(), nil
}

// ratesAcc sums the growth of counters read block by block, one key after the other, in time order for a key.
type ratesAcc struct {
	from, to int64
	sums     []int64
	span     []int64 // the seconds that the pairs of a half-hour cover
	prev     series.Point
	last     string
}

func newRatesAcc(from, to int64) *ratesAcc {
	return &ratesAcc{from: from, to: to, sums: make([]int64, bandBuckets), span: make([]int64, bandBuckets)}
}

func (a *ratesAcc) add(key string, b series.Block) {
	if key != a.last {
		a.last, a.prev = key, series.Point{}
	}
	for i, v := range b.Vals {
		if v == series.Missing {
			continue
		}
		t := b.Start + int64(i)*int64(b.Step)
		if a.prev.T != 0 && t <= a.prev.T { // out of order (a block waiting in memory): no duration, no rate
			continue
		}
		p := a.prev
		a.prev = series.Point{T: t, V: v}
		if p.T == 0 || t <= a.from || t > a.to || t-p.T > 2*int64(b.Step) || v < p.V {
			continue
		}
		k := min(int((t-a.from-1)/ratesBucket), bandBuckets-1)
		a.sums[k] += v - p.V
		a.span[k] += t - p.T
	}
}

func (a *ratesAcc) points() []*float64 {
	sums, span := a.sums, a.span
	out := make([]*float64, bandBuckets)
	for k := range out {
		if span[k] > 0 {
			r := float64(sums[k]) / float64(span[k])
			out[k] = &r
		}
	}
	return out
}
