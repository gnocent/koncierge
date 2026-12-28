package diag

import "koncierge/internal/source"

// The catch-up: one formula for what the screens name so. The lag over what the group reads less what is produced
// into the topic, for the longest of its topics, when it reads at least 5 % faster than the topic is written. Within
// 5 % either way it keeps pace (a stable lag, no time); under, by more than 5 %, it does not catch up (the lag rises). The delay of a position (the lag over the rate it is read at, delay in the flows) is another
// figure: it feeds the state of health, and is not a catch-up.
//
// The speeds are those of Input: what a group reads (GroupLag.Rate) and what a topic produces (Input.Rates), both
// over the window of the reading (a sliding window of the last readings live, a slice of 5 minutes at a date).
const (
	catchGain = 1.05 // a group catches up when it reads more than this times what is produced
	catchLoss = 0.95 // and falls behind when it reads less than this times what is produced; between the two it keeps pace
)

// What a catch-up says.
const (
	// CatchEta: it reads faster than it is produced into: ETA is the time it needs, in ms.
	CatchEta = "eta"
	// CatchNever: it lags and reads under what is produced by more than 5 %: its lag rises, no time to give.
	CatchNever = "never"
	// CatchKeepingPace: it lags and reads within 5 % of what is produced: its lag is stable, it does not catch up and
	// falls behind by nothing that can be measured. No time, no hypothesis.
	CatchKeepingPace = "keeping_pace"
	// CatchUpToDate: nothing waits.
	CatchUpToDate = "up_to_date"
	// CatchStopped: it lags and nothing reads it: no member, no commit, or a speed of 0.
	CatchStopped = "stopped"
	// CatchUnknown: it lags and a speed (read or produced) is not measured yet.
	CatchUnknown = "unknown"
)

// CatchUp is the catch-up of a group, of a node or a link of a flow, a family, or a topic's reader: the state, the time
// when there is one, and the base of the figure, the speeds that give it.
type CatchUp struct {
	State string `json:"state"`
	// ETA is the time it needs to read what waits at the speed it has against what is produced, in ms (State "eta").
	ETA int64 `json:"eta_ms,omitempty"`
	// Topic, Read and Produced are the base: of the longest topic (State "eta"), or of the one that lags most and does
	// not catch up (State "never" or "stopped"); Read is what the group reads of it, Produced what is written into it,
	// both in msg/s. Topic is left out for a node that gathers several groups of a topic.
	Topic    string   `json:"topic,omitempty"`
	Read     *float64 `json:"read,omitempty"`
	Produced *float64 `json:"produced,omitempty"`
	// Hypothesis is given to a group that does not catch up (State "never"), when its usual speed is known: Habit.
	Hypothesis *CatchHypothesis `json:"hypothesis,omitempty"`
	// Trend is the slope of the lag, read in the same formula (lagtrend.go): "rising", "stable" or "falling"; left
	// out for a group up to date and when a speed is not measured. NetPct is (production - reading) over production,
	// in %, positive when the lag rises, left out when nothing is produced; NetRate the same in msg/s. Since is when
	// the rise began, Unix ms (Trend "rising", when known).
	Trend   string   `json:"trend,omitempty"`
	NetPct  *float64 `json:"net_pct,omitempty"`
	NetRate *float64 `json:"net_rate,omitempty"`
	Since   int64    `json:"since,omitempty"`
	// For a group, Read, Produced, NetRate, NetPct and Trend are those of all it reads: the positions whose two speeds
	// are measured, added up (Partial when some are not). Topic is the one that decides the state; when the group reads
	// several topics TopicRead, TopicProduced and TopicNetRate are the speeds of that topic alone.
	TopicRead     *float64 `json:"topic_read,omitempty"`
	TopicProduced *float64 `json:"topic_produced,omitempty"`
	TopicNetRate  *float64 `json:"topic_net_rate,omitempty"`
	Partial       bool     `json:"partial,omitempty"`

	lag      int64   // what waits, all pairs
	produced float64 // what is produced into the topics of its pairs, added up
	topics   int     // how many of them have a production
}

// OfTopic gives the speeds of the topic that decides the state: what is read of it and what is produced into it, msg/s.
// For a group that reads several topics those are TopicRead and TopicProduced, otherwise Read and Produced.
func (c *CatchUp) OfTopic() (read, produced *float64) {
	if c.TopicRead != nil {
		return c.TopicRead, c.TopicProduced
	}
	return c.Read, c.Produced
}

// CatchHypothesis is what a group that does not catch up would take at its usual speed of reading, the 95th percentile
// of what it reads over 7 days (the base of the figure is ReadP95 and Produced; the days that the usual rests on are Days).
// That speed is the one of the whole group, all its topics: Produced is what is written into all the topics it reads
// (Topics of them), not into the one topic the base of the figure is of. ETA is left out when even that speed does not exceed what is produced by the margin of the figure (catchGain).
type CatchHypothesis struct {
	ETA      int64   `json:"eta_ms,omitempty"`
	ReadP95  float64 `json:"read_p95"`
	Produced float64 `json:"produced"`
	// Topics is how many topics Produced adds up: those the group reads.
	Topics int `json:"topics"`
	Days   int `json:"days"`
}

