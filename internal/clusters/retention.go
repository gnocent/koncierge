package clusters

import (
	"cmp"
	"context"
	"maps"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"

	"koncierge/internal/api"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/series"
	"koncierge/internal/source"
)

// The corridor of retention of a group: for each partition it commits, the start of the log (what the
// retention purges), its end and the position of the group over the day, read from the series that the
// collection already keeps (start, end and commit, one point a minute), and where the two first lines
// meet: the day the retention catches the reading of the group, and the messages that go unread.
const (
	retentionSpan    = 24 * 3600 // the window of the series and of the trends, seconds
	retentionStep    = 300       // a step of the series given, seconds
	retentionBins    = retentionSpan / retentionStep
	retentionHorizon = 6 * 3600 // how far a catch is projected, seconds
	retentionDanger  = 3600     // a catch within the hour is a danger, further a risk, seconds
	retentionHistory = 2 * 3600 // less data than that and nothing is projected, seconds
	retentionRows    = 12       // partitions given unless all=1
	// retentionAllMax bounds what all=1 gives: a partition is 3 series of 288 values, and a group of a thousand partitions would weigh megabytes;
	// `total` says how many there are, the ones given are the most threatened.
	retentionAllMax = 240
	// retentionBareMax is the same without the series (series=0): a partition is then a line of figures.
	retentionBareMax = 10_000
	// retentionNamed is how many partitions already caught the summary names.
	retentionNamed = 12
	// retentionKept is how long the outlook of a group is kept for the problem retention_risk, seconds:
	// a trend of 24 hours moves little in five minutes, and the alerts ask at every cycle.
	retentionKept = 300
	// retentionItems bounds the groups of the problem that are given a deadline (the most behind).
	retentionItems = 10
	// retentionProjected bounds the groups of unknown age that the corridor is read for, to tell the problem
	// retention_risk (the most behind first); under the size of the memo (200), with the retentionItems of the problem.
	retentionProjected = 50
	// retentionSteps is how many times the start has to climb in the window for the segments to be frequent: the
	// line of the start then follows the purge. Kafka purges whole segments, one at a time: with segments of a week the
	// start stays flat for days, then jumps, and no line through it says when the next jump will be.
	retentionSteps = 3
	// retentionTolerance is the share of a pace under which a gap with another is the noise of the lines: two paces
	// that differ by less than that are the same, and do not meet in a day however far ahead the group is.
	retentionTolerance = 0.05
	// What Kafka does with a segment when a topic says nothing: segment.ms (7 days) and segment.bytes (1 GiB).
	retentionSegmentMs    = 7 * 24 * 3600 * 1000
	retentionSegmentBytes = 1 << 30
	// retentionRecent is the steps of the last hour, which the position is also judged on.
	retentionRecent = 3600 / retentionStep
	// retentionEtaMax is how far a date is projected beyond the horizon, seconds: past a year the lines are as
	// good as parallel, and a date that far means nothing.
	retentionEtaMax = 365 * 24 * 3600
)

// Why a partition has no projection (retentionPartition.NoProjection).
const (
	noProjCompacted = "compacted"     // a compacted topic: nothing is purged by age
	noProjHistory   = "short_history" // less than two hours of data, or none of one of the lines
	noProjPast      = "past"          // a view at a date: what happens next is not told
	// noProjSegments: the start does not climb often enough for a line, and the age of the message at the position
	// cannot be projected either (a retention by size, or unknown, or the marks do not say how old the message is).
	noProjSegments = "segments"
)

// How the dates of a partition were projected (retentionPartition.Method).
const (
	methodSteps = "steps" // the line of the start meets the line of the position
	methodAge   = "age"   // the age of the message at the position reaches retention.ms
)

func registerRetention(s *api.Server, h *handlers) {
	s.Handle("GET /api/v1/clusters/{id}/groups/{name}/retention", api.Reader, h.groupRetention)
}

