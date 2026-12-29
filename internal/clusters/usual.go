package clusters

import (
	"math"
	"math/bits"
	"slices"
	"strings"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/series"
)

// The usual value of an object is what it reads at this hour of the day when nothing is unusual: the
// median, over the 7 days before the day of an instant, of the mean of the same hour of the day, in the
// local time of the server (the day of an operator, and not the one of UTC). It is read in the series
// of 5 minutes the collection keeps: the value of a gauge (group_lag, group_total), the rate per second of
// a counter (topic_end, group_commit), the difference of two slots that follow each other over their length.
//
// Median and not mean, so that a day of incident does not become the habit (for a delay, see usualIsDelay); the hour and not the day,
// because a night is not a noon; a day of the 7 counts when half the slots of the hour have a measure, so that a hole of
// the collection takes a day out and not the hour of every day. The hour the clocks skip has no point that
// day, so the day is not counted; the hour that is lived twice has both passes in its mean.
//
// This file gives the usual of a clock hour (usualAcc): the band of a curve. What a figure of a list or a header
// is compared with is the usual of the very hour the figure covers (usual_window.go).
const (
	usualDays = 7
	// usualBack is how many days are read: the same hour of the 14 days before, so that the usual of a Saturday or a Sunday
	// is taken on the weekend days known, and that of a working day on the working days (usualPick).
	usualBack = 14
	// usualMinSameDays is how many days of the same kind (the working days, the weekend days) must be known to take the
	// usual on them alone; else it is the median of the last 7 days.
	usualMinWorkDays, usualMinWeekendDays = 4, 2
	// usualMinHistory is how many days a series must be old, the day of the hour compared not counted, for the days of the
	// same kind to be used (8 days and a part of the 9th): younger, the rule is that of the 7 days.
	usualMinHistory = 9
	// usualMinDays is how many of the 7 days must have points for the reference to exist: a hole of a
	// day or two does not take it away.
	usualMinDays = 5
	// usualMinSlots is how many of the 12 slots of an hour must have a measure for the day to count for that
	// hour: a day whose collection ran for a quarter of the hour would give the mean of that quarter.
	usualMinSlots = 6
	// usualP95MinDays is how many of the 7 days must have points for the reading speed of a group to be
	// usual: a rule apart, the 95th percentile asks less than the median (it is a hypothesis, not a gauge).
	usualP95MinDays = 4
)

// Usual is the usual value of an object at an hour. Days is how many of the 7 days had points, whether
// the reference is known or not; Value means nothing when it is not known. Lo and Hi are the 2nd smallest and the 2nd
// largest of the means of the days (the extremes of one day are left out), known when Value is.
type Usual struct {
	Value  float64
	Lo, Hi float64
	Days   int
	Known  bool
	// Weekly says that the usual is the median of the days of the same kind (weekend or working) of the 14 days before; false:
	// of the last 7 days, the days of that kind being too few or the history too short.
	Weekly bool
}

// UsualHour is the usual value for the hour of the day that starts at Start (Unix seconds).
type UsualHour struct {
	Start int64
	Usual
}

// usualMetrics are the metrics of an agent that have a usual value: the four that follow the load of a broker
// (a p99 or a ratio of a pool would say nothing of it). Their value is already per second, kept in thousandths.
var usualMetrics = map[string]bool{"bytes_in": true, "bytes_out": true, "messages_in": true, "process_cpu": true, usualProduceMean: true}

// usualProduceMean is the metric of a broker that tells how long a write takes, in milliseconds (the worst minute of the
// slice of 5 minutes): a duration, so a delay for the usual (usualIsDelay).
const usualProduceMean = "produce_mean_ms"

// usualTopicRead asks for the usual of what the readers of a topic read together: no series is kept under this kind, it
// is made of those of group_commit (topicReadBand).
const usualTopicRead = "topic_read"

// usualIsRate says whether the usual value of a kind of series is the rate of a counter (true) or the
// value of a gauge (false); ok is false for a kind that has no usual value. A metric of a broker (key
// "<broker>|<metric>") has one for the four of usualMetrics, as a gauge.
func usualIsRate(kind, key string) (rate, ok bool) {
	switch kind {
	case collector.KindTopicEnd, collector.KindGroupCommit, usualTopicRead:
		return true, true
	case collector.KindGroupLag, collector.KindGroupTotal:
		return false, true
	case collector.KindGroupBehind:
		// the delay of a group, in seconds: a gauge
		return false, true
	case collector.KindBrokerEst:
		// what a broker takes in or gives out, estimated: a counter, its usual is the rate per second
		return true, true
	case collector.KindGroupPairBehind:
		// the delay of a pair group × topic, in seconds: a gauge
		return false, true
	case collector.KindBrokerMetric:
		_, name, found := strings.Cut(key, "|")
		return false, found && usualMetrics[name]
	}
	return false, false
}