// Habit adds the hypothesis to a catch-up that is "never": the lag over the usual speed of reading less what is
// produced into the topics of the group, added up (the speed is that of the group, all its topics), when that speed
// is known. The others do not get one: an exact figure is never given with a hypothesis.
func (c *CatchUp) Habit(readP95 float64, days int) {
	if c == nil || c.State != CatchNever {
		return
	}
	h := &CatchHypothesis{ReadP95: round1(readP95), Produced: round1(c.produced), Topics: c.topics, Days: days}
	if readP95 > c.produced*catchGain && c.lag > 0 {
		h.ETA = max(1, int64(float64(c.lag)/(readP95-c.produced)*1000))
	}
	c.Hypothesis = h
}

// pairCatch is the catch-up of one position, a group on a topic.
type pairCatch struct {
	state          string
	topic          string
	lag            int64
	read, produced float64
	known          bool // the production is known
	measured       bool // the production and the speed of reading are known: the position counts in the sums of its group
	growing        bool // the collector says its lag grows
	eta            int64
	since          int64 // when its lag began to grow (GroupLag.Since), 0 when unknown or not growing
}

// catchOf gives the catch-up of a position; false when it counts for nothing: abandoned, not read (a lag that is
// unknown, not 0), or a share group, which has no speed of reading.
func (in Input) catchOf(g GroupLag, grp *source.Group) (pairCatch, bool) {
	if g.Abandoned || g.Unreadable != "" || (grp != nil && grp.Type == "share") {
		return pairCatch{}, false
	}
	produced, known := in.Rates[g.Topic]
	// A 0 that is not measured is not a production of nothing.
	known = known && !in.RateUnknown[g.Topic]
	p := pairCatch{topic: g.Topic, lag: g.Lag, read: g.Rate, produced: produced, known: known}
	if g.Growing {
		p.since = g.Since
		p.growing = true
	}
	// A speed known only roughly is no base for a slope: it counts as not measured here, and is still shown.
	unknown := g.RateUnknown || g.RateRough
	p.state, p.eta = classifyCatch(g.Lag, g.Rate, produced, known, unknown, !GroupReads(grp, in.Manual))
	// Within the margin, a lag that the collector sees grow while more is produced than read does rise: the margin is there
	// to absorb noise, not a loss that lasts.
	if p.state == CatchKeepingPace && g.Growing && produced > g.Rate {
		p.state = CatchNever
	}
	p.measured = known && (!unknown || p.state == CatchStopped)
	return p, true
}

// classifyCatch is the one ranking of a position, for a group on a topic as for a partition: what waits (lag), what is read and what
// is produced (msg/s), whether the production is known (producedKnown), whether the reading speed is not measured (readUnknown) and whether
// nothing reads it (stopped: no member and no manual assignment). The time (ms) is given with CatchEta only.
func classifyCatch(lag int64, read, produced float64, producedKnown, readUnknown, stopped bool) (state string, eta int64) {
	switch {
	case lag <= 0:
		return CatchUpToDate, 0
	case stopped:
		return CatchStopped, 0
	case readUnknown || !producedKnown:
		return CatchUnknown, 0
	case read <= 0:
		return CatchStopped, 0
	case read < produced*catchLoss:
		return CatchNever, 0
	case read <= produced*catchGain:
		return CatchKeepingPace, 0
	}
	return CatchEta, max(1, int64(float64(lag)/(read-produced)*1000))
}

// catchTally gathers the catch-ups of positions: of a group, of what a node or a link adds up.
type catchTally struct {
	pairs, lagging, stopped, never, unknown, pace int
	lag                                           int64
	produced                                      float64
	topics                                        int       // the positions whose production is known
	longest, worst, pacer                         pairCatch // the longest to catch up, the one that lags most and does not, the one that lags most and keeps pace
	rise                                          pairCatch // the base of a rise: the one that lags most among those that do not catch up, a stopped one only if it is produced into (lagtrend.go)
	stopUnknown                                   int       // the stopped positions whose production is not measured
	since                                         int64     // the oldest start of a rise among the positions that rise, 0 when unknown
	measured, unmeasured                          int       // the positions that count in the sums, those that do not
	sumRead, sumProduced                          float64   // what is read and produced over the measured positions, a stopped one reading nothing
	growing                                       bool      // the collector says the lag of one position grows
}

