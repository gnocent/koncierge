package clusters

import (
	"context"
	"math"
	"slices"
	"strings"
	"sync"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/placement"
	"koncierge/internal/series"
	"koncierge/internal/source"
)

// The throughput of a partition, estimated as the cadre of the v4 asks: bytes
// per second = messages per second × the mean size of a message.
//
//   - Messages per second: the 95th percentile of the rates of the series of
//     the end of the partition kept at one point a minute, over the last 24
//     hours (the series at 15 s keeps 3 hours only); a rate is read between two
//     points in a row, a counter that goes back gives none, and one that falls
//     below half, a topic created again under its name, forgets those before.
//   - The mean size of a message: the size of a replica over the messages it
//     holds, end − start, at the last reading of the offsets; none when its
//     start was not read.
//   - Read: the produced rate times the groups with members that commit on the
//     partition. A group caught up reads what is produced; one that catches up
//     reads faster for a while, which is not counted, and a group that does not
//     commit in Kafka is not seen.
//
// Wrong on a compacted topic: its offsets go on counting the messages that
// compaction removed, so the mean size comes out too small, and the rate with
// it.
const (
	rateWindow = 24 * 3600 // seconds
	// topRates bounds the rates a series keeps for its percentile: the highest
	// 5 % of a day at one a minute is 72 of them.
	topRates = 80
	// rateKept is how long the messages per second of a cluster are kept, in
	// seconds: a day of the minute series of 100,000 partitions takes seconds
	// to read, and its 95th percentile barely moves in five minutes.
	rateKept = 300
	// purgeKept is how long the purge rates are kept, in seconds. They are means over 24 hours
	// that move slowly: half an hour of them is 2 % of the day at most, and reading a day of the
	// minute series of 100,000 partitions takes seconds (notes of the track C).
	purgeKept = 1800
	// purgeKeptShort is how long they are kept when the calculation left a topic that is not compacted
	// without a rate for want of data (a store that was empty, a new topic, a replay): the next one,
	// a minute later, gives it, and an empty column is not to last half an hour.
	purgeKeptShort = 60
)

// rateMemo is the messages per second of the partitions of a cluster, by key,
// over the day before at, its second.
type rateMemo struct {
	mu    sync.Mutex
	at    int64
	rates map[string]float64
	// means is the mean write rate of each partition over the same day (writeRates), from the same pass.
	means map[string]float64
	// meansMoving says that the means still move: a partition has a rate and no mean (fewer than two points), or no series covers
	// most of the day yet (a cluster watched for a few hours, a replay). They are then not kept as long as the purge rates.
	meansMoving bool
	// vol is the volume of the brokers made from them (volume.go), for the topology it was made with: the screen of the
	// volume polls every 10 s, and adding up 100,000 partitions at each poll is not needed. Dropped with the rates.
	vol *volumeMemo
}

// messageRates gives the messages per second of every partition over the day
// before to (seconds), read again past rateKept. The map is shared: read only.
func (c *Cluster) messageRates(ctx context.Context, to int64) (map[string]float64, error) {
	m := &c.rates
	m.mu.Lock()
	defer m.mu.Unlock()
	return c.messageRatesLocked(ctx, to)
}

func (c *Cluster) messageRatesLocked(ctx context.Context, to int64) (map[string]float64, error) {
	m := &c.rates
	if m.rates != nil && to >= m.at && to-m.at < rateKept {
		return m.rates, nil
	}
	peaks, err := c.peaks(ctx, to)
	if err != nil {
		return nil, err
	}
	rates := make(map[string]float64, len(peaks))
	means := make(map[string]float64, len(peaks))
	var span int64 // the longest time that a series covers
	for key, p := range peaks {
		rates[key] = p.value()
		if r, ok := p.mean(); ok {
			means[key] = r
		}
		span = max(span, p.t-p.first)
	}
	m.at, m.rates, m.means, m.vol = to, rates, means, nil
	m.meansMoving = len(means) < len(rates) || span < rateWindow*3/4
	return rates, nil
}