// usualIsDelay says whether a series is a delay, in messages or in time (the time a write takes, for a broker). An
// incident can only make a delay rise, so its usual is a quiet day of the week, the second smallest of the means of
// the days (a median would take an incident of 4 days for the habit), and not the median.
func usualIsDelay(kind, key string) bool {
	switch kind {
	case collector.KindGroupLag, collector.KindGroupTotal, collector.KindGroupBehind, collector.KindGroupPairBehind:
		return true
	case collector.KindBrokerMetric:
		_, name, _ := strings.Cut(key, "|")
		return name == usualProduceMean
	}
	return false
}

// usualScale is the divisor of the integers of a kind of series: the metrics of the agents are kept in thousandths.
func usualScale(kind string) float64 {
	if kind == collector.KindBrokerMetric {
		return collector.MetricScale
	}
	return 1
}

// rateStream gives the rate per second of a counter from its points, in order: the rise of the total
// between two slots that follow each other, over their length. A hole (the slot before is missing), a fall (the
// topic was created again) and a slot seen again give no rate.
type rateStream struct {
	t, v int64
	has  bool
}

// next takes the point (t, v) and gives its rate; fresh is false for a point that is not after the last.
func (s *rateStream) next(t, v int64) (rate float64, ok, fresh bool) {
	if s.has && t <= s.t {
		return 0, false, false
	}
	if s.has && t-s.t == usualSlot && v >= s.v {
		rate, ok = float64(v-s.v)/float64(usualSlot), true
	}
	s.t, s.v, s.has = t, v, true
	return rate, ok, true
}

const usualSlot = int64(collector.StepAgg)

// localDay is the number of the local day of t (the days since the 1st of January 1970 on the wall clock of
// loc) and its hour.
func localDay(t int64, loc *time.Location) (day int64, hour int) {
	l := time.Unix(t, 0).In(loc)
	y, m, d := l.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix() / 86400, l.Hour()
}

// hourStart is the start of the local hour that holds t (Unix seconds).
func hourStart(t int64, loc *time.Location) int64 {
	l := time.Unix(t, 0).In(loc)
	return t - int64(l.Minute()*60+l.Second())
}

// usualAcc takes the points of one series, in time order, and keeps the mean of each local hour of the
// local days from 7 before the first instant asked to the last. A cell is 5 bytes of the float32 and the
// count: 25,000 series over 8 days are 24 MB, which is why only the hours are kept and not the points.
type usualAcc struct {
	loc  *time.Location
	rate bool
	low  bool  // the series is a delay (usualIsDelay)
	base int64 // the local day of the first cell
	days int
	sum  []float32 // by (day-base)*24+hour
	cnt  []uint8

	stream rateStream
	last   int64
	first  int64
	any    bool

	// The cell of the hour of the last point: the 12 slots of an hour are placed with one date calculation.
	curFrom, curTo int64
	cur            int
}

// newUsualAcc makes an accumulator for the instants from from to to, the series of a gauge or, with rate,
// of a counter. The points to be given are those from 7 days before from to to.
func newUsualAcc(from, to time.Time, loc *time.Location, rate bool) *usualAcc {
	d0, _ := localDay(from.Unix(), loc)
	d1, _ := localDay(to.Unix(), loc)
	a := &usualAcc{loc: loc, rate: rate, base: d0 - usualBack, days: int(d1-d0) + usualBack + 1}
	a.sum, a.cnt = make([]float32, a.days*24), make([]uint8, a.days*24)
	return a
}

// Add takes the point (t, v), t in Unix seconds on the grid of 5 minutes. Points that are not after the
// last, and those out of the days kept, are ignored.
func (a *usualAcc) Add(t, v int64) {
	if v == series.Missing || !a.fresh(t) {
		return
	}
	if !a.rate {
		a.put(t, float64(v))
		return
	}
	if rate, ok, _ := a.stream.next(t, v); ok {
		a.put(t, rate)
	}
}

// AddValue takes the measure x of the slot t of a series that is already a value (a rate summed over
// several series); only an accumulator of a gauge takes it.
func (a *usualAcc) AddValue(t int64, x float64) {
	if a.fresh(t) {
		a.put(t, x)
	}
}

// fresh says that a point at t is after the last, and notes it.
func (a *usualAcc) fresh(t int64) bool {
	if a.any && t <= a.last {
		return false
	}
	a.last = t
	if !a.any || t < a.first {
		a.first, a.any = t, true
	}
	return true
}

// put adds the measure x of the slot t to its hour.
func (a *usualAcc) put(t int64, x float64) {
	if t < a.curFrom || t >= a.curTo {
		a.curFrom = hourStart(t, a.loc)
		a.curTo = a.curFrom + 3600
		day, hour := localDay(t, a.loc)
		a.cur = int(day-a.base)*24 + hour
	}
	if a.cur < 0 || a.cur >= len(a.sum) {
		return
	}
	a.sum[a.cur] += float32(x)
	a.cnt[a.cur]++
}

