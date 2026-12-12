package clusters

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"koncierge/internal/series"
)

// A block of the counter from `from`, one slot each 5 minutes, rising by perSlot (a function of the slot).
func counter(from time.Time, slots int, f func(i int, t time.Time) int64) series.Block {
	b := series.Block{Start: from.Unix(), Step: 300, Vals: make([]int64, slots)}
	var v int64
	for i := range b.Vals {
		v += f(i, from.Add(time.Duration(i)*5*time.Minute))
		b.Vals[i] = v
	}
	return b
}

func TestProfileDaysMedianAndTheDayInProgress(t *testing.T) {
	loc := time.UTC
	from := time.Date(2026, 11, 10, 0, 0, 0, 0, loc)
	b := counter(from, 288*5+100, func(int, time.Time) int64 { return 10 }) // 4 whole days, then 100 slots
	out := profileOf(b, from.Unix(), b.End()-300, loc)
	if out.Complete != 5 || len(out.Days) != 6 || out.Median == nil || *out.Median != 2880 || !out.Days[5].Open || out.Days[5].Complete {
		t.Fatalf("%+v", out)
	}
	if out.Peak == nil || out.PeakHour != nil {
		t.Errorf("peak %+v, peak hour %+v", out.Peak, out.PeakHour)
	}
}

func TestProfileClocksChangeAndTheZone(t *testing.T) {
	paris, _ := time.LoadLocation("Europe/Paris")
	from := time.Date(2026, 3, 27, 0, 0, 0, 0, paris) // the 29th has 23 hours
	b := counter(from, 288*4, func(int, time.Time) int64 { return 1 })
	out := profileOf(b, from.Unix(), b.End()-300, paris)
	var short *profileDay
	for i := range out.Days {
		if out.Days[i].Day == "2026-03-29" {
			short = &out.Days[i]
		}
	}
	if short == nil || !short.Complete || short.Messages != 276 || out.Days[0].Messages != 288 {
		t.Fatalf("%+v", out.Days)
	}
	// the same block in UTC cuts other days
	if u := profileOf(b, from.Unix(), b.End()-300, time.UTC); u.Days[0].Day != "2026-03-26" {
		t.Errorf("UTC first day %s", u.Days[0].Day)
	}
}

func TestProfileHolesFallsAndShortPeriod(t *testing.T) {
	loc := time.UTC
	from := time.Date(2026, 11, 10, 0, 0, 0, 0, loc)
	b := counter(from, 288*4+1, func(int, time.Time) int64 { return 10 })
	for i := 288 + 20; i < 288+60; i++ { // a hole of 40 slots in the day 2: under 9 in 10
		b.Vals[i] = series.Missing
	}
	for i := 576 + 100; i < len(b.Vals); i++ { // the counter goes back in the day 3 (topic created again)
		b.Vals[i] -= 1000
	}
	out := profileOf(b, from.Unix(), b.End()-300, loc)
	if out.Days[0].Complete != true || out.Days[1].Complete || out.Days[2].Complete || !out.Days[3].Complete || out.Complete != 2 {
		t.Fatalf("%+v", out)
	}
	// a topic of one hour: no day, the busiest hour is not there either (no whole hour... two are)
	short := counter(from.Add(10*time.Hour), 24, func(i int, _ time.Time) int64 { return int64(i%12 + 1) })
	o := profileOf(short, short.Start, short.End()-300, loc)
	if o.Complete != 0 || o.Median != nil || o.PeakHour == nil || o.PeakHour.Messages != 78 {
		t.Errorf("%+v %+v", o, o.PeakHour)
	}
}

func TestProfileRoute(t *testing.T) {
	r := newRig(t)
	r.run(6)
	topic := r.c.coll.Latest().Topology.Topics[0].Name
	base := "/api/v1/clusters/demo/topics/" + topic + "/profile"
	if code := r.get(base+"?tz=Mars/Olympus", nil); code != http.StatusBadRequest {
		t.Errorf("unknown zone: %d", code)
	}
	if code := r.get(base+"?tz=Local", nil); code != http.StatusBadRequest {
		t.Errorf("Local: %d", code)
	}
	var out profileOut
	if code := r.get(base+"?tz=Europe/Paris", &out); code != http.StatusOK || out.TZ != "Europe/Paris" || out.Days == nil {
		t.Errorf("%d %+v", code, out)
	}
	if code := r.get(strings.Replace(base, topic, "nothing-here", 1), nil); code != http.StatusNotFound {
		t.Errorf("unknown topic: %d", code)
	}
}

// A zone whose midnight does not exist on the day of the change (Azores, Havana) must not stop the cut.
func TestProfileZoneWithoutMidnightEnds(t *testing.T) {
	for _, name := range []string{"Atlantic/Azores", "America/Havana", "America/Santiago"} {
		loc, err := time.LoadLocation(name)
		if err != nil {
			t.Skip(err)
		}
		from := time.Date(2026, 3, 20, 0, 0, 0, 0, time.UTC)
		b := counter(from, 288*16, func(int, time.Time) int64 { return 1 })
		done := make(chan profileOut, 1)
		go func() { done <- profileOf(b, from.Unix(), b.End()-300, loc) }()
		select {
		case out := <-done:
			seen := map[string]bool{}
			for _, d := range out.Days {
				if seen[d.Day] {
					t.Errorf("%s: day %s twice", name, d.Day)
				}
				seen[d.Day] = true
			}
			if len(out.Days) < 15 {
				t.Errorf("%s: %d days", name, len(out.Days))
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: the cut does not end", name)
		}
	}
}

// A day whose first slots are not in the series, or whose slots are missing at an end, counts what its present slots hold,
// not the whole counter.
func TestProfileRiseFromTheFirstToTheLastSlotPresent(t *testing.T) {
	loc := time.UTC
	from := time.Date(2026, 11, 10, 0, 0, 0, 0, loc)
	b := counter(from, 288*2+1, func(int, time.Time) int64 { return 10 })
	// the series begins at 06:00 on the day 1 : the counter there is already 720
	b.Start += 72 * 300
	b.Vals = b.Vals[72:]
	out := profileOf(b, from.Unix(), b.End()-300, loc)
	if len(out.Days) == 0 || out.Days[0].Messages != 2160 || out.Days[0].Complete {
		t.Fatalf("%+v", out.Days)
	}
	// a hole at the end of the day 2
	b2 := counter(from, 288*3+1, func(int, time.Time) int64 { return 10 })
	for i := 288 + 287; i <= 288*2; i++ {
		b2.Vals[i] = series.Missing
	}
	o2 := profileOf(b2, from.Unix(), b2.End()-300, loc)
	if o2.Days[1].Complete || o2.Days[1].Messages != 10*286 {
		t.Errorf("day with a missing end: %+v", o2.Days[1])
	}
}

// A date asked in the past cuts the series there: the day it falls in is the day in progress, not a whole one.
func TestProfileHonoursADateInThePast(t *testing.T) {
	loc := time.UTC
	from := time.Date(2026, 11, 10, 0, 0, 0, 0, loc)
	b := counter(from, 288*4, func(int, time.Time) int64 { return 10 })
	to := from.Add(2*24*time.Hour + 6*time.Hour).Unix()
	out := profileOf(b, from.Unix(), to, loc)
	if len(out.Days) != 3 || out.Complete != 2 || !out.Days[2].Open || out.Days[2].Complete || out.Days[2].Messages != 72*10 {
		t.Fatalf("%+v", out.Days)
	}
}