// writeRates gives the messages written per second of every partition, as a mean over the day before to
// (seconds): what its end offset rose by over the time its series covers. A partition whose end was read at
// fewer than two points of the day has none. It comes from the pass that gives the 95th percentile
// (messageRates) and is kept as long as the purge rates are (purgeKept). The map is shared: read only.
func (c *Cluster) writeRates(ctx context.Context, to int64) (map[string]float64, error) {
	m := &c.rates
	m.mu.Lock()
	defer m.mu.Unlock()
	// A mean over 24 hours moves as slowly as a purge rate: half an hour is kept (purgeKept), not the five minutes of the 95th
	// percentile, so that the effective retention does not read the day of the series again at each list that sorts by it.
	// Unless the means still move (a partition lacks its mean, the series do not cover the day yet): the next pass, past the five minutes, gives them.
	keep := int64(purgeKept)
	if m.meansMoving {
		keep = rateKept
	}
	if m.means != nil && to >= m.at && to-m.at < keep {
		return m.means, nil
	}
	if _, err := c.messageRatesLocked(ctx, to); err != nil {
		return nil, err
	}
	return m.means, nil
}

// peak follows one series of ends for the 95th percentile of its rates: its
// last point, how many rates it gave, and the highest of them, in a min-heap
// of float32, plenty for a rate and half the memory of 100,000 series.
type peak struct {
	t, v int64
	// first and sum give the mean rate: the sum of the rises of the end since the first point of the log
	// as it is now (a log that started over forgets what came before).
	first, sum int64
	seen       bool
	n          int
	top        []float32
	pos        int // in the order of first appearance, for peaks
}

// add takes the next point of the series; one no later than the last is one
// seen already, a block in memory repeating what a flush stored. An end that
// goes back gives no rate; one that falls below half of what it was is a log
// that started over, a topic deleted and created again under its name: the
// rates before are those of another topic, and are forgotten.
func (p *peak) add(t, v int64) {
	if p.seen && t <= p.t {
		return
	}
	switch {
	case p.seen && v >= p.v:
		p.n++
		p.keep(float32(float64(v-p.v) / float64(t-p.t)))
		p.sum += v - p.v
	case p.seen && v < p.v/2:
		p.n, p.top, p.sum, p.first = 0, p.top[:0], 0, t
	case !p.seen:
		p.first = t
	}
	p.t, p.v, p.seen = t, v, true
}

// mean is the messages written per second over the time the points cover: the rises of the end divided
// by that time. None before two points.
func (p *peak) mean() (float64, bool) {
	if !p.seen || p.t <= p.first {
		return 0, false
	}
	return float64(p.sum) / float64(p.t-p.first), true
}

// keep puts a rate among the highest when it is one of them.
func (p *peak) keep(rate float32) {
	h := p.top
	if len(h) < topRates {
		h = append(h, rate)
		for i := len(h) - 1; i > 0 && h[(i-1)/2] > h[i]; i = (i - 1) / 2 {
			h[(i-1)/2], h[i] = h[i], h[(i-1)/2]
		}
		p.top = h
		return
	}
	if rate <= h[0] {
		return
	}
	h[0] = rate
	for i := 0; ; {
		low := i
		for _, k := range []int{2*i + 1, 2*i + 2} {
			if k < len(h) && h[k] < h[low] {
				low = k
			}
		}
		if low == i {
			return
		}
		h[i], h[low] = h[low], h[i]
		i = low
	}
}

// value is the 95th percentile of the rates, by rank: the lowest rate that at
// least 95 % of them do not exceed; 0 without any rate.
func (p *peak) value() float64 {
	if p.n == 0 {
		return 0
	}
	rank := (19*p.n + 19) / 20 // ⌈0.95 n⌉, from the lowest
	sorted := slices.Sorted(slices.Values(p.top))
	return float64(sorted[max(0, len(sorted)-(p.n-rank+1))])
}

// peakSet gathers the peaks of the keys from their blocks. The keys come back in the same order in
// each slice, so it keeps the peaks in the order of their first appearance and follows them with
// a cursor, which spares a search in a map of 100,000 keys for each block; the map is the
// fallback, whatever the order of the blocks: the peaks do not depend on it, as far as the blocks
// of a key are in time order.
type peakSet struct {
	byKey map[string]*peak
	order []peakAt
	cur   int // the next in order, in the slice that starts at start
	start int64
	p     *peak // the peak of the last block, of the key last
	last  string
}

type peakAt struct {
	key string
	p   *peak
}

func newPeakSet() *peakSet { return &peakSet{byKey: map[string]*peak{}} }