// retentionPartition is one partition of the corridor.
type retentionPartition struct {
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
	// Start, End and Commit are the offsets at the end of each step of the window, -1 where none was read; left out with series=0.
	Start  []int64 `json:"start,omitempty"`
	End    []int64 `json:"end,omitempty"`
	Commit []int64 `json:"commit,omitempty"`
	// PurgeRate and ReadRate are the trends of the day of the start and of the position, in messages an hour; absent
	// when nothing is projected (NoProjection). With Method age the start says nothing (it climbs by segments): PurgeRate
	// is absent, WriteRate, the trend of the end, is given.
	PurgeRate *float64 `json:"purge_rate,omitempty"`
	ReadRate  *float64 `json:"read_rate,omitempty"`
	WriteRate *float64 `json:"write_rate,omitempty"`
	// Method is how the dates were projected: steps (the start climbs often, the lines of the start and of the position
	// meet) or age (the segments are far apart: the age of the message at the position reaches retention.ms). Absent
	// when nothing is projected.
	Method string `json:"method,omitempty"`
	// Zone: overrun (the start is past the position), danger (the catch is projected within the hour) or
	// risk (within 6 hours); absent otherwise.
	Zone string `json:"zone,omitempty"`
	// OverrunAt is the date of the catch, Unix ms: the estimated one for an overrun (the first step in
	// which the start was past the position, OverrunOpen when it already was at the start of the window,
	// so that the date is the oldest known), the projected one for danger and risk.
	OverrunAt   int64 `json:"overrun_at,omitempty"`
	OverrunOpen bool  `json:"overrun_open,omitempty"`
	// Eta is the date at which the retention catches the group, Unix ms, whenever it does after the date of the
	// reading, past the horizon as well (the zone only covers the horizon): the date at which the two trends meet (steps)
	// or at which the message at the position reaches retention.ms, the earliest it can be purged (age; absent when
	// the age of the message is only known from below). The same date as OverrunAt for danger and risk. Past the date of
	// the view, nothing has said that it came: no zone, the page waits for the next reading.
	Eta int64 `json:"eta,omitempty"`
	// EtaLate is, with Method age, the latest date: the segment of the message closes up to a segment later than the
	// retention says, and is purged whole.
	EtaLate int64 `json:"eta_late,omitempty"`
	// Lost is the messages the retention took before the group read them: start - position, at the last step; for
	// a catch the group has recovered from (OverrunSeenAt), at the last step where it was caught.
	Lost int64 `json:"lost,omitempty"`
	// OverrunSeenAt is the date, Unix ms, of the last reading in the window where the start was past the position, when
	// it no longer is at the last step: the group started again (earliest) after losing messages, which is a fact that
	// the last step does not show.
	OverrunSeenAt int64 `json:"overrun_seen_at,omitempty"`
	// NoOverrun says that no catch is to be expected: the group reads at least as fast as the retention
	// purges, or has nothing left to read.
	NoOverrun bool `json:"no_overrun,omitempty"`
	// NoProjection says why nothing is projected, and HistoryMs how much data there is when it is short.
	NoProjection string `json:"no_projection,omitempty"`
	HistoryMs    *int64 `json:"history_ms,omitempty"`

	// trend is the slope of the lag of the partition over the window, by diag.PartitionTrend (the rule of the crossing); trended says
	// that it could be read (an end and a position over two hours or more), so that "none" is not mistaken for "not measured".
	trend   string
	trended bool
	// margin is the share of the log that stands between the position and the start, the sort of the
	// partitions that are not threatened.
	margin float64
	// when is, by step, the date of the reading of the start and of the position that the step holds (the older
	// of the two, seconds), 0 where one is missing: the step ends later than its last reading, up to a minute
	// for the one in progress, and the dates of the catch count from the reading.
	when []int64
}

// retentionTopic is what the retention of a topic of the group is.
type retentionTopic struct {
	Topic      string `json:"topic"`
	Partitions int    `json:"partitions"`
	// RetentionMs is retention.ms in force, -1 for no limit, absent when unread; SegmentMs the segment.ms
	// set on the topic, absent when it is the default of the broker.
	RetentionMs int64 `json:"retention_ms,omitempty"`
	SegmentMs   int64 `json:"segment_ms,omitempty"`
	Compacted   bool  `json:"compacted,omitempty"`
}

// retentionZones counts the partitions by zone.
type retentionZones struct {
	Overrun int `json:"overrun"`
	Danger  int `json:"danger"`
	Risk    int `json:"risk"`
}

// retentionSummary sums up all the partitions of the group, not only those given.
type retentionSummary struct {
	Zones retentionZones `json:"zones"`
	// Lost is the messages lost on the partitions that are overrun.
	Lost int64 `json:"lost,omitempty"`
	// Resumed counts the partitions that were overrun in the window and no longer are (the group started again), and
	// ResumedLost the messages they lost.
	Resumed     int   `json:"resumed,omitempty"`
	ResumedLost int64 `json:"resumed_lost,omitempty"`
	// Next is the nearest projected catch (danger or risk), absent without one.
	Next *diag.Deadline `json:"next,omitempty"`
	// Overrun names the partitions the retention has caught, the most messages lost first, at most retentionNamed of them, whatever the
	// number of partitions given: the count above says how many there are.
	Overrun []retentionRef `json:"overrun_parts,omitempty"`
	// Rising counts the partitions whose lag rises over the 24 hours of the window, whatever the number of partitions given; absent
	// when none could be measured (a view at a date, or less than two hours of series), 0 when measured and none rises.
	Rising *int `json:"rising,omitempty"`
}

// retentionRef is a partition of a topic.
type retentionRef struct {
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
}

// retentionResult is the corridor of a group, the partitions in the order of their threat.
type retentionResult struct {
	Items   []retentionPartition
	Topics  []retentionTopic
	Summary retentionSummary
}

// retentionSeries holds the offsets of a series by step of the window: the last one read in each.
type retentionSeries struct {
	vals []int64
	at   []int64 // the date of the reading that vals holds, by step, seconds
	last int64   // the date of the last reading taken, seconds
}

func newRetentionSeries() *retentionSeries {
	s := &retentionSeries{vals: make([]int64, retentionBins), at: make([]int64, retentionBins)}
	for i := range s.vals {
		s.vals[i] = noReading
	}
	return s
}

