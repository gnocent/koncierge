package diag

import (
	"math"
	"testing"
)

// Simulated disks of 15 days, read every five minutes, as the projection of the cluster reads
// them: the last saturationWindow (7 days) before "now", for every hour from the 8th day on.

const (
	cycT0     = 1_800_000_000
	cycWindow = 7 * day
	cycSpan   = 15 * day
)

// disk builds a series of 15 days from a function of the time in days.
func disk(f func(d float64) float64) []Sample {
	var out []Sample
	for t := int64(0); t <= cycSpan; t += 300 {
		out = append(out, Sample{T: cycT0 + t, V: f(float64(t) / day)})
	}
	return out
}

// projectEach projects at every hour from the 8th day, over the last 7 days, and gives for
// each such time the projection.
func projectEach(s []Sample, fn func(d float64, p Projection)) {
	for t := int64(8 * day); t <= cycSpan; t += 3600 {
		now := cycT0 + t
		var w []Sample
		for _, x := range s {
			if x.T > now-cycWindow && x.T <= now {
				w = append(w, x)
			}
		}
		fn(float64(t)/day, Project(w, now))
	}
}

// stats of the projections of a series: the hours at which it announces a date, those under
// 7 days (the delay of alerts by default), and the last day at which it did.
type cycStats struct {
	full, soon int
	lastFull   float64
	soonest    float64
}

func statsOf(s []Sample) cycStats {
	st := cycStats{lastFull: -1, soonest: math.Inf(1)}
	projectEach(s, func(d float64, p Projection) {
		if p.State != StateFull {
			return
		}
		st.full++
		st.lastFull = d
		st.soonest = math.Min(st.soonest, p.Days)
		if p.Days < 7 {
			st.soon++
		}
	})
	return st
}

// A weekly cycle without trend is not a disk that fills: the line over exactly a week never
// brings it to 1 within a delay that alerts.
func TestAWeeklyCycleWithoutTrendIsNeverAnAlert(t *testing.T) {
	for name, f := range map[string]func(float64) float64{
		"sine":     func(d float64) float64 { return 0.5 + 0.1*math.Sin(2*math.Pi*d/7) },
		"sawtooth": func(d float64) float64 { return 0.4 + 0.2*math.Mod(d, 7)/7 },
	} {
		if st := statsOf(disk(f)); st.soon != 0 {
			t.Errorf("%s: %+v", name, st)
		}
	}
}

// A topic with a retention in time fills over its retention (6 days, 10 % a day) then stays
// at 80 %: the purge catches up with the writes. Once the plateau fills the last half of the
// window, the disk is not announced full any more.
func TestAPlateauOfRetentionIsNotAnnouncedFull(t *testing.T) {
	s := disk(func(d float64) float64 { return 0.2 + 0.1*math.Min(d, 6) })
	// The knee is in the window until the 13th day; from the 10th the last half is flat.
	projectEach(s, func(d float64, p Projection) {
		if d >= 10 && p.State == StateFull {
			t.Errorf("day %.1f: full in %.1f days at 80 %%", d, p.Days)
		}
	})
}

// A disk that really fills, with the rhythm of the days on top, is still announced where the
// line puts it (a quarter off at most): the plateau check does not blind it.
func TestADailyRhythmOnATrendIsStillAnnounced(t *testing.T) {
	s := disk(func(d float64) float64 { return 0.2 + 0.04*d + 0.03*math.Sin(2*math.Pi*d) })
	projectEach(s, func(d float64, p Projection) {
		want := (1 - (0.2 + 0.04*d)) / 0.04
		if p.State != StateFull || math.Abs(p.Days-want) > 0.25*want+0.5 {
			t.Errorf("day %.1f: %+v, expected about %.1f days", d, p, want)
		}
	})
}

// The cycle of 10 days is longer than the window: the line sees the climb only, and says what a
// climb says. Written as a limit; this test keeps the figure that the notes give.
func TestACycleLongerThanTheWindowIsAnnouncedFromItsClimb(t *testing.T) {
	st := statsOf(disk(func(d float64) float64 { return 0.4 + 0.4*math.Mod(d, 10)/10 }))
	t.Logf("%+v", st)
	if st.soon == 0 {
		t.Errorf("the limit moved: %+v", st)
	}
}

// windowAt is the last 7 days of a series, up to day d (the series starts on a Monday at 0 h).
func windowAt(s []Sample, d float64) ([]Sample, int64) {
	now := cycT0 + int64(d*day)
	var w []Sample
	for _, x := range s {
		if x.T > now-cycWindow && x.T <= now {
			w = append(w, x)
		}
	}
	return w, now
}

// A disk that fills 5 % a day from Monday to Friday and stands still on the weekend, seen on a
// Monday at noon at 80 %: the last half of the window is mostly the weekend, but it is a lull,
// not a plateau. The date stays on the pace of the week (3.6 % a day, full in about 5.5 days),
// where the lull alone would put it at 16 days and lift the alert of 7 days.
func TestAWeekendLullIsNotAPlateau(t *testing.T) {
	level := func(d float64) float64 {
		week := math.Floor(d / 7)
		return 0.275 + 0.05*(5*week+math.Min(d-7*week, 5))
	}
	s := disk(level)
	w, now := windowAt(s, 14.5)
	if got := w[len(w)-1].V; math.Abs(got-0.8) > 0.001 {
		t.Fatalf("the disk is at %.3f, not 0.8", got)
	}
	if p := Project(w, now); p.State != StateFull || p.Days < 4.5 || p.Days > 7 {
		t.Errorf("on a Monday noon: %+v, expected full in 5 to 6 days", p)
	}
}

// A purge in the last half, then the climb again: the climb of the last quarter is not a plateau.
// The line of the whole week stands (it is not turned by a day of cleaning, so about 11 days where
// the climb alone says 5 to 6); the last half alone said 50.
func TestAPurgeFollowedByTheClimbIsNotAPlateau(t *testing.T) {
	// 4 % a day; on day 12 a purge takes 10 %; seen on day 14.5, at 78 % and climbing.
	s := disk(func(d float64) float64 {
		v := 0.3 + 0.04*d
		if d >= 12 {
			v -= 0.1
		}
		return v
	})
	w, now := windowAt(s, 14.5)
	if p := Project(w, now); p.State != StateFull || p.Days > 12 {
		t.Errorf("after a purge: %+v, expected the line of the week, full in about 11 days (not the 50 of the last half)", p)
	}
}
