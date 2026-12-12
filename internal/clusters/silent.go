package clusters

import (
	"context"
	"sync"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/series"
)

// What the problem producer_silent needs of a cluster, read as the projection of the disks is:
// the mean production of each topic over a week of the series of five minutes (topic_end), not
// read again before silentEvery, and its last write (lastwrite.go), which follows every reading
// of the offsets. The problems are made from this memory, never from the store.
const (
	silentWindow = 7 * 24 * time.Hour
	// silentEvery is how long the mean production of the topics over the week is kept before it
	// is read again: it moves slowly, half an hour of it is 0.3 % of the week at most, and
	// reading 15 days of 25,000 topics costs seconds at 100,000 partitions (notes of the track C).
	silentEvery = 30 * time.Minute
	// silentSlack is how far from the two ends of the window the data may stand and still
	// cover it: a topic with less than a week of data is not judged.
	silentSlack = 15 * time.Minute
)

// SetProducerSilent gives every cluster alerts.producer_silent: the rate above which a topic is
// usually active, and the silences. Without it the defaults of the file hold.
func (r *Registry) SetProducerSilent(p config.ProducerSilent) {
	for _, c := range r.list {
		c.silentCfg.Store(&p)
	}
}

// producerSilent is the setting of the cluster.
func (c *Cluster) producerSilent() config.ProducerSilent {
	if p := c.silentCfg.Load(); p != nil {
		return *p
	}
	return config.ProducerSilent{}
}

// rateRun follows the series of the total of a topic: its first and last point, and the sum of
// its rises. A fall (a topic created again) is no production, and a point seen again is skipped.
type rateRun struct {
	first, last, prev, sum int64
	n                      int
}

func (r *rateRun) add(t, v int64) {
	if r.n > 0 && t <= r.last {
		return
	}
	if r.n == 0 {
		r.first = t
	} else if v > r.prev {
		r.sum += v - r.prev
	}
	r.last, r.prev = t, v
	r.n++
}

// silentMemo holds what is read for the topics that may be silent. The rates are those of the
// last reading of the series; the entries are made again at each reading of the offsets or of
// the topology.
type silentMemo struct {
	mu sync.Mutex // the entries, and the order of the locks: mu, then ratesMu

	ratesMu sync.Mutex         // the rates alone, so that the warming of the memos reads them on its own
	rates   map[string]float64 // messages per minute, the topics with a week of data only
	ratesAt time.Time
	ratesOK bool

	offAt, topoAt int64
	entries       []diag.SilentTopic
	entriesOK     bool
}

// silentRates gives the rates of the topics over the week that ends at to (seconds), read again
// every silentEvery. The map is shared: read only.
func (c *Cluster) silentRates(ctx context.Context, to int64) (map[string]float64, error) {
	m := &c.silent
	m.ratesMu.Lock()
	defer m.ratesMu.Unlock()
	now := c.clk.Now()
	if m.ratesOK && now.Sub(m.ratesAt) < silentEvery && !now.Before(m.ratesAt) {
		return m.rates, nil
	}
	rates, err := c.topicRates(ctx, to)
	if err != nil {
		return nil, err
	}
	m.rates, m.ratesAt, m.ratesOK = rates, now, true
	return rates, nil
}

// topicRates gives the mean production of the topics over the week that ends at to (seconds),
// in messages per minute, for those whose data cover all of it.
func (c *Cluster) topicRates(ctx context.Context, to int64) (map[string]float64, error) {
	from := to - int64(silentWindow.Seconds())
	slack := int64(silentSlack.Seconds())
	runs := map[string]*rateRun{}
	var cur *rateRun
	var last string
	err := c.coll.EachBlock(ctx, collector.KindTopicEnd, collector.StepAgg, from, to, func(key string, b series.Block) {
		if cur == nil || key != last {
			if cur = runs[key]; cur == nil {
				cur = &rateRun{}
				runs[key] = cur
			}
			last = key
		}
		for i, v := range b.Vals {
			if t := b.Start + int64(i)*int64(b.Step); v != series.Missing && t >= from && t <= to {
				cur.add(t, v)
			}
		}
	})
	if err != nil {
		return nil, err
	}
	out := make(map[string]float64, len(runs))
	for key, r := range runs {
		if r.n >= 2 && r.first-from <= slack && to-r.last <= slack {
			out[key] = float64(r.sum) / (float64(r.last-r.first) / 60)
		}
	}
	return out, nil
}

// silentTopics gives, for the view of the latest reading, the topics usually written to with
// their last write, and the date of the reading that dated it. Nil, and no problem, when the
// detector is off, a reading is missing or a series cannot be read.
func (c *Cluster) silentTopics(ctx context.Context, v *view) ([]diag.SilentTopic, int64) {
	cfg := c.producerSilent()
	off := v.Snapshot.Offsets
	if !v.Live || !cfg.Enabled() || c.coll == nil || off == nil || v.Topology == nil {
		return nil, 0
	}
	m := &c.silent
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.entriesOK && m.offAt == off.At && m.topoAt == v.Topology.At {
		return m.entries, off.At
	}
	m.entriesOK = false
	rates, err := c.silentRates(ctx, off.At/1000)
	if err != nil {
		if ctx.Err() == nil {
			c.log.Warn("topic silence: the production of the topics could not be read", "cluster", c.Cfg.ID, "err", err)
		}
		return nil, 0
	}
	writes, err := c.topicWrites(ctx, v.Topology, off)
	if err != nil {
		if ctx.Err() == nil {
			c.log.Warn("topic silence: the last writes could not be read", "cluster", c.Cfg.ID, "err", err)
		}
		return nil, 0
	}
	var out []diag.SilentTopic
	for i := range v.Topology.Topics {
		tp := &v.Topology.Topics[i]
		rate, ok := rates[tp.Name]
		if tp.Internal || !ok || rate < cfg.Rate() {
			continue
		}
		silence := cfg.Silence(tp.Name)
		if silence <= 0 {
			continue
		}
		w := writes[tp.Name]
		out = append(out, diag.SilentTopic{Topic: tp.Name, Rate: rate, LastWrite: w.At, Open: w.Open, Silence: silence.Milliseconds()})
	}
	m.offAt, m.topoAt, m.entries, m.entriesOK = off.At, v.Topology.At, out, true
	return out, off.At
}