// add takes a reading in the step that ends at or after it. Those in (from, to] only, in time order: a
// reading already taken (the block in progress repeats those stored) is skipped.
func (s *retentionSeries) add(t, v, from, to int64) {
	if t <= from || t > to || t <= s.last {
		return
	}
	i := (t - from - 1) / retentionStep
	s.vals[i], s.at[i] = v, t
	s.last = t
}

// retentionPart is a partition being read.
type retentionPart struct {
	topic              string
	id                 int32
	start, end, commit *retentionSeries
}

// groupRetention gives the corridor of retention of a group: where the retention stands against its position
// on each partition it commits, the day before the view (live, or a date) and, live, where it leads.
func (h *handlers) groupRetention(w http.ResponseWriter, r *http.Request) {
	c, ok := h.cluster(w, r)
	if !ok {
		return
	}
	v, ok := h.resolve(w, r, c)
	if !ok {
		return
	}
	g := v.Topology.Group(r.PathValue("name"))
	if g == nil {
		h.s.Fail(w, r, api.NotFound("unknown group"))
		return
	}
	to := v.At / 1000
	// partition keeps one partition of the topic, whatever its rank: its series alone are read.
	var one []source.PartitionRef
	if q := r.URL.Query(); q.Has("partition") {
		id, err := strconv.ParseInt(q.Get("partition"), 10, 32)
		if err != nil || q.Get("topic") == "" {
			h.s.Fail(w, r, api.BadRequest("partition is an integer and comes with a topic"))
			return
		}
		one = []source.PartitionRef{{Topic: q.Get("topic"), Partition: int32(id)}}
	}
	res, err := c.retentionOf(r.Context(), v.Topology, g.Name, to, !v.Live, one...)
	if err != nil {
		h.s.Fail(w, r, err)
		return
	}
	if one != nil && len(res.Items) == 0 {
		h.s.Fail(w, r, api.NotFound("unknown partition of the group"))
		return
	}
	// topic keeps one topic: its partitions, its line of topics and its own summary (the crossing of a group and a topic).
	if only := r.URL.Query().Get("topic"); only != "" {
		res.Items = slices.DeleteFunc(slices.Clone(res.Items), func(p retentionPartition) bool { return p.Topic != only })
		res.Topics = slices.DeleteFunc(slices.Clone(res.Topics), func(x retentionTopic) bool { return x.Topic != only })
		res.Summary = summarizeRetention(res.Items)
	}
	items := res.Items
	limit, bare := retentionRows, r.URL.Query().Get("series") == "0"
	if r.URL.Query().Get("all") == "1" {
		limit = retentionAllMax
		if bare {
			limit = retentionBareMax
		}
	}
	if len(items) > limit {
		items = items[:limit]
	}
	if bare {
		// The items are those of the memo: only their copy loses its series.
		items = slices.Clone(items)
		for i := range items {
			items[i].Start, items[i].End, items[i].Commit = nil, nil, nil
		}
	}
	api.WriteJSON(w, http.StatusOK, struct {
		At   int64 `json:"at"`
		Live bool  `json:"live"`
		From int64 `json:"from"`
		To   int64 `json:"to"`
		// Step is the step of the series, seconds; Horizon how far a catch is projected, seconds.
		Step    int64                `json:"step"`
		Horizon int64                `json:"horizon"`
		Group   string               `json:"group"`
		Total   int                  `json:"total"`
		Items   []retentionPartition `json:"items"`
		Topics  []retentionTopic     `json:"topics"`
		Summary retentionSummary     `json:"summary"`
	}{v.At, v.Live, (to - retentionSpan) * 1000, to * 1000, retentionStep, retentionHorizon, g.Name, len(res.Items), items, res.Topics, res.Summary})
}

// retentionBasis is what the configuration of a topic and the collection say of its partitions that the series do not.
type retentionBasis struct {
	compacted bool
	// retention is retention.ms in force, ms: -1 for no limit, 0 when it was not read; bySize that retention.bytes is
	// set (the topic is purged by size too).
	retention int64
	bySize    bool
	// segmentMs and segmentBytes are what closes a segment: segment.ms and segment.bytes, Kafka's defaults when the
	// topic and its broker set none. msgBytes is the mean size of a message, 0 when not known.
	segmentMs, segmentBytes int64
	msgBytes                float64
	// dates says when the message at the position of the group was written, by partition, as the marks of the
	// collection remember it (live only); nil when not asked.
	dates map[int32]collector.Bracket
}

// configInt reads an integer of the configuration of a topic, else of its brokers, else def.
func configInt(topo *source.Topology, tp *source.Topic, topicKey, brokerKey string, def int64) int64 {
	if n, err := strconv.ParseInt(tp.Config[topicKey], 10, 64); err == nil {
		return n
	}
	for i := range topo.Brokers {
		if n, err := strconv.ParseInt(topo.Brokers[i].Config[brokerKey], 10, 64); err == nil {
			return n
		}
	}
	return def
}

// commitDatesOf dates the message each partition of a topic is about to hand to a group.
func (c *Cluster) commitDatesOf(group, topic string) map[int32]collector.Bracket {
	if c.commitDates != nil {
		return c.commitDates(group, topic)
	}
	return c.coll.CommitDates(group, topic)
}

