package collector

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/series"
	"koncierge/internal/source"
)

const (
	// lagWindow is how many samples judge a lag and measure a speed: 6
	// minutes at 15 s.
	lagWindow = 24
	// lagMinSamples is the fewest samples before a lag can be called
	// growing: 2 minutes at 15 s, so that a burst does not qualify.
	lagMinSamples = 8
	// lagNoiseSeconds is the floor of a lag that grows, in seconds of reading: under it, the lag is what the group reads
	// between two commits (twice the 5 s of the default auto-commit of the clients), seen at a different moment of that
	// sawtooth from one reading to the next, and not a group that falls behind.
	lagNoiseSeconds = 10
	// lagPastWindow is how far back the lag of a date may be: past it, the
	// group had stopped reporting.
	lagPastWindow = 3600
	// lagPastPoints is how many aggregates of a date judge its lag.
	lagPastPoints = 4
	// aggCacheSize is how many dates of aggregates stay decoded: a playback
	// on a large cluster asks them again and again.
	aggCacheSize = 8
)

// counter is a value seen over time, kept to measure its speed.
type counter struct {
	at, v int64
}

// speed is the rate of a window of counters per second, 0 when unknown or
// when the counter went back (reset, topic recreated).
func speed(w []counter) float64 {
	if len(w) < 2 {
		return 0
	}
	first, last := w[0], w[len(w)-1]
	if last.at <= first.at || last.v < first.v {
		return 0
	}
	return float64(last.v-first.v) * 1000 / float64(last.at-first.at)
}

// measured says that speed of the window is a speed and not the 0 it gives when it knows nothing: two samples in time
// order, the counter not gone back.
func measured(w []counter) bool {
	return len(w) >= 2 && w[len(w)-1].at > w[0].at && w[len(w)-1].v >= w[0].v
}

// push adds a sample to a window of at most lagWindow.
func push(w []counter, c counter) []counter {
	if len(w) == lagWindow {
		copy(w, w[1:])
		w = w[:lagWindow-1]
	}
	return append(w, c)
}

// lagTrack follows a group on a topic.
type lagTrack struct {
	lags    []int64   // oldest first, at most lagWindow
	commits []counter // to measure the speed of consumption, from the last rewind of the positions
	lag     int64
	since   int64 // when it started growing, ms; 0 when it is not
	slow    bool  // the verdict "growing", with its hysteresis (see judge)
	seen    int64 // date of the last sample, ms
	behind  worstBehind
	lost    bool // a commit before the start of the log
	// endsUnknown: the end of a partition of the group was not known, so that a lag of zero is a guess.
	endsUnknown bool
	// adv are the last two captures at which the committed positions, summed, were higher than at
	// the one before: what a manual group is judged on when the stream does not tell.
	adv diag.Advances
	// watch is when the advances began to be watched (ms): the first sample, or the write of
	// Koncierge that forgot them. Nothing is known of the position before.
	watch int64
	// muted and mutedAt: Koncierge wrote positions of the group at mutedAt (ms), so the captures that
	// began before the next one, which one of them may show the write as a jump, count no advance.
	muted   bool
	mutedAt int64
	// still: the positions went back and have not moved since, so that commits holds the sample of the rewind and the
	// last one (see trackLag).
	still bool
	// unreadable is why the lag of a share group was not read at the last sample, "" when it was:
	// the lag is then unknown, and what lags and lag say is that of the last sample read.
	unreadable string
}

// topicMarks is what is remembered of the end of each partition of a topic.
type topicMarks struct {
	parts map[int32]marks
	seen  int64
}

// last gives the last end known of a partition.
func (tm *topicMarks) last(p int32) (int64, bool) {
	if tm == nil || len(tm.parts[p]) == 0 {
		return 0, false
	}
	m := tm.parts[p]
	return m[len(m)-1].end, true
}