// AddBlock takes the points of a block of the series of 5 minutes; a block at another step is left out.
func (a *usualAcc) AddBlock(b series.Block) {
	if b.Step != collector.StepAgg {
		return
	}
	for i, v := range b.Vals {
		a.Add(b.Start+int64(i)*int64(b.Step), v)
	}
}

// At gives the usual value for the hour of the day that holds the instant at.
func (a *usualAcc) At(at time.Time) Usual {
	day, hour := localDay(at.Unix(), a.loc)
	return a.usual(day, hour)
}

// localMidnight is the start of the local day (as localDay numbers it), in Unix seconds.
func localMidnight(day int64, loc *time.Location) int64 {
	u := time.Unix(day*86400, 0).UTC()
	return time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, loc).Unix()
}

// usual is the usual value of the hour of the local day: the series must hold the 7 days before that day
// (usualOldEnough).
func (a *usualAcc) usual(day int64, hour int) Usual {
	var means [usualBack]float64
	var has [usualBack]bool
	n := 0
	for k := int64(1); k <= usualBack; k++ {
		i := int(day-k-a.base)*24 + hour
		if i < 0 || i >= len(a.sum) || int(a.cnt[i]) < usualMinSlots {
			continue
		}
		means[k-1], has[k-1] = float64(a.sum[i])/float64(a.cnt[i]), true
		if k <= usualDays {
			n++
		}
	}
	u := Usual{Days: n}
	if n < usualMinDays || !a.any || !usualOldEnough(a.first, localMidnight(day-usualDays, a.loc)) {
		return u
	}
	old := a.any && usualOldEnough(a.first, localMidnight(day-usualMinHistory, a.loc))
	m, weekly := usualPick(usualKinds(day), means, has, old)
	n = len(m)
	slices.Sort(m)
	u.Value, u.Known, u.Weekly = m[n/2], true, weekly
	u.Lo, u.Hi = m[min(1, n-1)], m[max(n-2, 0)]
	if n < 4 {
		u.Lo, u.Hi = m[0], m[n-1]
	}
	if n%2 == 0 {
		u.Value = (m[n/2-1] + m[n/2]) / 2
	}
	if a.low {
		u.Value = m[min(1, n-1)]
	}
	return u
}

// Band gives the usual value of each local hour of [from, to), from the one that holds from: the band
// of a curve. An hour that is lived twice is given twice, with the same value.
func (a *usualAcc) Band(from, to time.Time) []UsualHour {
	var out []UsualHour
	for t := hourStart(from.Unix(), a.loc); t < to.Unix(); t += 3600 {
		out = append(out, UsualHour{Start: t, Usual: a.At(time.Unix(t, 0))})
	}
	return out
}

// usualOf gives the usual value at the instant at of the series made of the blocks, in time order.
func usualOf(blocks []series.Block, rate bool, at time.Time, loc *time.Location) Usual {
	a := newUsualAcc(at, at, loc, rate)
	for _, b := range blocks {
		a.AddBlock(b)
	}
	return a.At(at)
}

// usualBand gives the usual value of each hour of [from, to) of the series of a kind made of the blocks, in
// time order; the blocks must hold the 7 days before from.
func usualBand(kind, key string, blocks []series.Block, rate bool, from, to time.Time, loc *time.Location) []UsualHour {
	a := newUsualAcc(from, to, loc, rate)
	a.low = usualIsDelay(kind, key)
	for _, b := range blocks {
		a.AddBlock(b)
	}
	return a.Band(from, to)
}

// usualP95 gives the 95th percentile (nearest rank) of the rates per second of the counter made of the blocks,
// in time order, over the 7 local days before the day of at: the usual reading speed of a group, for the
// hypothesis of a catch-up. It is known when 4 of the 7 days have rates.
func usualP95(blocks []series.Block, at time.Time, loc *time.Location) Usual {
	today, _ := localDay(at.Unix(), loc)
	var s rateStream
	var rates []float64
	var seen uint8
	for _, b := range blocks {
		if b.Step != collector.StepAgg {
			continue
		}
		for i, v := range b.Vals {
			if v == series.Missing {
				continue
			}
			t := b.Start + int64(i)*int64(b.Step)
			rate, ok, _ := s.next(t, v)
			if !ok {
				continue
			}
			if d, _ := localDay(t, loc); today-d >= 1 && today-d <= usualDays {
				seen |= 1 << (today - d - 1)
				rates = append(rates, rate)
			}
		}
	}
	return p95Of(rates, seen)
}

// p95Of is the 95th percentile (nearest rank) of the rates, which came from the days of the bit mask seen,
// known when usualP95MinDays days have rates.
func p95Of[T float32 | float64](rates []T, seen uint8) Usual {
	u := Usual{Days: bits.OnesCount8(seen)}
	if u.Days < usualP95MinDays || len(rates) == 0 {
		return u
	}
	slices.Sort(rates)
	u.Value, u.Known = float64(rates[int(math.Ceil(0.95*float64(len(rates))))-1]), true
	return u
}