// retentionOf reads the corridor of a group over the day before to (seconds): the partitions it has a
// position series on, as the commits remember them, of the topics of the topology; the starts and the
// ends of those partitions are read of their topics only, together (the series of the others are left
// where they are). past says that the view is at a date: nothing is projected then.
//
// The series come from the store (the hours already written, read by prefix) and from the buffers (the hour in
// progress): the buffers hold every partition of the cluster, so they are read by the keys wanted (the partitions of the
// topics of the group, which the topology knows), not by a walk through all the keys.
//
// With one, only that partition is read and given.
func (c *Cluster) retentionOf(ctx context.Context, topo *source.Topology, group string, to int64, past bool, one ...source.PartitionRef) (*retentionResult, error) {
	from := to - retentionSpan
	parts := map[string]map[int32]*retentionPart{}
	prefix := group + "|"
	var last string
	var cur *retentionPart
	take := func(key string, b series.Block) {
		if key != last || cur == nil {
			last, cur = key, nil
			// "group|topic/partition": a topic name holds no "|", so that a group whose name holds one
			// (a prefix of another) is not mistaken for this one.
			rest := key[len(prefix):]
			i := strings.LastIndexByte(rest, '/')
			if i < 0 || strings.Contains(rest[:i], "|") || topo.Topic(rest[:i]) == nil {
				return
			}
			id, err := strconv.ParseInt(rest[i+1:], 10, 32)
			if err != nil || len(one) > 0 && (rest[:i] != one[0].Topic || int32(id) != one[0].Partition) {
				return
			}
			byID := parts[rest[:i]]
			if byID == nil {
				byID = map[int32]*retentionPart{}
				parts[rest[:i]] = byID
			}
			if cur = byID[int32(id)]; cur == nil {
				cur = &retentionPart{topic: rest[:i], id: int32(id), start: newRetentionSeries(), end: newRetentionSeries(), commit: newRetentionSeries()}
				byID[int32(id)] = cur
			}
		}
		if cur == nil {
			return
		}
		for i, v := range b.Vals {
			if v != series.Missing {
				cur.commit.add(b.Start+int64(i)*int64(b.Step), v, from, to)
			}
		}
	}
	under := prefix
	if len(one) > 0 {
		under = source.CommitKey(group, one[0].Topic, one[0].Partition) // also the prefix of others (1, 10): take drops them
	}
	if err := c.coll.EachStoredBlockUnder(ctx, collector.KindCommit, under, collector.StepCoarse, from, to, take); err != nil {
		return nil, err
	}
	// The topics the group commits: those the store found, and those of its buffer (a group that has just begun),
	// never those of the last reading, which is of what answers at the address now.
	topics := map[string]bool{}
	for name := range parts {
		topics[name] = true
	}
	var buffered []string // one partition names its topic: no walk through the keys of the buffer
	if len(one) > 0 {
		buffered = []string{one[0].Topic}
	} else {
		buffered = c.coll.BufferedCommitTopics(group, collector.StepCoarse)
	}
	for _, name := range buffered {
		if topo.Topic(name) != nil {
			topics[name] = true
		}
	}
	var keys []string
	for _, name := range slices.Sorted(maps.Keys(topics)) {
		for _, p := range topo.Topic(name).Partitions {
			keys = append(keys, source.CommitKey(group, name, p.ID))
		}
	}
	if len(one) > 0 {
		keys = []string{under}
	}
	last, cur = "", nil
	c.coll.EachBufferedBlock(collector.KindCommit, collector.StepCoarse, keys, take)

	res := &retentionResult{Items: []retentionPartition{}, Topics: []retentionTopic{}}
	names := slices.Sorted(maps.Keys(parts))
	// The mean size of the messages of the topics that are projected on the age of a message (the time a segment takes to
	// fill), read of the replicas once.
	var sizes map[source.PartitionRef]int64
	var off *source.OffsetsSample
	if !past {
		off = c.coll.Latest().Offsets
		wanted := map[string]bool{}
		for _, name := range names {
			if tp := topo.Topic(name); !hasCompaction(tp) {
				wanted[name] = true
			}
		}
		if off != nil && len(wanted) > 0 {
			sizes = replicaSizes(topo, wanted)
		}
	}
	// The starts and the ends of all the partitions are read together: a read for each topic costs seconds on a group
	// of thousands of them.
	var read []string
	of := map[string]*retentionPart{}
	for _, name := range names {
		for _, id := range slices.Sorted(maps.Keys(parts[name])) {
			key := source.PartitionKey(name, id)
			read = append(read, key)
			of[key] = parts[name][id]
		}
	}
	for _, kind := range []string{collector.KindStart, collector.KindEnd} {
		take := func(key string, b series.Block) {
			s := of[key].start
			if kind == collector.KindEnd {
				s = of[key].end
			}
			for i, v := range b.Vals {
				if v != series.Missing {
					s.add(b.Start+int64(i)*int64(b.Step), v, from, to)
				}
			}
		}
		if err := c.coll.EachStoredBlockOf(ctx, kind, read, collector.StepCoarse, from, to, take); err != nil {
			return nil, err
		}
		c.coll.EachBufferedBlock(kind, collector.StepCoarse, read, take)
	}
	for _, name := range names {
		tp := topo.Topic(name)
		byID := parts[name]
		basis := retentionBasis{compacted: isCompacted(tp), retention: tp.RetentionMs, bySize: tp.RetentionBytes > 0 || tp.RetentionBytes == 0 && configInt(topo, tp, "retention.bytes", "", -1) > 0}
		if n, err := strconv.ParseInt(tp.Config["retention.ms"], 10, 64); err == nil && basis.retention == 0 {
			basis.retention = n // a source that does not resolve it (the simulator)
		}
		topic := retentionTopic{Topic: name, Partitions: len(byID), RetentionMs: basis.retention, Compacted: basis.compacted}
		if n, err := strconv.ParseInt(tp.Config["segment.ms"], 10, 64); err == nil {
			topic.SegmentMs = n
		}
		res.Topics = append(res.Topics, topic)
		basis.segmentMs = configInt(topo, tp, "segment.ms", "log.roll.ms", retentionSegmentMs)
		basis.segmentBytes = configInt(topo, tp, "segment.bytes", "log.segment.bytes", retentionSegmentBytes)
		if !past && !basis.compacted && basis.retention > 0 {
			basis.dates = c.commitDatesOf(group, name)
			if sizes != nil && !hasCompaction(tp) {
				if m, ok := meanSizeOf(tp, sizes, off); ok {
					basis.msgBytes = float64(m)
				}
			}
		}
		for _, p := range byID {
			item := retentionPartition{Topic: name, Partition: p.id, Start: p.start.vals, End: p.end.vals, Commit: p.commit.vals, when: readingDates(p.start, p.commit)}
			analyzeRetention(&item, from, past, &basis)
			res.Items = append(res.Items, item)
		}
	}
	slices.SortFunc(res.Items, compareThreat)
	res.Summary = summarizeRetention(res.Items)
	return res, nil
}

