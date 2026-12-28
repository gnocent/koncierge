package clusters

import (
	"testing"
	"time"
)

// weekLevels gives 100 on a working day and 70 on a Saturday or a Sunday, 70 too on Monday the 15th of June 2026 (a public
// holiday): the series of a topic that is 30% quieter on the weekend, from the 1st of June 2026 (a Monday) to the day before at.
func weekLevels(loc *time.Location, from int) func(t time.Time) (int64, bool) {
	return func(t time.Time) (int64, bool) {
		l := t.In(loc)
		if l.Month() != time.June || l.Day() < from {
			return 0, false
		}
		if w := l.Weekday(); w == time.Saturday || w == time.Sunday || l.Day() == 15 {
			return 70, true
		}
		return 100, true
	}
}

func weekUsual(t *testing.T, at time.Time, from int) (Usual, *usualRef) {
	t.Helper()
	loc := at.Location()
	a := newUsualAcc(at, at, loc, false)
	gaugeFeed(a, time.Date(2026, 6, 1, 0, 0, 0, 0, loc), at.Truncate(time.Hour), weekLevels(loc, from))
	end := at.Truncate(5 * time.Minute).Unix()
	w := newUsualWindows(at.Unix(), end, loc)
	win := newUsualWin(w, false)
	gaugeFeed(win, time.Date(2026, 6, 1, 0, 0, 0, 0, loc), time.Unix(end+1, 0), weekLevels(loc, from))
	return a.At(at), win.Ref()
}

// A topic that is 30% quieter on the weekend has a usual of the weekend on a Saturday, and a public holiday does not
// move the usual of a working day.
func TestTheUsualOfASaturdayIsTakenOnTheWeekendDays(t *testing.T) {
	loc := usualParis(t)
	band, ref := weekUsual(t, time.Date(2026, 6, 20, 14, 30, 0, 0, loc), 1) // a Saturday
	if !band.Known || !band.Weekly || !usualNear(band.Value, 70) {
		t.Errorf("band: %+v", band)
	}
	if ref == nil || ref.why != usualWhyNone || !ref.weekly || ref.val != 70 {
		t.Errorf("pass: %+v", ref)
	}
	band, ref = weekUsual(t, time.Date(2026, 6, 22, 14, 30, 0, 0, loc), 1) // the Monday after: 14 days hold one holiday
	if !band.Known || !band.Weekly || !usualNear(band.Value, 100) || ref == nil || !ref.weekly || ref.val != 100 {
		t.Errorf("a Monday: %+v %+v", band, ref)
	}
}

// With fewer than 8 days of history the usual is that of the last 7 days, and it says so.
func TestTheUsualOfAYoungSeriesStaysOnTheLast7Days(t *testing.T) {
	loc := usualParis(t)
	band, ref := weekUsual(t, time.Date(2026, 6, 20, 14, 30, 0, 0, loc), 13) // 7 days of history
	if !band.Known || band.Weekly || !usualNear(band.Value, 100) {
		t.Errorf("band: %+v", band)
	}
	if ref == nil || ref.why != usualWhyNone || ref.weekly || ref.val != 100 {
		t.Errorf("pass: %+v", ref)
	}
}
