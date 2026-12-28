package collector

import (
	"math"
	"slices"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"koncierge/internal/series"
	"koncierge/internal/source"
)

// paceMark is a reading of the offsets kept to measure speeds: its exact instant (ms) and the slot of the fine series
// (seconds) where its measures are kept, the slot being too coarse to measure a speed from.
type paceMark struct{ at, slot int64 }

// slotOf is the slot of the fine series that holds what is read at a date (ms).
func slotOf(at int64) int64 { return at / 1000 / int64(StepFine) * int64(StepFine) }

// noteMark adds the reading to the marks and gives a copy. There is one mark a slot, the last reading in it: the series keep that one only.
// The marks go back as far as the windows of the live tracks. When the clock went back, there is none until it has caught up: the series
// refuse what comes before the slot they had reached. The caller holds mu.
func (c *Cluster) noteMark(s *source.OffsetsSample) []paceMark {
	if n := len(c.paceWindow); n > 0 && s.At < c.paceWindow[n-1].at {
		c.paceMarks, c.paceHeld = nil, max(c.paceHeld, slotOf(c.paceWindow[n-1].at))
	}
	c.paceWindow = push(c.paceWindow, counter{at: s.At}, c.readEvery())
	c.paceMarks = slices.DeleteFunc(c.paceMarks, func(m paceMark) bool { return m.at < c.paceWindow[0].at })
	m := paceMark{at: s.At, slot: slotOf(s.At)}
	switch n := len(c.paceMarks); {
	case m.slot < c.paceHeld:
	case n > 0 && c.paceMarks[n-1].slot == m.slot:
		c.paceMarks[n-1] = m
	default:
		c.paceMarks = append(c.paceMarks, m)
	}
	return slices.Clone(c.paceMarks)
}

// paceBook holds the speed of each partition at one reading, for the topics and the pairs group-topic asked for: the
// first request of one measures it from the series in memory and keeps it until the next reading. A partition is
// measured between the two instants that counterPace gives the sum of its topic, or the sum of what the group read of
// it, so that the partitions add up to the speed of the topic, or of the pair, that Live gives.
type paceBook struct {
	c     *Cluster
	off   *source.OffsetsSample
	marks []paceMark
	// ready is closed once the series hold the reading: the book is given with the snapshot, before they do.
	ready chan struct{}
	// asked says that somebody asked for a speed of this book: the next one is then measured at once, after its
	// reading, for the first request of a whole cluster measures 100 000 partitions in about 300 ms.
	asked atomic.Bool

	mu     sync.Mutex
	topics map[string]*paceSet
	pairs  map[[2]string]*paceSet
	// reads is, by pair, what the live track of the pair held of what was read at this reading (lagTrack.marked): the
	// partitions of a pair are measured between the same points as its sum, and a slot where they moved by more than what
	// the track read (a jump that Koncierge wrote) is left out of their speed.
	readMu sync.Mutex
	reads  map[[2]string][]counter
}

// keepReads marks what a pair had read at this reading, and keeps a copy of its marks for the speeds of its partitions. The caller holds
// bufMu.
func (b *paceBook) keepReads(group, topic string, tr *lagTrack) {
	if b == nil {
		return
	}
	if len(b.marks) == 0 {
		tr.marked = nil
		return
	}
	tr.mark(b.off.At, b.marks[0].at)
	b.readMu.Lock()
	if b.reads == nil {
		b.reads = map[[2]string][]counter{}
	}
	b.reads[[2]string{group, topic}] = slices.Clone(tr.marked)
	b.readMu.Unlock()
}

func (c *Cluster) newPaceBook(s *source.OffsetsSample) *paceBook {
	return &paceBook{c: c, off: s, marks: c.noteMark(s), ready: make(chan struct{}),
		topics: map[string]*paceSet{}, pairs: map[[2]string]*paceSet{}}
}

// paceWait is the longest a request waits for the series to hold the reading: feed is a matter of milliseconds, and a
// book that was never opened (a reading whose feed did not end) must not hold a request for ever.
var paceWait = 5 * time.Second

func (b *paceBook) await() {
	select {
	case <-b.ready:
	case <-time.After(paceWait):
	}
}

// open says that the series hold the reading.
func (b *paceBook) open() { close(b.ready) }

// paceSet is the speeds of the partitions of one topic, or of a group on it, by partition number; NaN is not known.
type paceSet struct {
	once  sync.Once
	rates []float64
}

func (s *paceSet) at(p int32) (float64, bool) {
	if s == nil || p < 0 || int(p) >= len(s.rates) || math.IsNaN(s.rates[p]) {
		return 0, false
	}
	return s.rates[p], true
}