// take adds the points of a block that fall in [from, to] to the peak of its key.
func (s *peakSet) take(key string, b series.Block, from, to int64) {
	if b.Start != s.start {
		s.cur, s.start = 0, b.Start
	}
	switch {
	case s.p != nil && key == s.last: // the blocks of a key one after the other
	case s.cur < len(s.order) && s.order[s.cur].key == key:
		s.p, s.last = s.order[s.cur].p, key
		s.cur++
	default:
		if s.p = s.byKey[key]; s.p == nil {
			s.p = &peak{pos: len(s.order)}
			s.byKey[key] = s.p
			s.order = append(s.order, peakAt{key, s.p})
		}
		s.last, s.cur = key, s.p.pos+1
	}
	for i, v := range b.Vals {
		if t := b.Start + int64(i)*int64(b.Step); v != series.Missing && t >= from && t <= to {
			s.p.add(t, v)
		}
	}
}

// peaks reads the 95th percentile of the produced rate of every partition, in
// messages per second, over the window that ends at to (seconds), by the key
// of the partition.
func (c *Cluster) peaks(ctx context.Context, to int64) (map[string]*peak, error) {
	set := newPeakSet()
	from := to - rateWindow
	err := c.coll.EachBlock(ctx, collector.KindEnd, collector.StepCoarse, from, to, func(key string, b series.Block) {
		set.take(key, b, from, to)
	})
	return set.byKey, err
}

// estimate gives the partitions of pc their produced and read rates from their
// messages per second, the size of their replicas and the last reading of the
// offsets. It counts the compacted topics given a rate.
func estimate(topo *source.Topology, off *source.OffsetsSample, rates map[string]float64, pc *placement.Cluster) (compacted int) {
	return estimateWith(topo, off, rates, pc, nil)
}

// estimateWith is estimate where a manual group that its commits say runs counts as a reader.
func estimateWith(topo *source.Topology, off *source.OffsetsSample, rates map[string]float64, pc *placement.Cluster, manual map[string]diag.Activity) (compacted int) {
	active := map[string]bool{}
	for i := range topo.Groups {
		active[topo.Groups[i].Name] = diag.GroupReads(&topo.Groups[i], manual)
	}
	readers := map[source.PartitionRef]int64{}
	for group, topics := range off.Commits {
		if !active[group] {
			continue
		}
		for topic, parts := range topics {
			for id := range parts {
				readers[source.PartitionRef{Topic: topic, Partition: id}]++
			}
		}
	}
	compacts := map[string]bool{}
	for i := range topo.Topics {
		compacts[topo.Topics[i].Name] = strings.Contains(topo.Topics[i].Config["cleanup.policy"], "compact")
	}
	counted := map[string]bool{}
	for i := range pc.Partitions {
		p := &pc.Partitions[i]
		msgs := rates[source.PartitionKey(p.Topic, p.ID)]
		// A start not read, the request failed, would count every message
		// since the first as held: no mean size.
		start, ok := off.Start[p.Topic][p.ID]
		held := off.End[p.Topic][p.ID] - start
		if msgs <= 0 || !ok || held <= 0 || p.Size <= 0 {
			continue
		}
		p.Produced = int64(msgs * float64(p.Size) / float64(held))
		p.Read = p.Produced * readers[source.PartitionRef{Topic: p.Topic, Partition: p.ID}]
		if p.Produced > 0 && compacts[p.Topic] && !counted[p.Topic] {
			counted[p.Topic] = true
			compacted++
		}
	}
	return compacted
}

// throughput fills the produced and read rates of the partitions of pc, over
// the 24 hours before the last reading of the offsets. It says how many
// compacted topics have a rate, which is wrong, and whether any rate is known.
func (c *Cluster) throughput(ctx context.Context, topo *source.Topology, pc *placement.Cluster) (compacted int, known bool, err error) {
	off := c.coll.Latest().Offsets
	if off == nil {
		return 0, false, nil
	}
	rates, err := c.messageRates(ctx, off.At/1000)
	if err != nil {
		return 0, false, err
	}
	compacted = estimateWith(topo, off, rates, pc, c.coll.ManualActivity())
	known = slices.ContainsFunc(pc.Partitions, func(p placement.Partition) bool { return p.Produced > 0 })
	return compacted, known, nil
}