// summarizeRetention counts the zones of the partitions, the messages lost, and the nearest catch.
func summarizeRetention(items []retentionPartition) retentionSummary {
	var sum retentionSummary
	rising, trended := 0, false
	for _, p := range items {
		if p.trended {
			trended = true
			if p.trend == diag.TrendRising {
				rising++
			}
		}
		switch p.Zone {
		case "overrun":
			sum.Zones.Overrun++
			sum.Lost += p.Lost
			if len(sum.Overrun) < retentionNamed {
				sum.Overrun = append(sum.Overrun, retentionRef{p.Topic, p.Partition})
			}
		case "danger", "risk":
			if p.Zone == "danger" {
				sum.Zones.Danger++
			} else {
				sum.Zones.Risk++
			}
			if sum.Next == nil || p.OverrunAt < sum.Next.At {
				sum.Next = &diag.Deadline{Topic: p.Topic, Partition: p.Partition, At: p.OverrunAt}
			}
		}
		if p.Zone != "overrun" && p.OverrunSeenAt > 0 {
			sum.Resumed++
			sum.ResumedLost += p.Lost
		}
	}
	if trended {
		sum.Rising = &rising
	}
	return sum
}

// date is the date a partition is told to be caught at, Unix ms: the earliest, else the latest; 0 without one.
func (p *retentionPartition) date() int64 { return cmp.Or(p.Eta, p.EtaLate) }

// compareThreat orders the partitions the most threatened first: those already caught (the most messages
// lost first), then those with a projected zone, the nearest first, then those the group was caught on and has
// recovered from (the most messages lost first), then those with a date beyond the horizon (or one that has passed
// without a reading to say), the nearest first, then the others by the share of the log that stands between the
// position and the start, the smallest first, those of a compacted topic last (nothing is purged there); at last by
// topic and partition.
func compareThreat(a, b retentionPartition) int {
	class := func(p retentionPartition) int {
		switch {
		case p.Zone == "overrun":
			return 0
		case p.Zone != "":
			return 1
		case p.OverrunSeenAt > 0:
			return 2
		case p.date() > 0:
			return 3
		case p.NoProjection == noProjCompacted:
			return 5
		}
		return 4
	}
	ca, cb := class(a), class(b)
	if c := cmp.Compare(ca, cb); c != 0 {
		return c
	}
	var c int
	switch ca {
	case 0, 2:
		c = cmp.Compare(b.Lost, a.Lost)
	case 1:
		c = cmp.Compare(a.OverrunAt, b.OverrunAt)
	case 3:
		c = cmp.Compare(a.date(), b.date())
	default:
		c = cmp.Compare(a.margin, b.margin)
	}
	return cmp.Or(c, cmp.Compare(a.Topic, b.Topic), cmp.Compare(a.Partition, b.Partition))
}

// binTime is the date at which step i of the window ends, seconds.
func binTime(from int64, i int) int64 { return from + int64(i+1)*retentionStep }

// readingDates gives, by step, the older of the dates of the readings of two series, 0 where one has none.
func readingDates(a, b *retentionSeries) []int64 {
	at := make([]int64, retentionBins)
	for i := range at {
		if a.at[i] > 0 && b.at[i] > 0 {
			at[i] = min(a.at[i], b.at[i])
		}
	}
	return at
}

