package clusters

import (
	"math"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/series"
)

// The usual value of an object is the median, over the 7 days before the day of an instant, of the
// mean of the same hour of the day, in the local time of the server. It is known when the series is at
// least 7 days old and 5 of the 7 days have points at that hour. These tests feed the accumulator the
// series of 5 minutes the collection keeps. The day of the instant is the 9th of June 2026.

func usualParis(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func usualNear(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

// usualDay is the local day n days after the 1st of June 2026 at 00:00.
func usualDay(loc *time.Location, n int) time.Time {
	return time.Date(2026, 6, 1+n, 0, 0, 0, 0, loc)
}

// usualAt is the 9th of June 2026 at 14:30 locally: the 7 days before are the 2nd to the 8th.
func usualAt(loc *time.Location) time.Time { return time.Date(2026, 6, 9, 14, 30, 0, 0, loc) }

// usualHourOf is the 9th of June 2026 at h:00 locally.
func usualHourOf(loc *time.Location, h int) time.Time { return time.Date(2026, 6, 9, h, 0, 0, 0, loc) }

func newAt(loc *time.Location, rate bool) *usualAcc {
	at := usualAt(loc)
	return newUsualAcc(at, at, loc, rate)
}

// usualFeeder is what takes the points of a series: the accumulator of the hours and the one of the windows.
type usualFeeder interface{ Add(t, v int64) }

// gaugeFeed gives the accumulator a point at each slot of [from, to) for which f has a value.
func gaugeFeed(a usualFeeder, from, to time.Time, f func(t time.Time) (int64, bool)) {
	for ts := from.Unix(); ts < to.Unix(); ts += usualSlot {
		if v, ok := f(time.Unix(ts, 0).UTC()); ok {
			a.Add(ts, v)
		}
	}
}

// counterFeed gives the points of a counter that rises by perSec(t) per second in the slot at t. A slot
// for which the second result is false has no point, but the counter goes on rising through it.
func counterFeed(a usualFeeder, from, to time.Time, perSec func(t time.Time) (int64, bool)) {
	var total int64 = 1_000_000
	for ts := from.Unix(); ts < to.Unix(); ts += usualSlot {
		rate, ok := perSec(time.Unix(ts, 0).UTC())
		total += rate * usualSlot
		if ok {
			a.Add(ts, total)
		}
	}
}

// byDay gives v(day index, local time) to the slots of the local days 1 to 9 of June 2026 (index 0 to 8).
func byDay(loc *time.Location, skip map[int]bool, v func(day int, t time.Time) int64) func(t time.Time) (int64, bool) {
	return func(t time.Time) (int64, bool) {
		l := t.In(loc)
		if l.Month() != time.June || l.Day() < 1 || l.Day() > 9 || skip[l.Day()-1] {
			return 0, false
		}
		return v(l.Day()-1, l), true
	}
}

func TestUsualIsTheMedianOfTheSameHourOverThe7DaysBefore(t *testing.T) {
	loc := usualParis(t)
	a := newAt(loc, false)
	// Each day has its own level at 14 h: 10 on the 2nd, 20 on the 3rd, ... 70 on the 8th; 15 h reads 1000.
	gaugeFeed(a, usualDay(loc, 0), usualDay(loc, 8), byDay(loc, nil, func(day int, l time.Time) int64 {
		if l.Hour() != 14 {
			return 1000
		}
		return int64(day) * 10
	}))
	if u := a.At(usualAt(loc)); !u.Known || u.Days != 7 || !usualNear(u.Value, 40) {
		t.Fatalf("usual = %+v, want 40 over 7 days", u)
	}
	if o := a.At(usualHourOf(loc, 15)); !o.Known || !usualNear(o.Value, 1000) {
		t.Fatalf("usual of 15 h = %+v, want 1000", o)
	}
}

func TestUsualTakesTheMeanOfTheHourOfEachDay(t *testing.T) {
	loc := usualParis(t)
	a := newAt(loc, false)
	// Within the hour the slots read 0, 10, ... 110: the mean of the hour is 55, every day.
	gaugeFeed(a, usualDay(loc, 0), usualDay(loc, 8), func(t time.Time) (int64, bool) {
		return int64(t.In(loc).Minute() / 5 * 10), true
	})
	if u := a.At(usualAt(loc)); !u.Known || !usualNear(u.Value, 55) {
		t.Fatalf("usual = %+v, want 55", u)
	}
}

func TestUsualLeavesOutTheDayOfTheInstantAndTheDaysBeforeTheWeek(t *testing.T) {
	loc := usualParis(t)
	a := newAt(loc, false)
	// The 1st (8 days before) and the 9th (the day of the instant) read 1,000,000; the 7 days between read 5.
	gaugeFeed(a, usualDay(loc, 0), usualDay(loc, 9), byDay(loc, nil, func(day int, _ time.Time) int64 {
		if day == 0 || day == 8 {
			return 1_000_000
		}
		return 5
	}))
	if u := a.At(usualAt(loc)); u.Days != 7 || !usualNear(u.Value, 5) {
		t.Fatalf("usual = %+v, want 5 over 7 days", u)
	}
}

func TestUsualNeedsASeriesOf7DaysAndSaysHowManyDaysThereAre(t *testing.T) {
	loc := usualParis(t)
	at := usualHourOf(loc, 14) // 7 days before: the 2nd of June at 14:00
	for _, tc := range []struct {
		name  string
		start time.Time
		days  int
		known bool
	}{
		{"8 days", usualDay(loc, 0), 7, true},
		// The 7 days are those of the calendar: the whole of the 7th day before (the 2nd of June) must be held, to the
		// slot (a counter has no rate before its second point). Not the 168 hours before the instant.
		{"from the midnight of the 7th day", usualDay(loc, 1), 7, true},
		{"from the midnight of the 7th day, a slot late", usualDay(loc, 1).Add(5 * time.Minute), 7, true},
		{"from the midnight of the 7th day, two slots late", usualDay(loc, 1).Add(10 * time.Minute), 7, false},
		{"from the 7th day at the hour of the instant", at.AddDate(0, 0, -7), 7, false},
		{"6 days", usualDay(loc, 2), 6, false},
		{"4 days", usualDay(loc, 4), 4, false},
		{"1 day", usualDay(loc, 7), 1, false},
	} {
		a := newAt(loc, false)
		gaugeFeed(a, tc.start, usualDay(loc, 8), func(time.Time) (int64, bool) { return 7, true })
		u := a.At(at)
		if u.Days != tc.days || u.Known != tc.known {
			t.Errorf("%s: usual = %+v, want Days %d Known %v", tc.name, u, tc.days, tc.known)
		}
		if tc.known && !usualNear(u.Value, 7) {
			t.Errorf("%s: value %v, want 7", tc.name, u.Value)
		}
	}
	// No point at all.
	if u := newAt(loc, false).At(at); u.Days != 0 || u.Known {
		t.Errorf("empty: usual = %+v", u)
	}
}

func TestUsualNeeds5DaysOfTheSevenWithPoints(t *testing.T) {
	loc := usualParis(t)
	for _, tc := range []struct {
		skip  map[int]bool // day indexes (0 is the 1st) without points
		days  int
		known bool
	}{
		{nil, 7, true},
		{map[int]bool{2: true}, 6, true},
		{map[int]bool{2: true, 5: true}, 5, true},
		{map[int]bool{2: true, 5: true, 6: true}, 4, false},
		{map[int]bool{1: true, 2: true, 3: true, 4: true, 5: true}, 2, false},
	} {
		a := newAt(loc, false)
		gaugeFeed(a, usualDay(loc, 0), usualDay(loc, 8), byDay(loc, tc.skip, func(int, time.Time) int64 { return 7 }))
		if u := a.At(usualAt(loc)); u.Days != tc.days || u.Known != tc.known {
			t.Errorf("without %v: usual = %+v, want Days %d Known %v", tc.skip, u, tc.days, tc.known)
		}
	}
}

func TestUsualOfAnEvenNumberOfDaysIsTheMeanOfTheTwoInTheMiddle(t *testing.T) {
	loc := usualParis(t)
	a := newAt(loc, false)
	// The 2nd has no point: 6 days, the 3rd to the 8th, read 20, 30 ... 70; the middle ones are 40 and 50.
	gaugeFeed(a, usualDay(loc, 0), usualDay(loc, 8), byDay(loc, map[int]bool{1: true}, func(day int, _ time.Time) int64 { return int64(day) * 10 }))
	if u := a.At(usualAt(loc)); u.Days != 6 || !usualNear(u.Value, 45) {
		t.Fatalf("usual = %+v, want 45 over 6 days", u)
	}
}

func TestUsualIsNotMovedByADayOfOutage(t *testing.T) {
	loc := usualParis(t)
	a := newAt(loc, false)
	gaugeFeed(a, usualDay(loc, 0), usualDay(loc, 8), byDay(loc, nil, func(day int, _ time.Time) int64 {
		if day == 4 {
			return 900_000 // an incident
		}
		return 100
	}))
	if u := a.At(usualAt(loc)); !usualNear(u.Value, 100) {
		t.Fatalf("usual = %+v, want the median 100", u)
	}
}

func TestUsualDoesNotCountAnHourWithoutPointAsADay(t *testing.T) {
	loc := usualParis(t)
	a := newAt(loc, false)
	// The collection was down on the 5th between 13:30 and 15:30: no point at 14 h that day.
	down := time.Date(2026, 6, 5, 13, 30, 0, 0, loc)
	gaugeFeed(a, usualDay(loc, 0), usualDay(loc, 8), func(t time.Time) (int64, bool) {
		if !t.Before(down) && t.Before(down.Add(2*time.Hour)) {
			return 0, false
		}
		return int64(t.In(loc).Day()) * 10, true
	})
	if u := a.At(usualAt(loc)); u.Days != 6 || !u.Known {
		t.Fatalf("usual of 14 h = %+v, want 6 days (the 5th has none at 14 h)", u)
	}
	// 15 h has points from 15:30 on the 5th: it counts that day.
	if u := a.At(usualHourOf(loc, 15)); u.Days != 7 {
		t.Fatalf("usual of 15 h = %+v, want 7 days", u)
	}
}

func TestUsualCountsADayOnlyWhenHalfTheSlotsOfTheHourHaveAMeasure(t *testing.T) {
	loc := usualParis(t)
	for _, tc := range []struct {
		slots int // slots of 14 h with a measure on the 5th
		days  int
	}{{1, 6}, {5, 6}, {6, 7}, {12, 7}} {
		a := newAt(loc, false)
		gaugeFeed(a, usualDay(loc, 0), usualDay(loc, 8), func(t time.Time) (int64, bool) {
			l := t.In(loc)
			if l.Day() == 5 && l.Hour() == 14 && l.Minute()/5 >= tc.slots {
				return 0, false
			}
			return 40, true
		})
		if u := a.At(usualAt(loc)); u.Days != tc.days || !usualNear(u.Value, 40) {
			t.Errorf("%d slots on the 5th: usual = %+v, want 40 over %d days", tc.slots, u, tc.days)
		}
	}
}

func TestUsualAddValueTakesAMeasureThatIsAlreadyAValue(t *testing.T) {
	loc := usualParis(t)
	a := newAt(loc, false)
	for ts := usualDay(loc, 0).Unix(); ts < usualDay(loc, 8).Unix(); ts += usualSlot {
		a.AddValue(ts, 0.25+float64(time.Unix(ts, 0).In(loc).Day()))
		a.AddValue(ts, 99) // seen again
	}
	if u := a.At(usualAt(loc)); !u.Known || !usualNear(u.Value, 5.25) {
		t.Fatalf("usual = %+v, want 5.25 (the median of 2.25 to 8.25)", u)
	}
}

func TestUsualNowIsTheMeanOfTheLastHour(t *testing.T) {
	loc := usualParis(t)
	at := usualAt(loc)
	to := at.Unix() - usualSlot // the last slot that is over
	for _, tc := range []struct {
		name string
		from time.Time // the series stops at to; it begins here
		ok   bool
		want float64
	}{
		{"a whole hour", usualDay(loc, 0), true, 0},
		{"a hole in the hour", usualDay(loc, 0), true, 0},
		{"a quarter of the hour", time.Unix(to-3*usualSlot, 0), false, 0},
	} {
		a := newUsualWin(newUsualWindows(at.Unix(), to, loc), false)
		// The slots of the last hour read 0, 10 ... 110, the oldest first.
		gaugeFeed(a, tc.from, time.Unix(to+1, 0), func(t time.Time) (int64, bool) {
			i := (t.Unix() - (to - 11*usualSlot)) / usualSlot
			if tc.name == "a hole in the hour" && i >= 6 && i < 9 {
				return 0, false
			}
			if i < 0 {
				return 1000, true
			}
			return i * 10, true
		})
		got, ok := a.Now()
		want := 55.0
		if tc.name == "a hole in the hour" {
			want = (0 + 10 + 20 + 30 + 40 + 50 + 90 + 100 + 110) / 9.0
		}
		if ok != tc.ok || (ok && !usualNear(got, want)) {
			t.Errorf("%s: Now = %v, %v; want %v, %v", tc.name, got, ok, want, tc.ok)
		}
	}
	// A counter: the mean of the rates of the last hour.
	c := newUsualWin(newUsualWindows(at.Unix(), to, loc), true)
	counterFeed(c, usualDay(loc, 6), time.Unix(to+1, 0), func(time.Time) (int64, bool) { return 30, true })
	if got, ok := c.Now(); !ok || !usualNear(got, 30) {
		t.Errorf("counter: Now = %v, %v; want 30", got, ok)
	}
}

func TestUsualGivesTheUsualOfEachHourOfTheDay(t *testing.T) {
	loc := usualParis(t)
	a := newAt(loc, false)
	gaugeFeed(a, usualDay(loc, 0), usualDay(loc, 8), func(t time.Time) (int64, bool) {
		return int64(t.In(loc).Hour()) * 100, true
	})
	for h := 0; h < 24; h++ {
		if u := a.At(usualHourOf(loc, h)); !u.Known || u.Days != 7 || !usualNear(u.Value, float64(h)*100) {
			t.Errorf("hour %d = %+v, want %d", h, u, h*100)
		}
	}
}

func TestUsualReadsTheHourInTheLocalTimeOfTheServer(t *testing.T) {
	paris := usualParis(t)
	at := usualAt(paris) // 14:30 in Paris (UTC+2 in June), 12:30 in UTC
	// The level depends on the hour in Paris: 14 h reads 200, 12 h reads 300.
	feed := func(a *usualAcc) {
		gaugeFeed(a, usualDay(paris, 0), usualDay(paris, 8), func(t time.Time) (int64, bool) {
			switch t.In(paris).Hour() {
			case 14:
				return 200, true
			case 12:
				return 300, true
			}
			return 0, true
		})
	}
	a := newUsualAcc(at, at, paris, false)
	feed(a)
	if u := a.At(at); !usualNear(u.Value, 200) {
		t.Fatalf("Paris: usual = %+v, want 200", u)
	}
	// With the clocks of UTC the instant is 12:30: the hour 12 of UTC is the hour 14 of Paris, which reads 200;
	// the hour 12 of Paris is the hour 10 of UTC.
	u := newUsualAcc(at, at, time.UTC, false)
	feed(u)
	if got := u.At(at); !usualNear(got.Value, 200) {
		t.Fatalf("UTC: usual of 12:30 UTC = %+v, want 200", got)
	}
	if got := u.At(time.Date(2026, 6, 9, 10, 0, 0, 0, time.UTC)); !usualNear(got.Value, 300) {
		t.Fatalf("UTC: usual of 10 h UTC (12 h Paris) = %+v, want 300", got)
	}
}

func TestUsualSkipsTheSameSlotSeenTwiceAndTheMissing(t *testing.T) {
	loc := usualParis(t)
	a := newAt(loc, false)
	gaugeFeed(a, usualDay(loc, 0), usualDay(loc, 3).Add(14*time.Hour), func(time.Time) (int64, bool) { return 10, true })
	for ts := usualDay(loc, 3).Add(14 * time.Hour).Unix(); ts < usualDay(loc, 3).Add(15*time.Hour).Unix(); ts += usualSlot {
		a.Add(ts, 10)
		a.Add(ts, 10_000_000) // seen again: ignored
		a.Add(ts+usualSlot, series.Missing)
	}
	gaugeFeed(a, usualDay(loc, 3).Add(15*time.Hour), usualDay(loc, 8), func(time.Time) (int64, bool) { return 10, true })
	if u := a.At(usualAt(loc)); !usualNear(u.Value, 10) {
		t.Fatalf("usual = %+v, want 10", u)
	}
}

func TestUsualOfAGaugeAtZeroIsKnown(t *testing.T) {
	loc := usualParis(t)
	a := newAt(loc, false)
	gaugeFeed(a, usualDay(loc, 0), usualDay(loc, 8), func(time.Time) (int64, bool) { return 0, true })
	if u := a.At(usualAt(loc)); !u.Known || u.Value != 0 || u.Days != 7 {
		t.Fatalf("usual = %+v, want known, 0, 7 days", u)
	}
}

func TestUsualOfACounterIsItsRatePerSecond(t *testing.T) {
	loc := usualParis(t)
	a := newAt(loc, true)
	// A rate of 10 per second on the 2nd, 20 on the 3rd ... 70 on the 8th: the median is 40 per second.
	counterFeed(a, usualDay(loc, 0), usualDay(loc, 8), func(t time.Time) (int64, bool) {
		return int64(t.In(loc).Day()-1) * 10, true
	})
	if u := a.At(usualAt(loc)); !u.Known || u.Days != 7 || !usualNear(u.Value, 40) {
		t.Fatalf("usual = %+v, want 40 per second over 7 days", u)
	}
}

func TestUsualOfACounterIgnoresAFallAndAHole(t *testing.T) {
	loc := usualParis(t)
	a := newAt(loc, true)
	hole := time.Date(2026, 6, 4, 14, 20, 0, 0, loc)
	var total int64 = 5_000_000
	for ts := usualDay(loc, 0).Unix(); ts < usualDay(loc, 8).Unix(); ts += usualSlot {
		total += 10 * usualSlot // 10 per second, always
		at := time.Unix(ts, 0)
		if at.Equal(hole) || at.Equal(hole.Add(5*time.Minute)) {
			continue // two slots without point: the next one would read 15 minutes of rise over one slot
		}
		if at.Equal(time.Date(2026, 6, 6, 14, 30, 0, 0, loc)) {
			total = 100 // the topic is created again: a fall, no rate
		}
		a.Add(ts, total)
	}
	if u := a.At(usualAt(loc)); !u.Known || u.Days != 7 || !usualNear(u.Value, 10) {
		t.Fatalf("usual = %+v, want 10 per second over 7 days", u)
	}
}

func TestUsualOfACounterNeedsTwoConsecutiveSlotsForARate(t *testing.T) {
	loc := usualParis(t)
	a := newAt(loc, true)
	// One point in the hour on each day, the slot before is missing: no rate, so no day.
	for d := 0; d < 8; d++ {
		a.Add(usualDay(loc, d).Add(14*time.Hour+10*time.Minute).Unix(), int64(d+1)*1000)
	}
	if u := a.At(usualAt(loc)); u.Days != 0 || u.Known {
		t.Fatalf("usual = %+v, want no day", u)
	}
}

func TestUsualOfACounterAtRest(t *testing.T) {
	loc := usualParis(t)
	a := newAt(loc, true)
	counterFeed(a, usualDay(loc, 0), usualDay(loc, 8), func(time.Time) (int64, bool) { return 0, true })
	if u := a.At(usualAt(loc)); !u.Known || u.Value != 0 || u.Days != 7 {
		t.Fatalf("usual = %+v, want known, 0 per second", u)
	}
}

func TestUsualSkipsTheNightTheClocksGoForward(t *testing.T) {
	loc := usualParis(t)
	// 29 March 2026: at 02:00 the clocks go to 03:00, there is no 2 h that day.
	at := time.Date(2026, 4, 3, 12, 0, 0, 0, loc)
	a := newUsualAcc(at, at, loc, false)
	gaugeFeed(a, time.Date(2026, 3, 26, 0, 0, 0, 0, loc), time.Date(2026, 4, 3, 0, 0, 0, 0, loc),
		func(time.Time) (int64, bool) { return 10, true })
	hour := func(h int) Usual { return a.At(time.Date(2026, 4, 3, h, 0, 0, 0, loc)) }
	if u := hour(2); u.Days != 6 || !u.Known || !usualNear(u.Value, 10) {
		t.Fatalf("usual of 2 h = %+v, want 6 days (no 2 h on the 29th)", u)
	}
	if u := hour(3); u.Days != 7 {
		t.Fatalf("usual of 3 h = %+v, want 7 days", u)
	}
	if u := hour(1); u.Days != 7 {
		t.Fatalf("usual of 1 h = %+v, want 7 days", u)
	}
}

func TestUsualTakesBothPassesOfTheHourTheClocksGoBack(t *testing.T) {
	loc := usualParis(t)
	// 25 October 2026: at 03:00 the clocks go back to 02:00, the 2 h of that day is lived twice.
	at := time.Date(2026, 10, 30, 12, 0, 0, 0, loc)
	a := newUsualAcc(at, at, loc, false)
	from, to := time.Date(2026, 10, 22, 0, 0, 0, 0, loc), time.Date(2026, 10, 30, 0, 0, 0, 0, loc)
	// The six other days read 1, 2, 3, 50, 60, 70 at 2 h; the 25th reads 10 in the first pass, 30 in the second.
	level := map[int]int64{23: 1, 24: 2, 26: 3, 27: 50, 28: 60, 29: 70}
	firstPass := time.Date(2026, 10, 25, 0, 0, 0, 0, time.UTC).In(loc) // 02:00 summer time, the first of the two
	if _, off := firstPass.Zone(); off != 2*3600 {
		t.Fatalf("fixture: the first 2 h of the 25th is at offset %d", off)
	}
	gaugeFeed(a, from, to, func(t time.Time) (int64, bool) {
		l := t.In(loc)
		if l.Hour() != 2 {
			return 0, true
		}
		if l.Day() == 25 {
			if t.Before(firstPass.Add(time.Hour)) {
				return 10, true
			}
			return 30, true
		}
		return level[l.Day()], true
	})
	if u := a.At(time.Date(2026, 10, 30, 2, 0, 0, 0, loc)); u.Days != 7 || !usualNear(u.Value, 20) {
		t.Fatalf("usual of 2 h = %+v, want 20 (10 and 30 make 20 on the 25th; median of 1, 2, 3, 20, 50, 60, 70)", u)
	}
}

func TestUsualAssignsASlotToTheLocalDayNotTheDayInUTC(t *testing.T) {
	loc := usualParis(t)
	// 00:30 local on the 9th is 22:30 UTC on the 8th: the 7 days before are the 2nd to the 8th local.
	at := time.Date(2026, 6, 9, 0, 30, 0, 0, loc)
	a := newUsualAcc(at, at, loc, false)
	gaugeFeed(a, usualDay(loc, 0), usualDay(loc, 8), func(t time.Time) (int64, bool) {
		return int64(t.In(loc).Day()), true // the day of the month, local
	})
	if u := a.At(at); u.Days != 7 || !usualNear(u.Value, 5) {
		t.Fatalf("usual of 0 h = %+v, want 5 (median of 2..8) over 7 days", u)
	}
}

func usualBlocks(loc *time.Location, level func(day int, h int) int64) []series.Block {
	var blocks []series.Block
	for n := 0; n < 9; n++ {
		day := usualDay(loc, n)
		b := series.Block{Start: day.Unix(), Step: collector.StepAgg, Vals: make([]int64, 24*12)}
		for i := range b.Vals {
			l := time.Unix(b.Start+int64(i)*usualSlot, 0).In(loc)
			b.Vals[i] = level(n, l.Hour())
		}
		blocks = append(blocks, b)
	}
	return blocks
}

func TestUsualOfBlocksFeedsTheSeriesAsTheStoreGivesThem(t *testing.T) {
	loc := usualParis(t)
	blocks := usualBlocks(loc, func(day, h int) int64 {
		if h == 14 {
			return int64(day+1) * 10
		}
		return series.Missing
	})
	// A block at another step is not a series of 5 minutes: it is left out.
	blocks = append(blocks, series.Block{Start: usualDay(loc, 3).Unix(), Step: 60, Vals: []int64{9_999_999, 9_999_999}})
	// 14 h of the 1st to the 9th reads 10 to 90: the 7 days before the 9th are the 2nd to the 8th, 20 to 80, median 50.
	if u := usualOf(blocks, false, usualAt(loc), loc); !u.Known || u.Days != 7 || !usualNear(u.Value, 50) {
		t.Fatalf("usual = %+v, want 50 over 7 days", u)
	}
}

func TestUsualBandGivesTheMedianOfEveryHourOfTheWindow(t *testing.T) {
	loc := usualParis(t)
	// The value is the day of the month, at every hour; the series goes up to the end of the 9th.
	blocks := usualBlocks(loc, func(day, _ int) int64 { return int64(day + 1) })
	from, to := time.Date(2026, 6, 9, 0, 0, 0, 0, loc), time.Date(2026, 6, 11, 0, 0, 0, 0, loc)
	band := usualBand("", "", blocks, false, from, to, loc)
	if len(band) != 48 {
		t.Fatalf("%d hours, want 48", len(band))
	}
	for i, h := range band {
		if h.Start != from.Unix()+int64(i)*3600 {
			t.Fatalf("hour %d starts at %d, want %d", i, h.Start, from.Unix()+int64(i)*3600)
		}
		// The 9th (a Tuesday, a series of 8 days: the rule of the 7 days): the 2nd to the 8th, median 5. The 10th, a Wednesday of
		// a series of 9 days: the working days of the 9 days, 1st to 5th, 8th and 9th, median 4.
		want := 5.0
		if i >= 24 {
			want = 4
		}
		if !h.Known || h.Days != 7 || !usualNear(h.Value, want) {
			t.Fatalf("hour %d = %+v, want %v over 7 days", i, h, want)
		}
	}
}

func TestUsualBandStartsAtTheHourOfTheStartAndSaysWhenThereIsNoReferenceYet(t *testing.T) {
	loc := usualParis(t)
	blocks := usualBlocks(loc, func(day, _ int) int64 { return int64(day + 1) })
	// The 5th at 14:30: the series begins the 1st, 4 days before it. The first hour is 14 h.
	band := usualBand("", "", blocks, false, time.Date(2026, 6, 5, 14, 30, 0, 0, loc), time.Date(2026, 6, 5, 16, 0, 0, 0, loc), loc)
	if len(band) != 2 || band[0].Start != time.Date(2026, 6, 5, 14, 0, 0, 0, loc).Unix() {
		t.Fatalf("band = %+v, want the hours 14 and 15", band)
	}
	for _, h := range band {
		if h.Known || h.Days != 4 {
			t.Fatalf("hour = %+v, want 4 days and no reference (the series is 4 days old)", h)
		}
	}
	if got := usualBand("", "", blocks, false, usualHourOf(loc, 14), usualHourOf(loc, 14), loc); len(got) != 0 {
		t.Fatalf("an empty window gives %+v", got)
	}
}

func TestUsualBandCountsTheHoursOfTheNightsTheClocksChange(t *testing.T) {
	loc := usualParis(t)
	mk := func(from time.Time) []series.Block {
		var blocks []series.Block
		for d := from.AddDate(0, 0, -9); d.Before(from.AddDate(0, 0, 2)); d = d.AddDate(0, 0, 1) {
			start := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, loc).Unix()
			vals := make([]int64, 25*12)
			for i := range vals {
				vals[i] = 10
			}
			blocks = append(blocks, series.Block{Start: start, Step: collector.StepAgg, Vals: vals})
		}
		return blocks
	}
	for _, tc := range []struct {
		day   time.Time
		hours int
	}{
		{time.Date(2026, 3, 29, 0, 0, 0, 0, loc), 23},
		{time.Date(2026, 10, 25, 0, 0, 0, 0, loc), 25},
		{time.Date(2026, 6, 10, 0, 0, 0, 0, loc), 24},
	} {
		band := usualBand("", "", mk(tc.day), false, tc.day, tc.day.AddDate(0, 0, 1), loc)
		if len(band) != tc.hours {
			t.Errorf("%s: %d hours, want %d", tc.day.Format("2006-01-02"), len(band), tc.hours)
		}
	}
}

func TestUsualP95IsTheNearestRankOfTheRatesOfThe7DaysBefore(t *testing.T) {
	loc := usualParis(t)
	// On each of 4 days, 6 points a slot apart give 5 rates: the rates 1 to 20 per second in all.
	build := func(days ...int) []series.Block {
		var blocks []series.Block
		var total int64
		k := int64(0)
		for _, d := range days {
			b := series.Block{Start: usualDay(loc, d-1).Add(10 * time.Hour).Unix(), Step: collector.StepAgg, Vals: make([]int64, 6)}
			for i := range b.Vals {
				if i > 0 {
					k++
					total += k * usualSlot
				}
				b.Vals[i] = total
			}
			blocks = append(blocks, b)
		}
		return blocks
	}
	// The 5th to the 8th are in the 7 days before the 9th.
	if u := usualP95(build(5, 6, 7, 8), usualAt(loc), loc); !u.Known || u.Days != 4 || !usualNear(u.Value, 19) {
		t.Fatalf("p95 = %+v, want 19 over 4 days (the 19th of 20 rates)", u)
	}
	// Three days are too few; the 1st (8 days before) and the 9th (the day of the instant) are not counted.
	if u := usualP95(build(1, 6, 7, 8, 9), usualAt(loc), loc); u.Known || u.Days != 3 {
		t.Fatalf("p95 = %+v, want 3 days and no reference", u)
	}
	if u := usualP95(nil, usualAt(loc), loc); u.Known || u.Days != 0 {
		t.Fatalf("p95 of nothing = %+v", u)
	}
}

func TestUsualP95IgnoresAFallAndAHole(t *testing.T) {
	loc := usualParis(t)
	var blocks []series.Block
	for d := 2; d <= 8; d++ {
		b := series.Block{Start: usualDay(loc, d-1).Unix(), Step: collector.StepAgg, Vals: make([]int64, 288)}
		for i := range b.Vals {
			b.Vals[i] = int64(i) * 10 * usualSlot // 10 per second
			if d == 4 && i == 100 {
				b.Vals[i] = series.Missing // a hole: the next slot has no rate
			}
			if d == 6 && i == 200 {
				b.Vals[i] = 5 // a fall
			}
		}
		blocks = append(blocks, b)
	}
	if u := usualP95(blocks, usualAt(loc), loc); !u.Known || u.Days != 7 || !usualNear(u.Value, 10) {
		t.Fatalf("p95 = %+v, want 10 per second over 7 days", u)
	}
}

func TestUsualRateOrValueByKind(t *testing.T) {
	for kind, rate := range map[string]bool{
		collector.KindTopicEnd:    true,
		collector.KindGroupCommit: true,
		collector.KindGroupLag:    false,
		collector.KindGroupTotal:  false,
		collector.KindGroupBehind: false,
		collector.KindBrokerEst:   true,
	} {
		if got, ok := usualIsRate(kind, ""); !ok || got != rate {
			t.Errorf("usualIsRate(%q) = %v, %v; want %v, true", kind, got, ok, rate)
		}
	}
	if _, ok := usualIsRate(collector.KindHostMetric, "1|bytes_in"); ok {
		t.Error("a host metric has no usual value")
	}
	// the metrics of a broker: the four of the load, as gauges; a p99 or a key without a metric is refused
	for _, name := range []string{"bytes_in", "bytes_out", "messages_in", "process_cpu", "produce_mean_ms"} {
		if rate, ok := usualIsRate(collector.KindBrokerMetric, "3|"+name); !ok || rate {
			t.Errorf("%s: rate %v, ok %v", name, rate, ok)
		}
	}
	for _, key := range []string{"3|produce_p99_ms", "3|heap_used_bytes", "bytes_in", ""} {
		if _, ok := usualIsRate(collector.KindBrokerMetric, key); ok {
			t.Errorf("%q has no usual value", key)
		}
	}
}

func TestUsualOfASeriesOf7CalendarDaysIsKnownInTheWeekOfAChangeOfTheClocks(t *testing.T) {
	loc := usualParis(t)
	// The 5th of April 2026 at 00:30 is 167 hours and a half after the midnight of the 29th of March (the day the clocks
	// went forward): a series that begins at that midnight holds 7 days of the calendar, and not 168 hours.
	at := time.Date(2026, 4, 5, 0, 30, 0, 0, loc)
	a := newUsualAcc(at, at, loc, false)
	gaugeFeed(a, time.Date(2026, 3, 29, 0, 0, 0, 0, loc), time.Date(2026, 4, 5, 0, 0, 0, 0, loc), func(time.Time) (int64, bool) { return 7, true })
	if u := a.At(at); !u.Known || u.Days != 7 || !usualNear(u.Value, 7) {
		t.Fatalf("usual = %+v, want 7 over 7 days", u)
	}
}

func TestUsualGivesTheSecondSmallestAndSecondLargestMeanOfTheDays(t *testing.T) {
	loc := usualParis(t)
	for _, tc := range []struct {
		skip   map[int]bool // day indexes without points
		days   int
		known  bool
		lo, hi float64
	}{
		// The 2nd to the 8th of June read 10, 20 ... 70.
		{nil, 7, true, 20, 60},
		{map[int]bool{1: true}, 6, true, 30, 60},
		{map[int]bool{1: true, 2: true}, 5, true, 40, 60},
		{map[int]bool{1: true, 2: true, 3: true}, 4, false, 0, 0},
	} {
		a := newAt(loc, false)
		gaugeFeed(a, usualDay(loc, 0), usualDay(loc, 8), byDay(loc, tc.skip, func(day int, _ time.Time) int64 { return int64(day) * 10 }))
		u := a.At(usualAt(loc))
		if u.Days != tc.days || u.Known != tc.known || !usualNear(u.Lo, tc.lo) || !usualNear(u.Hi, tc.hi) {
			t.Errorf("without %v: usual = %+v, want %d days, known %v, lo %v, hi %v", tc.skip, u, tc.days, tc.known, tc.lo, tc.hi)
		}
	}
}

func TestUsualIsAGaugeForAGroupPairBehind(t *testing.T) {
	if rate, ok := usualIsRate(collector.KindGroupPairBehind, "g|t"); !ok || rate {
		t.Errorf("usualIsRate = %v, %v; want a gauge", rate, ok)
	}
}

// The usual of a delay is a quiet day of the week, the second smallest of the means of the days: an
// incident can only make a delay rise. A rate keeps the median.
func TestUsualOfADelayIsAQuietDay(t *testing.T) {
	loc := usualParis(t)
	at := usualAt(loc)
	to := at.Unix() - usualSlot
	means := [usualDays]float64{0, 1_400_000, 69_600_000, 89_200_000, 65_800_000, 31_300_000, 0}
	for _, tc := range []struct {
		kind string
		want float64
	}{
		{collector.KindGroupLag, 0},
		{collector.KindGroupTotal, 0},
		{collector.KindGroupBehind, 0},
		{collector.KindGroupPairBehind, 0},
		{collector.KindTopicEnd, 31_300_000},
	} {
		w := newUsualWindows(at.Unix(), to, loc)
		list := newUsualWin(w, false)
		list.low = usualIsDelay(tc.kind, "")
		curve := newUsualAcc(at, at, loc, false)
		curve.low = usualIsDelay(tc.kind, "")
		// a series that has its 7 days: a point before the first window
		list.AddValue(w.ref, 0)
		curve.AddValue(w.ref, 0)
		for i, m := range means {
			for ts := w.w[usualBack-usualDays+i].from; ts <= w.w[usualBack-usualDays+i].to; ts++ {
				if ts%usualSlot == 0 {
					list.AddValue(ts, m)
					day := time.Unix(ts, 0).In(loc)
					curve.AddValue(ts, means[day.Day()-at.Day()+usualDays])
				}
			}
		}
		if r := list.Ref(); r.why != usualWhyNone || !usualNear(float64(r.val), tc.want) {
			t.Errorf("%s: list = %v (why %d), want %v", tc.kind, r.val, r.why, tc.want)
		}
		if u := curve.At(at); !u.Known || !usualNear(u.Value, tc.want) {
			t.Errorf("%s: curve = %+v, want %v", tc.kind, u, tc.want)
		}
	}
}

// The list of the groups (Ref) and the band behind a curve (usualBand) tell the same usual of one series.
func TestUsualOfTheListAndOfTheBandAgree(t *testing.T) {
	loc := usualParis(t)
	at := usualAt(loc)
	hour := usualHourOf(loc, 14)
	// The 2nd to the 8th at 14 h: 10, 900, 800, 700, 600, 500, 20. Median 600, second smallest 20.
	means := map[int]int64{1: 10, 2: 900, 3: 800, 4: 700, 5: 600, 6: 500, 7: 20}
	blocks := usualBlocks(loc, func(day, _ int) int64 { return means[day] })
	for _, tc := range []struct {
		kind string
		want float64
	}{{collector.KindGroupTotal, 20}, {collector.KindGroupBehind, 20}, {"", 600}} {
		band := usualBand(tc.kind, "", blocks, false, hour, hour.Add(time.Hour), loc)
		if len(band) != 1 || !band[0].Known || !usualNear(band[0].Value, tc.want) {
			t.Errorf("%q: band = %+v, want %v", tc.kind, band, tc.want)
		}
		w := newUsualWindows(at.Unix(), at.Unix()-usualSlot, loc)
		list := newUsualWin(w, false)
		list.low = usualIsDelay(tc.kind, "")
		for _, b := range blocks {
			for i, v := range b.Vals {
				list.Add(b.Start+int64(i)*usualSlot, v)
			}
		}
		if r := list.Ref(); r.why != usualWhyNone || !usualNear(float64(r.val), tc.want) {
			t.Errorf("%q: list = %v (why %d), want %v", tc.kind, r.val, r.why, tc.want)
		}
	}
}