// What retention purges of a topic, in messages per second: the rises of the
// start offsets of its partitions, from the series of the starts one point a
// minute kept, over the last 24 hours, or over what the data cover of them. A
// compacted topic is not purged by age and is left out by the caller.
const purgeWindow = 24 * 3600 // seconds

// purgeRun follows one series of starts: the sum of its rises over the time it
// covers. A fall (a log that started over) gives no rise.
type purgeRun struct {
	first, last, prev, sum int64
	n                      int
}

// add takes the next point; one no later than the last is one seen already.
func (p *purgeRun) add(t, v int64) {
	if p.n > 0 && t <= p.last {
		return
	}
	if p.n == 0 {
		p.first = t
	} else if v > p.prev {
		p.sum += v - p.prev
	}
	p.last, p.prev = t, v
	p.n++
}

// rate is the messages purged per second; none before two points.
func (p *purgeRun) rate() (float64, bool) {
	if p.n < 2 {
		return 0, false
	}
	return float64(p.sum) / float64(p.last-p.first), true
}

// purgeMemo is the purge rate of the partitions of a cluster that have one, by
// key, over the day before at; read again past keep seconds (purgeKept, or purgeKeptShort when a
// topic that is not compacted had none for want of data).
type purgeMemo struct {
	mu   sync.Mutex
	at   int64
	keep int64
	// short counts the calculations in a row that left a topic without a rate: each one doubles
	// the next wait from purgeKeptShort, up to purgeKept, so that a topic whose starts stay
	// unreadable does not make the day of series be read again every minute.
	short int
	rates map[string]float64
	// byTopic is the sum of those of the partitions of each topic, made for the topology topo
	// and dropped with the rates: 100,000 keys are not to be spelled again at each call.
	byTopic map[string]float64
	topo    *source.Topology
}

// purgeRates gives the messages purged per second of every partition whose
// start was read twice or more over the day before to (seconds). The map is
// shared: read only.
func (c *Cluster) purgeRates(ctx context.Context, topo *source.Topology, to int64) (map[string]float64, error) {
	m := &c.purges
	m.mu.Lock()
	defer m.mu.Unlock()
	return c.purgeRatesLocked(ctx, topo, to)
}

// topicPurges gives the messages purged per second of each topic of the topology that has a rate
// (all its partitions have one) and is not compacted, over the day before to (seconds). The map is
// shared: read only.
func (c *Cluster) topicPurges(ctx context.Context, topo *source.Topology, to int64) (map[string]float64, error) {
	m := &c.purges
	m.mu.Lock()
	defer m.mu.Unlock()
	rates, err := c.purgeRatesLocked(ctx, topo, to)
	if err != nil {
		return nil, err
	}
	if m.byTopic != nil && m.topo == topo {
		return m.byTopic, nil
	}
	out := make(map[string]float64, len(topo.Topics))
	for i := range topo.Topics {
		tp := &topo.Topics[i]
		if r, ok := purgeRateOf(tp, rates); ok && !hasCompaction(tp) {
			out[tp.Name] = r
		}
	}
	// A topic that appeared since the calculation has no rate in it: read again soon.
	if lacksPurge(topo, rates) {
		m.keep = min(m.keep, m.shortKeep())
	}
	m.byTopic, m.topo = out, topo
	return out, nil
}

// lacksPurge says that a topic of the topology that is not compacted has no purge rate.
func lacksPurge(topo *source.Topology, rates map[string]float64) bool {
	if topo == nil {
		return false
	}
	for i := range topo.Topics {
		tp := &topo.Topics[i]
		if _, ok := purgeRateOf(tp, rates); !ok && !hasCompaction(tp) {
			return true
		}
	}
	return false
}