// readTime is the date of the reading that step i holds, seconds: the end of the step when it is not known. The
// last step ends at the view, and its reading is up to a minute older (one point of the series a minute): counted
// from the end of the step, the catch would be said that much later.
func (p *retentionPartition) readTime(from int64, i int) int64 {
	if i < len(p.when) && p.when[i] > 0 {
		return p.when[i]
	}
	return binTime(from, i)
}

// retentionTrend is the slope of a series over the window, and the time it rests on.
type retentionTrend struct {
	slope float64 // messages an hour
	span  int64   // seconds between its first and its last point
	ok    bool    // two points at least
}

// trendOf fits a straight line to the points of a series by least squares, after its last reset (a point
// under the one before: a topic created again, a position put back). A line through all the points, not
// through the first and the last: the start climbs by steps, segment after segment, and the position
// by batches, and the two ends of a day would give the slope of the step they stand on.
func trendOf(vals []int64, from int64) retentionTrend {
	var n, sx, sy, sxy, sxx float64
	var t0, v0, prev, firstT, lastT int64
	have := false
	for i, v := range vals {
		if v == noReading {
			continue
		}
		t := binTime(from, i)
		if have && v < prev {
			n, sx, sy, sxy, sxx, have = 0, 0, 0, 0, 0, false
		}
		if !have {
			t0, v0, firstT, have = t, v, t, true
		}
		x, y := float64(t-t0)/3600, float64(v-v0)
		n++
		sx += x
		sy += y
		sxy += x * y
		sxx += x * x
		prev, lastT = v, t
	}
	den := n*sxx - sx*sx
	if n < 2 || den <= 0 {
		return retentionTrend{}
	}
	return retentionTrend{slope: (n*sxy - sx*sy) / den, span: lastT - firstT, ok: true}
}

// risesOf counts the times a series went up from one reading to the next.
func risesOf(vals []int64) int {
	n := 0
	var prev int64
	have := false
	for _, v := range vals {
		if v == noReading {
			continue
		}
		if have && v > prev {
			n++
		}
		prev, have = v, true
	}
	return n
}

// zoneAt sets the zone of a catch projected at `at` (Unix ms), secs after the last reading both lines have, for a view
// at to (seconds). A date that is not after the view has no zone: nothing has said that the catch came (the group may
// have recovered, or the reading that says it is not in yet).
func (p *retentionPartition) zoneAt(at int64, secs float64, to int64) {
	if at <= to*1000 {
		return
	}
	switch {
	case secs <= retentionDanger:
		p.Zone = "danger"
	case secs <= retentionHorizon:
		p.Zone = "risk"
	default:
		return
	}
	p.OverrunAt = at
}

// segmentSeconds is how long a segment stays open, seconds: segment.ms, or less when segment.bytes fills first at the
// pace the partition is written at (messages an hour), if the size of a message is known.
func (b *retentionBasis) segmentSeconds(writeRate float64) float64 {
	seg := float64(b.segmentMs) / 1000
	if b.segmentBytes > 0 && b.msgBytes > 0 && writeRate > 0 {
		seg = min(seg, float64(b.segmentBytes)/(writeRate/3600*b.msgBytes))
	}
	return seg
}

// ageRate is how many seconds the oldest message not read gets older by each second: 1 for a group that does not
// read, less as it reads (read and write rates in messages an hour), 0 when it reads as fast as it is written, below
// when it catches up.
func ageRate(read, write float64) float64 {
	switch {
	case write <= 0 && read <= 0:
		return 1
	case write <= 0:
		return -1
	}
	return min(1-read/write, 1)
}