// marksKept is how long a topic out of the readings stays remembered: a
// partial answer must not forget it, and it costs one map.
const marksKept = time.Hour

// topicTrack follows the end offset of a topic.
type topicTrack struct {
	ends []counter
	seen int64
}

// trackLag adds a sample; called once per group and topic by feed.
// began is when the capture began to read.
func (c *Cluster) trackLag(group, topic string, lag, commit, at, began int64, behind worstBehind, lost, endsUnknown bool) {
	key := group + "|" + topic
	tr := c.lags[key]
	if tr == nil {
		tr = &lagTrack{watch: at}
		c.lags[key] = tr
	}
	if len(tr.lags) == lagWindow {
		copy(tr.lags, tr.lags[1:])
		tr.lags = tr.lags[:lagWindow-1]
	}
	tr.lags = append(tr.lags, lag)
	if tr.muted {
		// This capture and the first that began after the write: one of them shows the jump.
		tr.muted = began <= tr.mutedAt
	} else if n := len(tr.commits); n > 0 && commit > tr.commits[n-1].v {
		tr.adv.Add(at)
	}
	c.noteActive(group, at, tr.adv.Last)
	if n := len(tr.commits); n > 0 && commit < tr.commits[n-1].v {
		// The positions went back (a reset, by Koncierge or not, a topic created again): the speed starts
		// again from this sample. What came before does not count, and mixed with what follows it gave
		// a speed of 0, then a speed too low until the window had slid past it.
		tr.commits, tr.still = tr.commits[:0], true
	}
	replace := false
	if n := len(tr.commits); tr.still && n > 0 {
		// The group stops after a reset (stopped when it was reset, restarted a minute later: the common case): its
		// samples that do not move would fill the window and divide the speed of the restart by their number. The
		// sample of the rewind stays, then the last of those that stand still, which says the speed is 0 while it
		// lasts; at the restart the window begins at that one.
		switch last := tr.commits[n-1]; {
		case commit == last.v && n >= 2:
			replace = true
		case commit > last.v:
			tr.commits, tr.still = tr.commits[n-1:], false
		}
	}
	if replace {
		tr.commits[len(tr.commits)-1] = counter{at, commit}
	} else {
		tr.commits = push(tr.commits, counter{at, commit})
	}
	tr.lag, tr.seen, tr.behind, tr.lost, tr.endsUnknown = lag, at, behind, lost, endsUnknown
	tr.slow = tr.judge()
	switch {
	case !tr.slow:
		tr.since = 0
	case tr.since == 0:
		tr.since = at
	}
}

// trackShare adds a sample of a share group on a topic: its lag is the one the broker counts, it
// has no commit, so no speed of consumption (the rate stays unknown). An unreadable lag adds no
// sample, and the track keeps its last window until the next lag read.
func (c *Cluster) trackShare(group, topic string, lag, at int64, unreadable string) {
	key := group + "|" + topic
	tr := c.lags[key]
	if tr == nil {
		tr = &lagTrack{watch: at}
		c.lags[key] = tr
	}
	tr.seen, tr.unreadable = at, unreadable
	if unreadable != "" {
		return
	}
	if len(tr.lags) == lagWindow {
		copy(tr.lags, tr.lags[1:])
		tr.lags = tr.lags[:lagWindow-1]
	}
	tr.lags = append(tr.lags, lag)
	tr.lag = lag
	tr.slow = tr.judge()
	switch {
	case !tr.slow:
		tr.since = 0
	case tr.since == 0:
		tr.since = at
	}
}

