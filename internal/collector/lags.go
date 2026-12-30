package collector

import (
	"cmp"
	"context"
	"errors"
	"math"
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

// leastSpan is the shortest span (ms) that a speed is measured on, half the default interval of the readings. That of a collection that
// slows down grows to minutes, over which a speed is well known.
const leastSpan = 7500

// tooClose says that a sample, at last, came right after the one before it, less than half the interval of the regular readings (every,
// ms) and than leastSpan: the next one then takes its place. Each action reads the cluster again, so that readings come in series a
// second apart: they neither push the regular ones out of the window nor make a speed of what came in a fraction of a second.
func tooClose(before, last, every int64) bool {
	return last >= before && last-before < min(every/2, leastSpan)
}

// push adds a sample to a window of at most lagWindow, or puts it in the place of a last one that is too close to the one before. The
// window starts again when the clock went back.
func push(w []counter, c counter, every int64) []counter {
	if n := len(w); n > 0 && c.at < w[n-1].at {
		w = w[:0]
	} else if n > 1 && tooClose(w[n-2].at, w[n-1].at, every) {
		w[n-1] = c
		return w
	}
	if len(w) == lagWindow {
		copy(w, w[1:])
		w = w[:lagWindow-1]
	}
	return append(w, c)
}

// keepLag adds a lag to the window, as push adds a counter.
func (tr *lagTrack) keepLag(lag, at int64) {
	n := len(tr.lags)
	if n > 1 && tooClose(tr.lagAt[0], tr.lagAt[1], tr.every) {
		tr.lags[n-1], tr.lagAt[1] = lag, at
		return
	}
	if n == lagWindow {
		copy(tr.lags, tr.lags[1:])
		tr.lags = tr.lags[:lagWindow-1]
	}
	tr.lags, tr.lagAt = append(tr.lags, lag), [2]int64{tr.lagAt[1], at}
}

// mark keeps what was read at the step of a reading that trackLag has just added, and forgets what comes before the window of the reads
// or before from, the first mark of the book: the reads of a group that stands still go back as far as its rewind.
func (tr *lagTrack) mark(at, from int64) {
	from = max(from, tr.reads[0].at)
	tr.marked = slices.DeleteFunc(tr.marked, func(c counter) bool { return c.at < from || c.at > at })
	if n := len(tr.marked); n > 0 && slotOf(tr.marked[n-1].at) == slotOf(at) {
		tr.marked[n-1] = counter{at, tr.readTotal}
		return
	}
	tr.marked = append(tr.marked, counter{at, tr.readTotal})
}

// lostCount is what a sample says of the messages of a pair that the retention deleted unread.
type lostCount struct {
	some     bool // a commit before the start of the log
	messages int64
	unknown  bool // a start, or an end that is needed, was not read: messages is then a part only
	// room is the smallest of position - start of the partitions that are behind and not passed by the start of the log, in
	// messages: what the purge must still delete before it reaches the group. roomKnown says that one was found.
	room      int64
	roomKnown bool
}

// lagTrack follows a group on a topic.
type lagTrack struct {
	lagMax  int64     // the lag of the partition most behind, at the last sample
	lags    []int64   // oldest first, at most lagWindow
	lagAt   [2]int64  // the dates of the last two lags, ms
	commits []counter // the committed positions, summed, from the last rewind of the positions
	// reads mirrors commits, sample for sample: what was read, cumulated (readTotal at the sample), of which the speed of
	// consumption is measured. A first commit of a partition, a partition absent from a sample or a jump that Koncierge
	// wrote is a change of position and not a reading, so that the positions do not give the speed.
	reads     []counter
	readTotal int64
	// marked is what was read, cumulated, at the last reading of each step of the fine series (paceMark), as far back as reads and as the
	// marks of the book: the partitions are measured on the steps.
	marked []counter
	every  int64 // the interval of the readings, ms (counterPace); 0: that of the window
	// fell: a write of Koncierge took the positions back, which shows that the jump of the write is not forward.
	fell   bool
	lag    int64
	since  int64 // when it started growing, ms; 0 when it is not
	slow   bool  // the verdict "growing", with its hysteresis (see judge)
	seen   int64 // date of the last sample, ms
	behind worstBehind
	lost   lostCount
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
	// missed are the partitions that the topology lists and that no reading has given yet: what they hold when they come was not
	// written since the last reading, unlike what a partition added to the topic holds.
	missed map[int32]bool
	// skip is what the missed partitions held when they came, taken off the live count of the messages of the topic, for as long as
	// the topic lives: a count that falls (an unclean election) starts again from its fall, never from what was set aside.
	skip int64
	// quietTo is the slice (StepAgg) from which the stored count is kept again after one came: the hole says that the speed over
	// it is not known, and the count stored stays that of the ends.
	quietTo int64
}

// quietSlices is how many slices the hole above takes from the one where the partition came: the speed of a series covers no
// gap of more than two of them.
const quietSlices = 3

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
func (c *Cluster) trackLag(group, topic string, lag, lagMax, commit, read, at, began int64, behind worstBehind, lost lostCount, endsUnknown bool) {
	key := group + "|" + topic
	tr := c.lags[key]
	if tr == nil {
		tr = &lagTrack{watch: at}
		c.lags[key] = tr
	}
	tr.every = c.readEvery()
	tr.keepLag(lag, at)
	muted := tr.muted
	if muted {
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
		tr.commits, tr.reads, tr.still = tr.commits[:0], tr.reads[:0], true
		tr.fell = tr.fell || muted
	}
	if muted && !tr.fell {
		// A jump forward that Koncierge wrote (to the end, to a date) is no reading. A write that took the positions back is
		// seen as a fall, and what rises after it is read.
		read = 0
	}
	if !tr.muted {
		tr.fell = false
	}
	tr.readTotal += read
	replace := false
	if n := len(tr.commits); tr.still && n > 0 {
		// The group stops after a reset (stopped when it was reset, restarted a minute later: the common case): its
		// samples that do not move would fill the window and divide the speed of the restart by their number. The
		// sample of the rewind stays, then the last of those that stand still, which says the speed is 0 while it
		// lasts; at the restart the window begins at that one.
		switch last := tr.commits[n-1]; {
		case commit == last.v && n >= 2 && at >= last.at:
			replace = true
		case commit > last.v:
			tr.commits, tr.reads, tr.still = tr.commits[n-1:], tr.reads[n-1:], false
		}
	}
	if replace {
		tr.commits[len(tr.commits)-1] = counter{at, commit}
		tr.reads[len(tr.reads)-1] = counter{at, tr.readTotal}
	} else {
		tr.commits = push(tr.commits, counter{at, commit}, tr.every)
		tr.reads = push(tr.reads, counter{at, tr.readTotal}, tr.every)
	}
	tr.lagMax = lagMax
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
// sample, and the track keeps its last window until the next lag read; its delay is forgotten.
func (c *Cluster) trackShare(group, topic string, lag, at int64, unreadable string, behind worstBehind) {
	key := group + "|" + topic
	tr := c.lags[key]
	if tr == nil {
		tr = &lagTrack{watch: at}
		c.lags[key] = tr
	}
	tr.every = c.readEvery()
	tr.seen, tr.unreadable = at, unreadable
	if unreadable != "" {
		tr.behind = worstBehind{}
		return
	}
	tr.behind = behind
	tr.keepLag(lag, at)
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
// lag of a group by topic and in total, and of its delay (in seconds), dated at the message each lag
// counts back from the end. What is not read is a hole in the series, not a 0, and a group with a
// partition not read has no total. The caller holds bufMu; t is the sample in seconds.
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
		var late worstBehind
		known := true
		for topic, parts := range sl.Topics {
			var lag int64
			var cause string
			var w worstBehind
			tm := c.ends[topic]
			for id, p := range parts {
				switch {
				case p.Unreadable == "":
					lag += p.Lag
				case cause == "" || p.Unreadable < cause:
					cause = p.Unreadable
				}
				if pos, ok := sharePosition(s, topic, id, p); ok && tm != nil {
					if m := tm.parts[id]; len(m) > 0 {
						w.add(m.behind(pos, s.At, cmp.Or(s.Done, s.At)))
						w.addAge(m.age(pos, s.At))
					}
				}
			}
			c.trackShare(group, topic, lag, s.At, cause, w)
			if cause != "" {
				known = false
				continue
			}
			total += lag
			c.aggGroupLag.Add(group+"|"+topic, t, lag)
			if w.known {
				c.aggGroupPairBehind.AddHighest(group+"|"+topic, t, behindSeconds(w.est))
				late.add(w.lo, w.hi, w.open)
				late.addAge(w.est)
			}
		}
		if known {
			c.aggGroupTotal.Add(group, t, total)
			if late.known {
				c.aggGroupBehind.AddHighest(group, t, behindSeconds(late.est))
			}
		}
	}
	if unread == nil {
		return
	}
	// The topics of such a group are not known, only those it had: they are not read either.
	for key, tr := range c.lags {
		group, _ := splitPair(key)
		if cause, ok := unread[group]; ok {
			tr.seen, tr.unreadable, tr.behind = s.At, cause, worstBehind{}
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
	tr.ends = push(tr.ends, counter{at, end}, c.readEvery())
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
	p := counterPace(tr.reads, tr.every)
	return judgeLags(tr.lags, tr.slow, lagMinSamples, lagNoise(p.rate, !p.known || p.rough))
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
	// At is the date (ms) of the newest point that the slice read, the reading that a list at a past date shows; 0 live.
	At    int64
	Lags  []diag.GroupLag
	Rates map[string]float64 // msg/s produced, by topic
	// RateUnknown names the topics whose rate is not measured yet: their Rates entry is 0 for want of a second reading,
	// not because nothing is written to them. nil when every rate is measured.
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
		pc := counterPace(tr.reads, c.readEvery())
		g := diag.GroupLag{Group: group, Topic: topic, Lag: tr.lag, LagMax: tr.lagMax, Rate: pc.rate, RateUnknown: !pc.known, RateRough: pc.rough, Growing: tr.slow, Since: tr.since,
			TrendUnknown: !tr.slow && len(tr.lags) < lagMinSamples,
			Lost:         tr.lost.some, Retention: c.retention[topic], Compacted: c.retExtra[topic].compacted, BytesToo: c.retExtra[topic].bytes}
		if !tr.lost.unknown && tr.commits != nil {
			g.LostMessages, g.LostKnown = tr.lost.messages, true
		}
		if tr.lost.roomKnown && tr.lost.room > 0 {
			if rt, tp := c.routes[topic], c.topics[topic]; rt != nil && tp != nil {
				if tpc := counterPace(tp.ends, c.readEvery()); tpc.known && tpc.rate > 0 {
					// The purge reaches a group that reads at the pace the log grows by what the group does not read:
					// the net pace. A group that reads at least 95 % of what is written is not reached.
					switch {
					case pc.known && pc.rate >= 0.95*tpc.rate:
						g.RoomS = math.Inf(1)
					case pc.known:
						g.RoomS = float64(tr.lost.room) * float64(len(rt.leader)) / (tpc.rate - pc.rate)
					default:
						g.RoomS = float64(tr.lost.room) * float64(len(rt.leader)) / tpc.rate
					}
				}
			}
		}
		if tr.unreadable != "" {
			g = diag.GroupLag{Group: group, Topic: topic, RateUnknown: true, TrendUnknown: true, Unreadable: tr.unreadable, Retention: c.retention[topic]}
		}
		if tr.behind.known {
			g.Behind = &diag.Behind{Lo: tr.behind.lo, Hi: tr.behind.hi, Est: tr.behind.est, Open: tr.behind.open}
		}
		a.Lags = append(a.Lags, g)
	}
	for topic, tr := range c.topics {
		pc := counterPace(tr.ends, c.readEvery())
		a.Rates[topic] = pc.rate
		a.Ends[topic], _ = c.topicEnd(topic)
		if !pc.known {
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

// BehindNow is "now" of a series of the delay (KindGroupBehind, by group; KindGroupPairBehind, by group|topic), whose
// slices keep their highest measure: the last one in seconds, for each of keys that the last reading of it dates. nil
// for another kind.
func (c *Cluster) BehindNow(kind string, keys []string) map[string]int64 {
	if kind != KindGroupBehind && kind != KindGroupPairBehind {
		return nil
	}
	wanted := make(map[string]bool, len(keys))
	for _, k := range keys {
		wanted[k] = true
	}
	out := make(map[string]int64, len(keys))
	c.bufMu.RLock()
	defer c.bufMu.RUnlock()
	for key, tr := range c.lags {
		if kind == KindGroupBehind {
			key, _ = splitPair(key)
		}
		if wanted[key] && tr.behind.known {
			out[key] = max(out[key], behindSeconds(tr.behind.est))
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

// measuredPoints is measured for stored points: pointSpeed of them is a speed, and not the mean of a hole of the collection.
func measuredPoints(points []series.Point) bool {
	n := len(points)
	return n >= 2 && points[n-1].T > points[n-2].T && points[n-1].T-points[n-2].T <= 2*int64(StepAgg) && points[n-1].V >= points[n-2].V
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
	var lags, commits, ends, behinds map[string][]series.Point
	var lagsErr, commitsErr, endsErr, behindsErr error
	var wg sync.WaitGroup
	wg.Go(func() { lags, lagsErr = c.read(ctx, KindGroupLag, c.aggGroupLag, t) })
	wg.Go(func() { commits, commitsErr = c.read(ctx, KindGroupCommit, c.aggGroupCommit, t) })
	wg.Go(func() { ends, endsErr = c.read(ctx, KindTopicEnd, c.aggTopicEnd, t) })
	wg.Go(func() { behinds, behindsErr = c.read(ctx, KindGroupPairBehind, c.aggGroupPairBehind, t) })
	wg.Wait()
	if err := errors.Join(lagsErr, commitsErr, endsErr, behindsErr); err != nil {
		return nil, err
	}
	a := &Aggregates{Rates: make(map[string]float64, len(ends)), Ends: make(map[string]int64, len(ends))}
	for topic, points := range ends {
		a.At = max(a.At, points[len(points)-1].T*1000)
		a.Rates[topic] = pointSpeed(points)
		a.Ends[topic] = points[len(points)-1].V
		if !measuredPoints(points) {
			if a.RateUnknown == nil {
				a.RateUnknown = map[string]bool{}
			}
			a.RateUnknown[topic] = true
		}
	}
	for key, points := range lags {
		points = points[max(0, len(points)-lagPastPoints):]
		values := make([]int64, len(points))
		for i, p := range points {
			values[i] = p.V
		}
		group, topic := splitPair(key)
		// The delay of the slice of the lag, never of an earlier one: a slice without it does not know it.
		var behind *diag.Behind
		if b := behinds[key]; len(b) > 0 && b[len(b)-1].T == points[len(points)-1].T {
			ms := b[len(b)-1].V * 1000
			if values[len(values)-1] == 0 {
				ms = 0 // the slice keeps the highest delay: a group back up to date at its end is not late
			}
			behind = &diag.Behind{Lo: ms, Hi: ms, Est: ms}
		}
		a.Lags = append(a.Lags, diag.GroupLag{Group: group, Topic: topic, Lag: values[len(values)-1], Rate: pointSpeed(commits[key]), RateUnknown: !measuredPoints(commits[key]), Growing: judgeLags(values, false, 4, lagNoise(pointSpeed(commits[key]), !measuredPoints(commits[key]))), Behind: behind})
	}
	sortLags(a.Lags)
	c.aggs.put(slot, a)
	return a, nil
}

// topicEnd is the sum of the ends of the partitions of a topic, as last read. The caller holds bufMu.
func (c *Cluster) topicEnd(topic string) (int64, bool) {
	tr := c.topics[topic]
	if tr == nil || len(tr.ends) == 0 {
		return 0, false
	}
	end := tr.ends[len(tr.ends)-1].v
	if tm := c.ends[topic]; tm != nil {
		end += tm.skip
	}
	return end, true
}