// analyzeRetention judges a partition on its three series (set in p): whether the retention has caught the
// position (a fact, at the last step where both are known), and, when it may be said, where the trends lead: by the
// lines of the start and of the position when the start climbs often (the segments are short), else by the age of
// the message at the position, which Kafka purges when its whole segment has passed retention.ms.
func analyzeRetention(p *retentionPartition, from int64, past bool, b *retentionBasis) {
	to := from + retentionSpan
	p.margin = math.Inf(1)
	ts, tc, te := trendOf(p.Start, from), trendOf(p.Commit, from), trendOf(p.End, from)
	// The method. A topic that keeps everything has a flat start for good: the lines say so.
	method := ""
	date, dated := b.dates[p.Partition]
	switch {
	case risesOf(p.Start) >= retentionSteps, b.retention < 0 && !b.bySize:
		method = methodSteps
	case b.retention > 0 && dated:
		method = methodAge
	}
	ok, history := ts.ok && tc.ok, min(ts.span, tc.span)
	if method == methodAge {
		ok, history = ok && te.ok, min(history, te.span)
	}
	switch {
	case b.compacted:
		p.NoProjection = noProjCompacted
	case past:
		p.NoProjection = noProjPast
	case !ok || history < retentionHistory:
		p.NoProjection = noProjHistory
		ms := history * 1000
		p.HistoryMs = &ms
	case method == "":
		p.NoProjection = noProjSegments
	}
	// The last step in which the start and the position are both known.
	l := -1
	for i := len(p.Start) - 1; i >= 0; i-- {
		if p.Start[i] != noReading && p.Commit[i] != noReading {
			l = i
			break
		}
	}
	if l < 0 {
		return
	}
	s0, c0, tl := p.Start[l], p.Commit[l], p.readTime(from, l)
	e0 := int64(noReading)
	for i := len(p.End) - 1; i >= 0; i-- {
		if p.End[i] != noReading {
			e0 = p.End[i]
			break
		}
	}
	// A group that has just stopped keeps the slope of the day: the line of the last hour, when it is lower,
	// is the one that goes on. The trend of the lag and the projection both read it.
	pc := tc.slope
	if recent := trendOf(p.Commit[len(p.Commit)-retentionRecent:], from+int64(len(p.Commit)-retentionRecent)*retentionStep); recent.ok && recent.slope < pc {
		pc = recent.slope
	}
	if !past && e0 != noReading && tc.ok && te.ok && min(tc.span, te.span) >= retentionHistory {
		p.trended = true
		p.trend, _ = diag.PartitionTrend(e0-c0, pc/3600, te.slope/3600, true, false, false)
	}
	switch {
	case e0 == noReading:
	case e0 <= s0:
		p.margin = 1
	default:
		p.margin = float64(c0-s0) / float64(e0-s0)
	}
	if s0 > c0 {
		p.Zone, p.Lost = "overrun", s0-c0
		at, open := overrunDate(p, from, l)
		p.OverrunAt, p.OverrunOpen = at*1000, open
	} else if at, lost, seen := lastCatch(p, from, l); seen {
		p.OverrunSeenAt, p.Lost = at*1000, lost
	}
	if p.NoProjection != "" {
		return
	}
	ps := ts.slope
	p.Method, p.ReadRate = method, &pc
	if method == methodAge {
		p.WriteRate = &te.slope
	} else {
		p.PurgeRate = &ps
	}
	if p.Zone != "" {
		return
	}
	// A group with nothing left to read loses nothing: the start cannot pass the end, and the position
	// goes up to it. Nor does one whose lag is gone before the lines meet (the end moves too).
	if e0 != noReading && e0 <= c0 {
		p.NoOverrun = true
		return
	}
	if method == methodAge {
		projectAge(p, b, date, tl, to, pc, te.slope)
	} else {
		projectSteps(p, s0, c0, e0, tl, to, ps, pc, te)
	}
}

// projectSteps meets the line of the start and the line of the position: the retention catches the group when the start,
// which climbs at ps, reaches the position, which climbs at pc (messages an hour), from s0 and c0 at the date tl (seconds).
func projectSteps(p *retentionPartition, s0, c0, e0, tl, to int64, ps, pc float64, te retentionTrend) {
	if ps <= 0 || ps-pc < retentionTolerance*ps {
		p.NoOverrun = true
		return
	}
	hours := float64(c0-s0) / (ps - pc)
	if e0 != noReading && te.ok && float64(e0-c0)+(te.slope-pc)*hours <= 0 {
		p.NoOverrun = true
		return
	}
	secs := hours * 3600
	if secs > retentionEtaMax {
		return
	}
	p.Eta = (tl + int64(math.Round(secs))) * 1000
	p.zoneAt(p.Eta, secs, to)
}

// projectAge dates the catch by the age of the message at the position of the group (date: when it was written, as the
// marks of the collection bound it). That age grows by k seconds a second, k = 1 - read/write; the message is purged when
// its whole segment is past retention.ms: no earlier than when its own age reaches it (eta), no later than a segment
// after (eta_late). With the age only known from below (open), there is no earliest date.
func projectAge(p *retentionPartition, b *retentionBasis, date collector.Bracket, tl, to int64, read, write float64) {
	k := ageRate(read, write)
	if k < retentionTolerance {
		p.NoOverrun = true
		return
	}
	lo := math.Max(float64(tl)-float64(date.Until)/1000, 0)
	ret := float64(b.retention) / 1000
	late := (ret + b.segmentSeconds(write) - lo) / k
	if late > retentionEtaMax {
		return
	}
	p.EtaLate = (tl + int64(math.Round(late))) * 1000
	if !date.Open {
		hi := math.Max(float64(tl)-float64(date.Since)/1000, lo)
		early := (ret - hi) / k
		p.Eta = (tl + int64(math.Round(early))) * 1000
		if p.Eta > to*1000 {
			p.zoneAt(p.Eta, early, to)
			return
		}
	}
	// No earliest date, or it has passed: the zone is the latest date's, when it is within the hour.
	if p.EtaLate > to*1000 && late <= retentionDanger {
		p.Zone, p.OverrunAt = "danger", p.EtaLate
	}
}

// lastCatch finds the last step before l where the start was past the position, the date of its reading (seconds) and
// what was lost then.
func lastCatch(p *retentionPartition, from int64, l int) (at, lost int64, ok bool) {
	for i := l - 1; i >= 0; i-- {
		if p.Start[i] != noReading && p.Commit[i] != noReading && p.Start[i] > p.Commit[i] {
			return p.readTime(from, i), p.Start[i] - p.Commit[i], true
		}
	}
	return 0, 0, false
}