// feedShare adds the lag of the share groups of a sample to the tracks and to the series of the
// lag of a group by topic and in total. What is not read is a hole in the series, not a 0, and a
// group with a partition not read has no total. The behind (in seconds) is not told: the broker
// gives no position to date. The caller holds bufMu; t is the sample in seconds.
func (c *Cluster) feedShare(s *source.OffsetsSample, t int64) {
	var unread map[string]string // the groups that nothing was read of, with the cause
	for group, sl := range s.Share {
		if sl.Unreadable != "" {
			if unread == nil {
				unread = map[string]string{}
			}
			unread[group] = sl.Unreadable
			continue
		}
		var total int64
		known := true
		for topic, parts := range sl.Topics {
			var lag int64
			var cause string
			for _, p := range parts {
				switch {
				case p.Unreadable == "":
					lag += p.Lag
				case cause == "" || p.Unreadable < cause:
					cause = p.Unreadable
				}
			}
			c.trackShare(group, topic, lag, s.At, cause)
			if cause != "" {
				known = false
				continue
			}
			total += lag
			c.aggGroupLag.Add(group+"|"+topic, t, lag)
		}
		if known {
			c.aggGroupTotal.Add(group, t, total)
		}
	}
	if unread == nil {
		return
	}
	// The topics of such a group are not known, only those it had: they are not read either.
	for key, tr := range c.lags {
		group, _ := splitPair(key)
		if cause, ok := unread[group]; ok {
			tr.seen, tr.unreadable = s.At, cause
		}
	}
}

// ForgetAdvances is told that Koncierge wrote the positions of groups (a reset, an alignment, a
// deletion, a transfer, a restoration), which says nothing of whether their consumers run: it
// forgets when their positions moved forward, in the captures and in the stream, and the jump of
// the write is no advance. Two advances are to be seen again to judge a manual group.
func (c *Cluster) ForgetAdvances(groups []string) {
	now := c.clk.Now()
	at := now.UnixMilli()
	c.bufMu.Lock()
	for key, tr := range c.lags {
		if g, _ := splitPair(key); slices.Contains(groups, g) {
			tr.adv, tr.muted, tr.mutedAt, tr.watch = diag.Advances{}, true, at, at
		}
	}
	c.bufMu.Unlock()
	if s, ok := c.OffsetStream().(interface {
		ClearAdvances(group string, now time.Time)
	}); ok {
		for _, g := range groups {
			s.ClearAdvances(g, now)
		}
	}
}

// trackTopic adds a sample of the end offset of a topic.
func (c *Cluster) trackTopic(topic string, end, at int64) {
	tr := c.topics[topic]
	if tr == nil {
		tr = &topicTrack{}
		c.topics[topic] = tr
	}
	if n := len(tr.ends); n > 0 && end < tr.ends[n-1].v {
		// The end went back (the topic was deleted and created again): the rate starts again from this
		// sample, as the speed of a group does after a rewind. The old window gave 0, then a rate too low.
		tr.ends = tr.ends[:0]
	}
	tr.ends = push(tr.ends, counter{at, end})
	tr.seen = at
}

// judgeLags is the verdict "growing" of a window of lags, for a live track (lagTrack.judge) and for a date in the past
// (AggregatesAt) alike. noise is what the group reads between two commits (lagNoise): a lag or a fall under it tells nothing.
//   - A lag below the peak of the first half of the window is no longer growing, whatever it did before.
//   - It enters when every value of the second half is above every value of the first (diag.Growing), the last is the
//     highest of them (a lag that has just turned down is not growing) and it is above the noise: a lag of a few dozen
//     messages, read at another moment of the sawtooth of the commits from one reading to the next, does not enter.
//   - It holds (slow) while the second half still goes above the peak of the first: a lag that rises with the noise of the
//     commits falls back under the strict test from time to time without having stopped rising. It leaves the hold on three
//     readings in a row going down by more than the noise in all: the lag is being caught up, however high its peak was
//     (else it would take half a window for the peak to leave the second half).
func judgeLags(lags []int64, slow bool, minSamples int, noise int64) bool {
	n := len(lags)
	if n < minSamples || n < 4 {
		return false
	}
	half := n / 2
	first, second, last := slices.Max(lags[:n-half]), lags[n-half:], lags[n-1]
	if last < first {
		return false
	}
	if slow {
		caughtUp := last < lags[n-2] && lags[n-2] < lags[n-3] && lags[n-3] < lags[n-4] && lags[n-4]-last > noise
		return slices.Max(second) > first && !caughtUp
	}
	return slices.Min(second) > first && last == slices.Max(second) && last >= noise
}