// warm measures every topic and every pair of the reading, for the requests that come before the next one.
func (b *paceBook) warm() {
	for topic := range b.off.End {
		b.topicSet(topic)
	}
	for group, topics := range b.off.Commits {
		for topic := range topics {
			b.pairSet(group, topic)
		}
	}
}

// topic gives the speeds of the partitions of a topic.
func (b *paceBook) topic(topic string) *paceSet {
	b.asked.Store(true)
	return b.topicSet(topic)
}

func (b *paceBook) topicSet(topic string) *paceSet {
	b.mu.Lock()
	s := b.topics[topic]
	if s == nil {
		s = &paceSet{}
		b.topics[topic] = s
	}
	b.mu.Unlock()
	s.once.Do(func() {
		b.await()
		s.rates = b.measure(b.off.End[topic], b.c.fineEnd, func(p int32) string { return source.PartitionKey(topic, p) }, false, nil)
	})
	return s
}

// pair gives the speeds at which a group reads the partitions of a topic.
func (b *paceBook) pair(group, topic string) *paceSet {
	b.asked.Store(true)
	return b.pairSet(group, topic)
}

func (b *paceBook) pairSet(group, topic string) *paceSet {
	k := [2]string{group, topic}
	b.mu.Lock()
	s := b.pairs[k]
	if s == nil {
		s = &paceSet{}
		b.pairs[k] = s
	}
	b.mu.Unlock()
	s.once.Do(func() {
		b.await()
		b.readMu.Lock()
		tracked := b.reads[k]
		b.readMu.Unlock()
		s.rates = b.measure(b.off.Commits[group][topic], b.c.fineCommit, func(p int32) string { return source.CommitKey(group, topic, p) }, true, tracked)
	})
	return s
}

// paceBatch is how many series are read under one hold of the lock of the buffers: the reading of the offsets is
// written between two of them.
const paceBatch = 2000

// load reads the measures that the series hold at the marks: out[j*len(ids)+i] is that of partition ids[i] at mark j,
// series.Missing if it holds none.
func (b *paceBook) load(buf *series.Buffer, key func(int32) string, ids []int32) []int64 {
	n, pn := len(b.marks), len(ids)
	out := make([]int64, n*pn)
	for i := range out {
		out[i] = series.Missing
	}
	from := b.marks[0].slot
	for lo := 0; lo < pn; lo += paceBatch {
		b.c.bufMu.RLock()
		for i := lo; i < min(lo+paceBatch, pn); i++ {
			k := key(ids[i])
			put := func(slot, v int64) {
				for j := sort.Search(n, func(j int) bool { return b.marks[j].slot >= slot }); j < n && b.marks[j].slot == slot; j++ {
					out[j*pn+i] = v
				}
			}
			start, ok := buf.EachSince(k, from, put)
			if ok && from >= start {
				continue
			}
			// The window runs over the end of the slice (the hour): what came before is in the blocks that wait for their write, or that were written a moment ago and are kept for it (Keep).
			blocks := append(buf.Kept(k), buf.Pending([]string{k})[k]...)
			for _, blk := range blocks {
				for _, m := range b.marks {
					if v, found := blk.At(m.slot); found && (!ok || m.slot < start) {
						put(m.slot, v)
					}
				}
			}
		}
		b.c.bufMu.RUnlock()
	}
	return out
}