// overrunDate estimates when the start passed the position, seconds, for a partition overrun at step l: the
// crossing of the two lines between the last step where the position was still ahead and the next one, or
// the first step known when it never was (open: the catch is older than the window).
func overrunDate(p *retentionPartition, from int64, l int) (at int64, open bool) {
	first := l
	for i := l - 1; i >= 0; i-- {
		if p.Start[i] == noReading || p.Commit[i] == noReading {
			continue
		}
		d := p.Start[i] - p.Commit[i]
		if d > 0 {
			first = i
			continue
		}
		df := p.Start[first] - p.Commit[first]
		frac := float64(-d) / float64(df-d)
		return p.readTime(from, i) + int64(math.Round(frac*float64(p.readTime(from, first)-p.readTime(from, i)))), false
	}
	return p.readTime(from, first), true
}

// retentionMemo keeps what the problem retention_risk says of each group, for retentionKept seconds.
type retentionMemo struct {
	mu sync.Mutex // the map only
	by map[string]*retentionEntry
}

type retentionEntry struct {
	mu      sync.Mutex // held while the group is calculated: another one asking for it waits, the other groups do not
	done    bool
	at      int64 // the date of the reading it comes from, seconds
	overrun int
	next    *diag.Deadline
}

// retentionOutlook is how many partitions of a group the retention has caught, and the nearest catch
// projected, as the corridor says (the same calculation); read again past retentionKept, or when the catch kept has
// come (no reading says yet that the group was caught: the corridor is asked again). ok is false when the series
// cannot be read.
func (c *Cluster) retentionOutlook(ctx context.Context, v *view, group string) (overrun int, next *diag.Deadline, ok bool) {
	to := v.At / 1000
	m := &c.retention
	m.mu.Lock()
	if m.by == nil || len(m.by) > 200 {
		m.by = map[string]*retentionEntry{}
	}
	e := m.by[group]
	if e == nil {
		e = &retentionEntry{}
		m.by[group] = e
	}
	m.mu.Unlock()
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.done && to >= e.at && to-e.at < retentionKept && (e.next == nil || e.next.At > to*1000) {
		return e.overrun, e.next, true
	}
	res, err := c.retentionOf(ctx, v.Topology, group, to, false)
	if err != nil {
		return 0, nil, false
	}
	e.done, e.at, e.overrun, e.next = true, to, res.Summary.Zones.Overrun, res.Summary.Next
	return e.overrun, e.next, true
}

// projectRetention tells the problem retention_risk the groups whose delay is not known (no age bounds it: Koncierge began
// to watch them recently, or lost the marks of the ends), which the count by age cannot catch the first week: their
// corridor of retention is read (retentionOutlook, kept five minutes), and a pair that it says caught or about to be, the
// pair of the nearest deadline or all of them when the deadline is not dated, is marked Projected. Only the
// retentionProjected groups most behind are read; the number of the others is kept and said in the log when it
// changes. Live only; lags is the copy of the input, not shared.
func (c *Cluster) projectRetention(ctx context.Context, v *view, lags []diag.GroupLag) {
	if !v.Live || c.coll == nil {
		return
	}
	type candidate struct {
		group string
		lag   int64
		pairs []int
	}
	by := map[string]*candidate{}
	for i := range lags {
		l := &lags[i]
		if l.Lag <= 0 || l.Unreadable != "" || l.Retention <= 0 || diag.AtRisk(*l) || (l.Behind != nil && !l.Behind.Open) {
			continue
		}
		cd := by[l.Group]
		if cd == nil {
			cd = &candidate{group: l.Group}
			by[l.Group] = cd
		}
		cd.lag += l.Lag
		cd.pairs = append(cd.pairs, i)
	}
	groups := slices.SortedFunc(maps.Values(by), func(a, b *candidate) int {
		return cmp.Or(cmp.Compare(b.lag, a.lag), cmp.Compare(a.group, b.group))
	})
	if left := int32(max(len(groups)-retentionProjected, 0)); c.unprojected.Swap(left) != left && left > 0 {
		c.log.Warn("groups of unknown age left out of the projection of the retention", "left_out", left, "bound", retentionProjected)
	}
	for _, cd := range groups[:min(len(groups), retentionProjected)] {
		overrun, next, ok := c.retentionOutlook(ctx, v, cd.group)
		if !ok || (next == nil && overrun == 0) {
			continue
		}
		for _, i := range cd.pairs {
			if next == nil || lags[i].Topic == next.Topic {
				lags[i].Projected = true
			}
		}
	}
}

// retentionDeadlines gives the groups of the problem retention_risk (the first retentionItems, the most
// behind) their caught partitions and nearest deadline. Live only: a date has no projection.
func (c *Cluster) retentionDeadlines(ctx context.Context, v *view, issues []diag.Issue) {
	if !v.Live || c.coll == nil {
		return
	}
	for i := range issues {
		if issues[i].Kind != diag.KindRetentionRisk {
			continue
		}
		items := issues[i].Items
		for j := range items[:min(len(items), retentionItems)] {
			if overrun, next, ok := c.retentionOutlook(ctx, v, items[j].Name); ok {
				items[j].Overrun, items[j].Next = overrun, next
			}
		}
	}
}