// lagNoise is what a group reads in lagNoiseSeconds at its speed, in messages; 0 (no floor) when the speed is unknown or nil.
func lagNoise(rate float64, rateUnknown bool) int64 {
	if rateUnknown || rate <= 0 {
		return 0
	}
	return int64(rate * lagNoiseSeconds)
}

func (tr *lagTrack) judge() bool {
	return judgeLags(tr.lags, tr.slow, lagMinSamples, lagNoise(speed(tr.commits), len(tr.commits) < 2))
}

// dropTracks forgets what is absent from a sample. A group not read is not
// absent, and groupsIncomplete says that some may not even have been listed.
func (c *Cluster) dropTracks(s *source.OffsetsSample, groupsIncomplete bool) {
	at := s.At
	for key, tr := range c.lags {
		if tr.seen == at || groupsIncomplete {
			continue
		}
		if _, unread := s.GroupErrors[key[:strings.LastIndexByte(key, '|')]]; !unread {
			delete(c.lags, key)
		}
	}
	for key, tr := range c.topics {
		if tr.seen != at {
			delete(c.topics, key)
		}
	}
	if !groupsIncomplete {
		c.forgetActive(s.GroupErrors)
	}
	for topic, tm := range c.ends {
		if at-tm.seen > marksKept.Milliseconds() {
			delete(c.ends, topic)
		}
	}
}

// Aggregates is the position of the groups and the speed of the topics, live
// or at a date, read by the diagnosis. Lags is nil when unknown, which is
// not the same as no lag.
type Aggregates struct {
	Lags  []diag.GroupLag
	Rates map[string]float64 // msg/s produced, by topic
	// RateUnknown names the topics whose rate is not measured yet: their Rates entry is 0 for want of a second reading,
	// not because nothing is written to them. Live only; nil when every rate is measured.
	RateUnknown map[string]bool
	Ends        map[string]int64 // end offsets summed by topic
	// Manual is what the commits say of each group that assigns its partitions itself and has a
	// position (diag.CoordinationOf); live only, nil otherwise.
	Manual map[string]diag.Activity
	// Rebalancing is what is known of how each group rebalances over the last hour; live only, nil
	// otherwise (rebalance.go).
	Rebalancing map[string]diag.GroupRebalancing
	// Activity is what the commits say of every group that has a position, the manual ones too (Manual
	// is the part of it that assign their partitions themselves), with the partitions it reads that do
	// not move; live only, nil otherwise.
	Activity map[string]diag.Activity
	// ShareUnreadable is why the lag of each share group that the broker gave none of was not read, at
	// the last sample; live only, nil when there is none.
	ShareUnreadable map[string]string
	// NoPosition are the pairs group-topic followed without a position for longer than the grace; live only
	// (noposition.go).
	NoPosition []diag.NoPosition
	// CoordLost are the groups missed for two readings in a row whose partition of __consumer_offsets explains it; live only
	CoordLost []diag.CoordLost
}