func (t *catchTally) add(p pairCatch) {
	t.pairs++
	if p.known {
		t.produced += p.produced
		t.topics++
	}
	if p.measured {
		t.measured++
		t.sumProduced += p.produced
		if p.state != CatchStopped {
			t.sumRead += p.read
		}
	} else {
		t.unmeasured++
	}
	if p.state == CatchUpToDate {
		return
	}
	t.lagging++
	t.lag += p.lag
	t.growing = t.growing || p.growing
	switch p.state {
	case CatchEta:
		if t.longest.state == "" || p.eta > t.longest.eta || (p.eta == t.longest.eta && p.topic < t.longest.topic) {
			t.longest = p
		}
	case CatchUnknown:
		t.unknown++
	case CatchKeepingPace:
		t.pace++
		if t.pacer.state == "" || p.lag > t.pacer.lag || (p.lag == t.pacer.lag && p.topic < t.pacer.topic) {
			t.pacer = p
		}
	default:
		if p.state == CatchStopped {
			t.stopped++
			if !p.known {
				t.stopUnknown++
			}
		} else {
			t.never++
		}
		t.addRise(p)
		if t.worst.state == "" || p.lag > t.worst.lag || (p.lag == t.worst.lag && p.topic < t.worst.topic) {
			t.worst = p
		}
	}
}

func (t *catchTally) merge(o catchTally) {
	t.pairs += o.pairs
	t.lagging += o.lagging
	t.stopped += o.stopped
	t.never += o.never
	t.unknown += o.unknown
	t.pace += o.pace
	t.lag += o.lag
	t.produced += o.produced
	t.topics += o.topics
	t.stopUnknown += o.stopUnknown
	t.measured += o.measured
	t.unmeasured += o.unmeasured
	t.sumRead += o.sumRead
	t.sumProduced += o.sumProduced
	t.growing = t.growing || o.growing
	if o.rise.state != "" && (t.rise.state == "" || o.rise.lag > t.rise.lag) {
		t.rise = o.rise
	}
	if o.since > 0 && (t.since == 0 || o.since < t.since) {
		t.since = o.since
	}
	if o.longest.state != "" && (t.longest.state == "" || o.longest.eta > t.longest.eta) {
		t.longest = o.longest
	}
	if o.worst.state != "" && (t.worst.state == "" || o.worst.lag > t.worst.lag) {
		t.worst = o.worst
	}
	if o.pacer.state != "" && (t.pacer.state == "" || o.pacer.lag > t.pacer.lag) {
		t.pacer = o.pacer
	}
}

// value is the catch-up of what the tally gathers; nil when it counts no position. Several positions of one group
// say the longest of its topics; one that does not catch up, or is stopped, says it for all (the longest is infinite),
// a stopped group being the one whose every lagging position is; one that keeps pace has no time to tell, so the group
// keeps pace, unless a speed is not measured yet.
func (t catchTally) value(single bool) *CatchUp {
	if t.pairs == 0 {
		return nil
	}
	c := &CatchUp{lag: t.lag, produced: t.produced, topics: t.topics}
	based := func(p pairCatch) {
		if single {
			c.Topic = p.topic
		}
		if p.known {
			read, produced := round1(p.read), round1(p.produced)
			c.Read, c.Produced = &read, &produced
		}
	}
	defer func() { t.trendOf(c, single) }()
	switch {
	case t.lagging == 0:
		c.State = CatchUpToDate
	case t.stopped == t.lagging:
		c.State = CatchStopped
		based(t.noCatchBase())
	case t.never+t.stopped > 0:
		c.State = CatchNever
		based(t.noCatchBase())
	case t.unknown > 0:
		c.State = CatchUnknown
	case t.pace > 0:
		// No time can be told for a topic that keeps pace, so none is for the group; its base is the topic that lags most.
		c.State = CatchKeepingPace
		based(t.pacer)
	default:
		c.State = CatchEta
		c.ETA = t.longest.eta
		based(t.longest)
	}
	return c
}

// catchUpOf is the catch-up of a group, from its positions; nil when none counts.
func (in Input) catchUpOf(grp *source.Group, rows []GroupLag) *CatchUp {
	var t catchTally
	for _, r := range rows {
		if p, ok := in.catchOf(r, grp); ok {
			t.add(p)
		}
	}
	return t.value(true)
}

// GroupCatchUp is the catch-up of a group: the longest of its topics, see CatchUp; nil for a group without a
// position, and for a share group.
func GroupCatchUp(in Input, group string) *CatchUp {
	var rows []GroupLag
	for _, l := range in.Lags {
		if l.Group == group {
			rows = append(rows, l)
		}
	}
	return in.catchUpOf(in.Topology.Group(group), rows)
}

// GroupCatchUps gives the catch-up of every group that has a position, in one pass over the positions.
func GroupCatchUps(in Input) map[string]*CatchUp {
	rows := map[string][]GroupLag{}
	for _, l := range in.Lags {
		rows[l.Group] = append(rows[l.Group], l)
	}
	out := make(map[string]*CatchUp, len(rows))
	for name, r := range rows {
		if c := in.catchUpOf(in.Topology.Group(name), r); c != nil {
			out[name] = c
		}
	}
	return out
}

// pairCatchUp is the catch-up of one position, a group on a topic; nil when it counts for nothing (see catchOf).
func (in Input) pairCatchUp(l GroupLag, grp *source.Group) *CatchUp {
	var t catchTally
	if p, ok := in.catchOf(l, grp); ok {
		t.add(p)
	}
	return t.value(true)
}
