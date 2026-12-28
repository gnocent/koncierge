package clusters

import (
	"slices"
	"time"

	"koncierge/internal/series"
)

// usualWindows are the windows of one pass: the last hour (the 12 slots up to the last slice that is over), what a
// figure is compared with the usual, and the same hour of each of the 7 days before, the day being the one of the
// wall clock of the zone (so a window at 8 h stays at 8 h across a change of the clocks). The usual of a figure is the
// median of the means of the 7 windows, and the last hour is the mean of the last window: they are of the same hour,
// whatever the minute at which the pass runs, and a series that rises or falls every day at the same time is not
// unusual for it. The two are kept by the pass: they do not depend on the hour of the request.
type usualWindows struct {
	// w is in time order: the hour 7 days before first, the last hour last.
	w [usualBack + 1]struct{ from, to int64 }
	// at is the instant of the pass.
	at int64
	// ref is the start of the local day 7 days before the one that the last hour starts in: a series that has
	// a point by then holds the whole of the 7 days (usualOldEnough).
	ref int64
	// ref8 is the same for 8 days: a series that has a point by then may take the usual on the days of the same kind.
	ref8 int64
	// kinds says which of the 14 days before the last hour are of its kind (usualKinds).
	kinds [usualBack]bool
	// readFrom is the first slot the pass must read: one slot before ref (the first rate of a counter), and
	// before the oldest window if a zone shifted it. The last hour of a pass just after midnight starts the
	// day before: that day is the one the 7 days are counted from.
	readFrom int64
}

// newUsualWindows makes the windows of the last hour ending at the slot to (Unix seconds), for a pass at the instant at.
func newUsualWindows(at, to int64, loc *time.Location) *usualWindows {
	u := &usualWindows{at: at}
	end := time.Unix(to, 0).In(loc)
	for k := 1; k <= usualBack; k++ {
		e := end.AddDate(0, 0, -k).Unix()
		u.w[usualBack-k] = struct{ from, to int64 }{e - 3599, e}
	}
	u.w[usualBack] = struct{ from, to int64 }{to - 3599, to}
	y, m, d := time.Unix(to-3599, 0).In(loc).Date()
	u.ref = time.Date(y, m, d-usualDays, 0, 0, 0, 0, loc).Unix()
	u.ref8 = time.Date(y, m, d-usualMinHistory, 0, 0, 0, 0, loc).Unix()
	day, _ := localDay(to-3599, loc)
	u.kinds = usualKinds(day)
	u.readFrom = min(u.ref, u.w[0].from) - usualSlot
	return u
}

// What an unknown usual is for: why a figure has no reference.
const (
	usualWhyNone    = iota // the usual is known
	usualWhyHistory        // the series is younger than the 7 days
	usualWhyDays           // fewer than usualMinDays of the 7 days have measures in the window
)

// usualRef is what a pass keeps of a series: the usual of the last hour, that hour's mean, and when the first is
// unknown, why.
type usualRef struct {
	val, now float32
	days     uint8  // how many of the 7 windows have measures (half the slots at least)
	age      uint16 // the age of the series, in days, when it is the reason
	why      uint8
	hasNow   bool
	// weekly: the usual is taken on the days of the same kind (usualPick).
	weekly bool
}

// usualWin takes the points of one series, in time order, and keeps the sum of the measures of each window.
type usualWin struct {
	w    *usualWindows
	rate bool
	low  bool // the series is a delay (usualIsDelay)
	// stream gives the rates of a counter.
	stream      rateStream
	first, last int64
	any         bool
	i           int // the window that the next point may fall in
	sum         [usualBack + 1]float32
	cnt         [usualBack + 1]uint8
}

func newUsualWin(w *usualWindows, rate bool) *usualWin { return &usualWin{w: w, rate: rate} }

// Add takes the point (t, v), t in Unix seconds on the grid of 5 minutes. A point that is not after the last is ignored.
func (a *usualWin) Add(t, v int64) {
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

// AddValue takes the measure x of the slot t of a series that is already a value (a rate summed over several
// series); only an accumulator of a gauge takes it.
func (a *usualWin) AddValue(t int64, x float64) {
	if a.fresh(t) {
		a.put(t, x)
	}
}

func (a *usualWin) fresh(t int64) bool {
	if a.any && t <= a.last {
		return false
	}
	a.last = t
	if !a.any {
		a.first, a.any = t, true
	}
	return true
}

func (a *usualWin) put(t int64, x float64) {
	for a.i < len(a.w.w) && t > a.w.w[a.i].to {
		a.i++
	}
	if a.i < len(a.w.w) && t >= a.w.w[a.i].from {
		a.sum[a.i] += float32(x)
		a.cnt[a.i]++
	}
}

// usualOldEnough says that a series whose first point is at first holds the 7 days before the local day that
// starts at dayStart: the days are those of the calendar and not 168 hours, a week that has a change of the clocks
// being 167 or 169 of them. A slot is allowed: a counter has no rate before its second point.
func usualOldEnough(first, dayStart int64) bool { return first <= dayStart+usualSlot }

// Now gives the mean of the measures of the last hour, when half of its slots have one.
func (a *usualWin) Now() (float64, bool) {
	n := a.cnt[usualBack]
	if n < usualMinSlots {
		return 0, false
	}
	return float64(a.sum[usualBack]) / float64(n), true
}

// Ref gives what the pass keeps: the usual of the last hour, the mean of the last hour; nil for a series that
// has no point at all.
func (a *usualWin) Ref() *usualRef {
	if !a.any {
		return nil
	}
	var means [usualBack]float64
	var has [usualBack]bool
	n := 0
	for k := 1; k <= usualBack; k++ {
		if i := usualBack - k; a.cnt[i] >= usualMinSlots {
			means[k-1], has[k-1] = float64(a.sum[i])/float64(a.cnt[i]), true
			if k <= usualDays {
				n++
			}
		}
	}
	r := &usualRef{days: uint8(n)}
	if v, ok := a.Now(); ok {
		r.now, r.hasNow = float32(v), true
	}
	switch {
	case !usualOldEnough(a.first, a.w.ref):
		r.why = usualWhyHistory
		r.age = uint16((a.w.at - a.first) / 86400)
	case n < usualMinDays:
		r.why = usualWhyDays
	default:
		m, weekly := usualPick(a.w.kinds, means, has, usualOldEnough(a.first, a.w.ref8))
		n = len(m)
		slices.Sort(m)
		v := m[n/2]
		if n%2 == 0 {
			v = (m[n/2-1] + m[n/2]) / 2
		}
		if a.low {
			v = m[min(1, n-1)]
		}
		r.val, r.weekly = float32(v), weekly
	}
	return r
}