// Live returns the aggregates at the last sample; nil Lags before the first.
func (c *Cluster) Live() Aggregates {
	latest := c.Latest()
	if latest.Offsets == nil {
		return Aggregates{}
	}
	stream := c.OffsetStream()
	c.bufMu.RLock()
	defer c.bufMu.RUnlock()
	a := Aggregates{Lags: make([]diag.GroupLag, 0, len(c.lags)), Rates: make(map[string]float64, len(c.topics)), Ends: make(map[string]int64, len(c.topics))}
	for key, tr := range c.lags {
		group, topic := splitPair(key)
		g := diag.GroupLag{Group: group, Topic: topic, Lag: tr.lag, Rate: speed(tr.commits), RateUnknown: len(tr.commits) < 2, Growing: tr.slow, Since: tr.since,
			Lost: tr.lost, Retention: c.retention[topic], Compacted: c.retExtra[topic].compacted, BytesToo: c.retExtra[topic].bytes}
		if tr.unreadable != "" {
			g = diag.GroupLag{Group: group, Topic: topic, RateUnknown: true, Unreadable: tr.unreadable, Retention: c.retention[topic]}
		}
		if tr.behind.known {
			g.Behind = &diag.Behind{Lo: tr.behind.lo, Hi: tr.behind.hi, Open: tr.behind.open}
		}
		a.Lags = append(a.Lags, g)
	}
	for topic, tr := range c.topics {
		a.Rates[topic] = speed(tr.ends)
		a.Ends[topic] = tr.ends[len(tr.ends)-1].v
		if !measured(tr.ends) {
			if a.RateUnknown == nil {
				a.RateUnknown = map[string]bool{}
			}
			a.RateUnknown[topic] = true
		}
	}
	sortLags(a.Lags)
	for group, sl := range latest.Offsets.Share {
		if sl.Unreadable != "" {
			if a.ShareUnreadable == nil {
				a.ShareUnreadable = map[string]string{}
			}
			a.ShareUnreadable[group] = sl.Unreadable
		}
	}
	a.Activity = c.groupsActivity(latest.Topology, latest.Offsets, stream, true)
	a.Manual = manualOf(a.Activity, latest.Topology)
	a.Rebalancing = c.rebalancing(stream)
	a.NoPosition = c.noPos.due(c.clk.Now().UnixMilli())
	a.CoordLost = c.coordLost.due()
	return a
}

// splitPair splits a group|topic key at its last '|': a group ID may hold one,
// a topic name cannot.
func splitPair(key string) (group, topic string) {
	i := strings.LastIndexByte(key, '|')
	return key[:i], key[i+1:]
}

func sortLags(lags []diag.GroupLag) {
	sort.Slice(lags, func(i, j int) bool {
		if lags[i].Group != lags[j].Group {
			return lags[i].Group < lags[j].Group
		}
		return lags[i].Topic < lags[j].Topic
	})
}

// aggCache keeps the aggregates of the last dates asked, by slice of 5 min.
type aggCache struct {
	mu    sync.Mutex
	slots map[int64]*Aggregates
	order []int64
}

func (a *aggCache) get(slot int64) *Aggregates {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.slots[slot]
}

func (a *aggCache) put(slot int64, v *Aggregates) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.slots == nil {
		a.slots = map[int64]*Aggregates{}
	}
	if _, ok := a.slots[slot]; !ok {
		a.order = append(a.order, slot)
		if len(a.order) > aggCacheSize {
			delete(a.slots, a.order[0])
			a.order = a.order[1:]
		}
	}
	a.slots[slot] = v
}

// read returns the merged points of each key of a kind, stored or still in
// buf, over the slices finished at t. A slice keeps its last value: the one
// around t may hold what happened after t, and the past must not know its
// future. A date reads the state of up to 5 minutes before it. A block that
// starts after t is not read: at a past date, the day in progress is not.
func (c *Cluster) read(ctx context.Context, kind string, buf *series.Buffer, t int64) (map[string][]series.Point, error) {
	from, to := t-lagPastWindow, series.SpanStart(t, int64(StepAgg))-1
	stored, err := c.hist.SeriesBlocks(ctx, kind, StepAgg, series.SpanStart(from, spanDay), t)
	if err != nil {
		return nil, err
	}
	byKey := map[string][]series.Block{}
	for _, b := range stored {
		d, err := series.Decode(b.Data)
		if err != nil {
			c.log.Warn("corrupt series block", "kind", kind, "key", b.Key, "start", b.Start, "err", err)
			continue
		}
		byKey[b.Key] = append(byKey[b.Key], d)
	}
	c.bufMu.RLock()
	for _, key := range buf.Keys() {
		if last, _, ok := buf.Last(key); !ok || series.SpanStart(last, spanDay) > t {
			continue
		}
		if b, ok := buf.Get(key); ok {
			byKey[key] = append(byKey[key], b)
		}
	}
	c.bufMu.RUnlock()
	out := make(map[string][]series.Point, len(byKey))
	for key, blocks := range byKey {
		if points := windowPoints(blocks, from, to); len(points) > 0 {
			out[key] = points
		}
	}
	return out, nil
}