// measure gives the speed of each partition of a topic (reads false), or of what a group reads of it (reads true): see paceBook.
// tracked, for a pair, is the points of its live track: the speed is then measured over them. Where the partitions together moved by more
// than the track in a slot, Koncierge wrote a jump there: nothing was read if the track read nothing, else what was read is not told
// from the jump, and the slot counts neither for its messages nor for its time.
func (b *paceBook) measure(parts map[int32]int64, buf *series.Buffer, key func(int32) string, reads bool, tracked []counter) []float64 {
	if len(parts) == 0 {
		return nil
	}
	ids := make([]int32, 0, len(parts))
	for p := range parts {
		if p >= 0 {
			ids = append(ids, p)
		}
	}
	slices.Sort(ids)
	if len(ids) == 0 {
		return nil
	}
	rates := make([]float64, int(ids[len(ids)-1])+1)
	for i := range rates {
		rates[i] = math.NaN()
	}
	pn, n := len(ids), len(b.marks)
	if n < 2 {
		return rates
	}
	vals := b.load(buf, key, ids)
	row := func(j int) []int64 { return vals[j*pn : (j+1)*pn] }

	// The counter of the whole, as the live tracks keep it, and the mark of each of its points.
	var points []counter
	var at []int
	var rise []int64 // tracked: what the track read in each slot
	if tracked != nil {
		at, rise = make([]int, len(tracked)), make([]int64, n)
		for k, p := range tracked {
			j := slices.IndexFunc(b.marks, func(m paceMark) bool { return m.slot == slotOf(p.at) })
			if j < 0 {
				tracked = nil
				break
			}
			at[k] = j
			if k > 0 {
				rise[j] = p.v - tracked[k-1].v
			}
		}
		if tracked != nil {
			points = tracked
		}
	}
	last := make([]int64, pn) // the last measure of each partition, carried over the marks where it has none
	for i := range last {
		last[i] = series.Missing
	}
	var cum, prevRaw int64
	for j := 0; j < n; j++ {
		if tracked != nil {
			break
		}
		var raw, sum int64
		any := false
		for i, v := range row(j) {
			if v != series.Missing {
				any = true
				raw += v
				if reads && last[i] != series.Missing && v > last[i] {
					cum += v - last[i]
				}
				last[i] = v
			}
			if last[i] != series.Missing {
				sum += last[i]
			}
		}
		switch {
		case !any:
			// Not in this reading at all: the live track is forgotten and starts again.
			points, at = points[:0], at[:0]
			continue
		case reads && len(points) > 0 && raw < prevRaw:
			// The positions went back: the live track starts again from this reading.
			points, at = points[:0], at[:0]
		}
		prevRaw = raw
		v := sum
		if reads {
			v = cum
		}
		points, at = append(points, counter{b.marks[j].at, v}), append(at, j)
	}
	pc := counterPace(points, b.c.readEvery())
	if !pc.known {
		return rates
	}
	lo, hi := -1, -1
	for k, p := range points {
		if p.at == pc.since {
			lo = at[k]
		}
		if p.at == pc.until {
			hi = at[k]
		}
	}
	if lo < 0 || hi <= lo {
		return rates
	}
	span := func(from int) float64 { return float64(b.marks[hi].at - b.marks[from].at) }

	for i := range last {
		last[i] = series.Missing
	}
	first := make([]int, pn) // the first mark where a partition has a measure
	from := make([]int, pn)  // topics: the mark its speed starts from
	for i := range first {
		first[i], from[i] = -1, -1
	}
	gain := make([]int64, pn)   // reads: what it read after lo
	blur := make([]bool, pn)    // reads: it moved in a slot left out
	out := make([]int64, n)     // reads: the time left out after lo, up to each mark
	origin := make([]int64, pn) // topics: the measure its speed starts from
	end := make([]int64, pn)    // topics: its measure at hi
	for i := range end {
		end[i] = series.Missing
	}
	for j := 0; j < n; j++ {
		counts, mixed := true, false
		if j > 0 {
			out[j] = out[j-1]
		}
		if tracked != nil {
			var moved int64
			for i, v := range row(j) {
				if v != series.Missing && last[i] != series.Missing && v > last[i] {
					moved += v - last[i]
				}
			}
			counts = moved <= rise[j]
			mixed = !counts && rise[j] > 0
			if mixed && j > lo {
				out[j] += b.marks[j].at - b.marks[j-1].at
			}
		}
		for i, v := range row(j) {
			if !reads && j == lo && v == series.Missing && last[i] != series.Missing {
				// The measure it had before carries over this mark, as it does in the sum.
				origin[i], from[i], end[i] = last[i], lo, last[i]
			}
			if v == series.Missing {
				continue
			}
			if first[i] < 0 {
				first[i] = j
			}
			if j <= hi {
				switch {
				case reads:
					if j > lo && last[i] != series.Missing && v > last[i] {
						if counts {
							gain[i] += v - last[i]
						}
						blur[i] = blur[i] || mixed
					}
				case j >= lo && (from[i] < 0 || v < last[i]):
					// From its first measure of the window, or from its last fall.
					origin[i], from[i] = v, j
				}
				end[i] = v
			}
			last[i] = v
		}
	}
	for i, p := range ids {
		if first[i] < 0 || first[i] >= hi {
			continue
		}
		switch {
		case reads:
			since := max(lo, first[i])
			known := span(since) - float64(out[hi]-out[since])
			if known <= 0 || gain[i] == 0 && blur[i] {
				continue
			}
			rates[p] = float64(gain[i]) * 1000 / known
		case from[i] >= 0 && from[i] < hi && end[i] != series.Missing:
			rates[p] = float64(end[i]-origin[i]) * 1000 / span(from[i])
		}
	}
	return rates
}