func (c *Cluster) purgeRatesLocked(ctx context.Context, topo *source.Topology, to int64) (map[string]float64, error) {
	m := &c.purges
	if m.rates != nil && (to < m.at || to-m.at < m.keep) { // a reading older than the held one is served with it
		return m.rates, nil
	}
	from := to - purgeWindow
	runs := map[string]*purgeRun{}
	var cur *purgeRun
	var last string
	err := c.coll.EachBlock(ctx, collector.KindStart, collector.StepCoarse, from, to, func(key string, b series.Block) {
		if cur == nil || key != last {
			if cur = runs[key]; cur == nil {
				cur = &purgeRun{}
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
	rates := make(map[string]float64, len(runs))
	for key, p := range runs {
		if r, ok := p.rate(); ok {
			rates[key] = r
		}
	}
	m.at, m.rates, m.byTopic, m.topo = to, rates, nil, nil
	m.keep = purgeKept
	if lacksPurge(topo, rates) {
		m.keep = m.shortKeep()
		m.short = min(m.short+1, 8)
	} else {
		m.short = 0
	}
	return rates, nil
}

// shortKeep is the wait after a calculation that left a topic without a rate: purgeKeptShort,
// doubled at each such calculation in a row, up to purgeKept.
func (m *purgeMemo) shortKeep() int64 {
	return min(int64(purgeKept), int64(purgeKeptShort)<<m.short)
}

// purgeRateOf adds up the purge rates of the partitions of a topic; none when
// one of them has no rate, the sum would be a part of the purge.
func purgeRateOf(tp *source.Topic, rates map[string]float64) (float64, bool) {
	var sum float64
	for _, p := range tp.Partitions {
		r, ok := rates[source.PartitionKey(tp.Name, p.ID)]
		if !ok {
			return 0, false
		}
		sum += r
	}
	return sum, len(tp.Partitions) > 0
}

// hasCompaction says that compaction is among the cleanup policies of a topic: its offsets go on counting the
// messages that compaction removed, whether it also deletes by age (compact,delete) or not.
func hasCompaction(tp *source.Topic) bool {
	return strings.Contains(tp.Config["cleanup.policy"], "compact")
}

// isCompacted says that a topic is compacted and nothing more (cleanup.policy compact): nothing is deleted by age or by
// size, the start of its log does not follow a retention. A topic that also deletes (compact,delete) is purged by age
// like any other.
func isCompacted(tp *source.Topic) bool {
	var compact, del bool
	for _, p := range strings.Split(tp.Config["cleanup.policy"], ",") {
		switch strings.TrimSpace(p) {
		case "compact":
			compact = true
		case "delete":
			del = true
		}
	}
	return compact && !del
}

// replicaSizes gives the size of the biggest replica of each partition of the topics in only (all of them when only is
// nil).
func replicaSizes(topo *source.Topology, only map[string]bool) map[source.PartitionRef]int64 {
	sizes := make(map[source.PartitionRef]int64, len(topo.ReplicaSizes))
	for _, s := range topo.ReplicaSizes {
		if only != nil && !only[s.Topic] {
			continue
		}
		ref := source.PartitionRef{Topic: s.Topic, Partition: s.Partition}
		sizes[ref] = max(sizes[ref], s.Size)
	}
	return sizes
}

// bytesRate is the bytes per second of a topic that produces rate msg/s of messages of mean bytes; none when the
// rate is unknown.
func bytesRate(rate *float64, mean int64) *float64 {
	if rate == nil {
		return nil
	}
	b := *rate * float64(mean)
	return &b
}

// meanSizeOf gives the mean size of a message of a topic, in bytes: what the biggest replica of a partition holds over
// the messages its log holds (end − start, at the last reading of the offsets), added up over the partitions. A
// partition without its end or its start read, or empty, is left out of the sum; false when none is left.
func meanSizeOf(tp *source.Topic, sizes map[source.PartitionRef]int64, off *source.OffsetsSample) (int64, bool) {
	var bytes, held int64
	for _, p := range tp.Partitions {
		end, okEnd := off.End[tp.Name][p.ID]
		start, okStart := off.Start[tp.Name][p.ID]
		size := sizes[source.PartitionRef{Topic: tp.Name, Partition: p.ID}]
		if !okEnd || !okStart || end-start <= 0 || size <= 0 {
			continue
		}
		bytes, held = bytes+size, held+end-start
	}
	if held <= 0 {
		return 0, false
	}
	return int64(math.Round(float64(bytes) / float64(held))), true
}

// meanSizes gives the mean size of a message of each topic (meanSizeOf); a topic with none is left out, so is a
// topic with compaction, whose offsets go on counting the messages that compaction removed.
func meanSizes(topo *source.Topology, off *source.OffsetsSample) map[string]int64 {
	sizes := replicaSizes(topo, nil)
	out := map[string]int64{}
	for i := range topo.Topics {
		tp := &topo.Topics[i]
		if hasCompaction(tp) {
			continue
		}
		if m, ok := meanSizeOf(tp, sizes, off); ok {
			out[tp.Name] = m
		}
	}
	return out
}