// windowPoints gives what series.Merge(blocks...).Points(from, to) gives for
// blocks of one step on one grid, without laying out the whole span of the
// blocks: days of empty slots for each key. A later block wins a slot.
func windowPoints(blocks []series.Block, from, to int64) []series.Point {
	var out []series.Point
	for _, b := range blocks {
		for _, p := range b.Points(from, to) {
			i, found := sort.Find(len(out), func(i int) int { return cmp.Compare(p.T, out[i].T) })
			if found {
				out[i] = p
			} else {
				out = slices.Insert(out, i, p)
			}
		}
	}
	return out
}

// pointSpeed is the rate of the last two points, per second.
func pointSpeed(points []series.Point) float64 {
	if len(points) < 2 {
		return 0
	}
	a, b := points[len(points)-2], points[len(points)-1]
	if b.T <= a.T || b.V < a.V {
		return 0
	}
	return float64(b.V-a.V) / float64(b.T-a.T)
}

// AggregatesAt reads the aggregates of a date (ms), stored or still in
// memory. Lags stays nil when no aggregate exists yet.
func (c *Cluster) AggregatesAt(ctx context.Context, atMs int64) (*Aggregates, error) {
	t := atMs / 1000
	slot := t / int64(StepAgg)
	if a := c.aggs.get(slot); a != nil {
		return a, nil // only finished slices were read: it cannot change
	}
	// A screen asks a new date several times at once: one reads, the others
	// find it in the cache.
	c.aggMu.Lock()
	defer c.aggMu.Unlock()
	if a := c.aggs.get(slot); a != nil {
		return a, nil
	}
	var lags, commits, ends map[string][]series.Point
	var lagsErr, commitsErr, endsErr error
	var wg sync.WaitGroup
	wg.Go(func() { lags, lagsErr = c.read(ctx, KindGroupLag, c.aggGroupLag, t) })
	wg.Go(func() { commits, commitsErr = c.read(ctx, KindGroupCommit, c.aggGroupCommit, t) })
	wg.Go(func() { ends, endsErr = c.read(ctx, KindTopicEnd, c.aggTopicEnd, t) })
	wg.Wait()
	if err := errors.Join(lagsErr, commitsErr, endsErr); err != nil {
		return nil, err
	}
	a := &Aggregates{Rates: make(map[string]float64, len(ends)), Ends: make(map[string]int64, len(ends))}
	for topic, points := range ends {
		a.Rates[topic] = pointSpeed(points)
		a.Ends[topic] = points[len(points)-1].V
	}
	for key, points := range lags {
		points = points[max(0, len(points)-lagPastPoints):]
		values := make([]int64, len(points))
		for i, p := range points {
			values[i] = p.V
		}
		group, topic := splitPair(key)
		a.Lags = append(a.Lags, diag.GroupLag{Group: group, Topic: topic, Lag: values[len(values)-1], Rate: pointSpeed(commits[key]), RateUnknown: len(commits[key]) < 2, Growing: judgeLags(values, false, 4, lagNoise(pointSpeed(commits[key]), len(commits[key]) < 2))})
	}
	sortLags(a.Lags)
	c.aggs.put(slot, a)
	return a, nil
}
