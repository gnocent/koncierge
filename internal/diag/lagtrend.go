package diag

import "math"

// The slope of a lag: not a second measure, a reading of the catch-up (catchup.go). It reads more than 105 % of what is
// produced: the lag falls; within 5 %: it is stable; under 95 %: it rises. Stopped with a production that is measured
// and not nil: it rises; stopped with no production: stable; stopped with a production that is not measured: no slope.

// The trends of a lag.
const (
	TrendRising  = "rising"
	TrendStable  = "stable"
	TrendFalling = "falling"
)

// The classes of a lag that poses a problem (a group whose health is warn or bad): to deal with first, or draining.
const (
	ClassAct    = "act"
	ClassEasing = "easing"
)

// LagClass ranges a group by its trend and its health. A healthy group has no class, whatever its lag does, and a
// group with no trend (up to date, not judged, a speed not measured) has none: "" . Stable counts as to deal with.
func LagClass(trend, health string) string {
	if health != StateWarn && health != StateBad {
		return ""
	}
	switch trend {
	case TrendRising, TrendStable:
		return ClassAct
	case TrendFalling:
		return ClassEasing
	}
	return ""
}

// addRise notes a position that does not catch up as a candidate for the base of the rise, and when its rise began.
// A stopped position whose production is not measured, or is nil, is not one: nothing says that its lag rises.
func (t *catchTally) addRise(p pairCatch) {
	if p.state == CatchStopped && (!p.known || p.produced <= 0) {
		return
	}
	if t.rise.state == "" || p.lag > t.rise.lag || (p.lag == t.rise.lag && p.topic < t.rise.topic) {
		t.rise = p
	}
	if p.since > 0 && (t.since == 0 || p.since < t.since) {
		t.since = p.since
	}
}

// noCatchBase is the position that the figure of a group that does not catch up rests on, and its slope with it: the one
// that rises, the one that lags most among those that do not catch up, a stopped one only if it is produced into. When none
// rises (every one is stopped with a production nil or not measured) it is the one that lags most. Topic, speeds, net speed,
// since and what coincides all come from this one position, never from two.
func (t catchTally) noCatchBase() pairCatch {
	if t.rise.state != "" {
		return t.rise
	}
	return t.worst
}

// net is the net speed of a position whose production is known: what is produced less what is read (nothing, when stopped), in msg/s,
// and in % of what is produced (left out when nothing is produced). Positive when the lag rises.
func (p pairCatch) net() (rate, pct *float64) {
	read := p.read
	if p.state == CatchStopped {
		read = 0
	}
	return netOf(read, p.produced)
}

// netOf is the net speed of what is read against what is produced: msg/s, and % of what is produced (left out when nothing is).
func netOf(read, produced float64) (rate, pct *float64) {
	r := round1(produced - read)
	rate = &r
	if produced > 0 {
		v := math.Round((produced-read)/produced*1000) / 10
		pct = &v
	}
	return rate, pct
}

// LagClassOf is the class of a group by its catch-up: a group that does not catch up or that nothing reads is to deal with
// whatever the slope of its whole (it can fall by the sum while one topic rises), the others by their slope.
func LagClassOf(c *CatchUp, health string) string {
	if c.State == CatchNever || c.State == CatchStopped {
		if health == StateWarn || health == StateBad {
			return ClassAct
		}
		return ""
	}
	return LagClass(c.Trend, health)
}

// PartitionTrend is the slope of the lag of one partition, by the same ranking and the same thresholds as the group's (105 % and 95 %
// of what is produced): the trend, and the net speed in msg/s. Nothing (empty trend) when the lag is nil, when a speed is not measured,
// and for a partition stopped with a production not measured. A stopped partition rises when it is produced into and is stable when not.
func PartitionTrend(lag int64, read, produced float64, producedKnown, readUnknown, stopped bool) (trend string, netRate *float64) {
	state, _ := classifyCatch(lag, read, produced, producedKnown, readUnknown, stopped)
	switch state {
	case CatchEta:
		trend = TrendFalling
	case CatchKeepingPace:
		trend = TrendStable
	case CatchNever:
		trend = TrendRising
	case CatchStopped:
		if !producedKnown {
			return "", nil
		}
		trend = TrendStable
		if produced > 0 {
			trend = TrendRising
		}
	default:
		return "", nil
	}
	if !producedKnown {
		return "", nil
	}
	rate, _ := pairCatch{state: state, read: read, produced: produced}.net()
	return trend, rate
}

// trendOf gives c its slope, on the base position: that of the figure for a group (single), the one that rises for
// the others. It is called once c.State is set.
func (t catchTally) trendOf(c *CatchUp, single bool) {
	var base pairCatch
	switch c.State {
	case CatchEta:
		c.Trend, base = TrendFalling, t.longest
	case CatchKeepingPace:
		c.Trend, base = TrendStable, t.pacer
	case CatchNever, CatchStopped:
		switch {
		case t.rise.state != "":
			c.Trend, base = TrendRising, t.noCatchBase()
		case t.stopUnknown > 0:
			return
		default:
			c.Trend, base = TrendStable, t.noCatchBase()
		}
	default:
		return
	}
	if !base.known {
		c.Trend = ""
		return
	}
	if single && t.measured > 0 {
		t.groupTrend(c, base)
		return
	}
	c.NetRate, c.NetPct = base.net()
	if c.Trend == TrendRising {
		if single {
			c.Since = base.since
		} else {
			c.Since = t.since
		}
	}
}

// withLagTrend gives the objects of a problem of the lag (a group each) the slope, the net speed, the time to empty and, for a
// rise, since when, as the catch-up of their group says them: the same figures as the list of the groups. A group with no catch-up
// keeps the item as it is, and an item that already has a Since (group_stuck) is not one of these.
func (in Input) withLagTrend(items []Item, catchups map[string]*CatchUp) {
	for i := range items {
		c := catchups[items[i].Name]
		if c == nil {
			continue
		}
		items[i].Trend, items[i].NetPct, items[i].Stopped = c.Trend, c.NetPct, c.State == CatchStopped
		if c.State == CatchEta {
			items[i].DrainMs = c.ETA
		}
		if c.Trend == TrendRising && c.Since > 0 {
			items[i].Since = c.Since
		}
	}
}

// groupTrend gives a group the slope of all it reads: what it reads and what is produced into it, over the positions whose
// two speeds are measured, by the thresholds of a position (105 % and 95 %); within them, a lag that the collector sees grow
// with more produced than read rises. The base, the topic that decides the state, keeps its own speeds when there are several.
func (t catchTally) groupTrend(c *CatchUp, base pairCatch) {
	read, produced := t.sumRead, t.sumProduced
	switch {
	case read > produced*catchGain:
		c.Trend = TrendFalling
	case read < produced*catchLoss:
		c.Trend = TrendRising
	case t.growing && produced > read:
		c.Trend = TrendRising
	default:
		c.Trend = TrendStable
	}
	if t.pairs > 1 {
		r, p := round1(base.read), round1(base.produced)
		c.TopicRead, c.TopicProduced = &r, &p
		c.TopicNetRate, _ = base.net()
	}
	r, p := round1(read), round1(produced)
	c.Read, c.Produced = &r, &p
	c.NetRate, c.NetPct = netOf(read, produced)
	c.Partial = t.unmeasured > 0
	if c.Trend == TrendRising {
		c.Since = t.since
		if c.Since == 0 {
			c.Since = base.since
		}
	}
}
