package diag

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"koncierge/internal/source"
)

const day = 86400

// line is a disk that fills at perDay a day from `from` at t0, read every five minutes
// over span seconds, the last reading being now.
func line(t0 int64, from, perDay float64, span int64) []Sample {
	var out []Sample
	for t := t0; t <= t0+span; t += 300 {
		out = append(out, Sample{T: t, V: from + perDay*float64(t-t0)/day})
	}
	return out
}

func TestALineThatFillsIsProjectedToTheDayItIsFull(t *testing.T) {
	const t0 = 1_800_000_000
	// 50 % a week ago, 5 % a day more: 85 % now, full in 3 days.
	pts := line(t0, 0.5, 0.05, 7*day)
	now := pts[len(pts)-1].T
	p := Project(pts, now)
	if p.State != StateFull {
		t.Fatalf("%+v", p)
	}
	if math.Abs(p.Days-3) > 0.3 {
		t.Errorf("full in %.2f days, expected 3 (10 %% near)", p.Days)
	}
	if want := (now + 3*day) * 1000; math.Abs(float64(p.FullAt-want)) > 0.3*day*1000 {
		t.Errorf("full at %d, expected about %d", p.FullAt, want)
	}
	if math.Abs(p.PerDay-0.05) > 0.005 {
		t.Errorf("slope %v a day", p.PerDay)
	}
	// With noise around the line the answer holds.
	for i := range pts {
		pts[i].V += 0.01 * math.Sin(float64(i))
	}
	if p := Project(pts, now); p.State != StateFull || math.Abs(p.Days-3) > 0.3 {
		t.Errorf("noisy: %+v", p)
	}
}

func TestLessThanADayOfHistoryProjectsNothing(t *testing.T) {
	const t0 = 1_800_000_000
	pts := line(t0, 0.5, 0.5, day-300) // 23 h 55 min: not enough
	if p := Project(pts, pts[len(pts)-1].T); p.State != StateTooShort {
		t.Errorf("%+v", p)
	}
	// A day exactly is enough.
	pts = line(t0, 0.5, 0.1, day)
	if p := Project(pts, pts[len(pts)-1].T); p.State != StateFull {
		t.Errorf("%+v", p)
	}
	for _, few := range [][]Sample{nil, {{T: t0, V: 0.5}}} {
		if p := Project(few, t0); p.State != StateTooShort {
			t.Errorf("%d points: %+v", len(few), p)
		}
	}
}

func TestAFlatOrFallingDiskHasNoDate(t *testing.T) {
	const t0 = 1_800_000_000
	for name, perDay := range map[string]float64{"flat": 0, "falling": -0.05} {
		pts := line(t0, 0.7, perDay, 7*day)
		p := Project(pts, pts[len(pts)-1].T)
		if p.State != StateFlat || p.Days != 0 || p.FullAt != 0 {
			t.Errorf("%s: %+v", name, p)
		}
	}
}

func TestADiskAlreadyFullIsFullNow(t *testing.T) {
	const t0 = 1_800_000_000
	pts := line(t0, 0.9, 0.02, 7*day) // 1.04 by the line
	p := Project(pts, pts[len(pts)-1].T)
	if p.State != StateFull || p.Days != 0 {
		t.Errorf("%+v", p)
	}
}

func TestATrendThatTakesMoreThanAYearIsNotAnnounced(t *testing.T) {
	const t0 = 1_800_000_000
	pts := line(t0, 0.3, 0.0005, 7*day) // 1,400 days
	if p := Project(pts, pts[len(pts)-1].T); p.State != StateFlat {
		t.Errorf("%+v", p)
	}
}

func TestTheDaysCountFromNowNotFromTheLastReading(t *testing.T) {
	const t0 = 1_800_000_000
	pts := line(t0, 0.5, 0.05, 7*day)
	last := pts[len(pts)-1].T
	late := Project(pts, last+day) // the last reading is a day old
	if math.Abs(late.Days-2) > 0.2 {
		t.Errorf("a day later: %.2f", late.Days)
	}
}

func TestTheProblemsOfSaturationAreRaisedUnderTheDelayOnly(t *testing.T) {
	fills := []DiskFill{
		{Broker: 3, Days: 6.5, FullAt: 1},
		{Broker: 1, Days: 1.4, FullAt: 1},
		{Broker: 2, Days: 7.5, FullAt: 1},
	}
	got := Issues(Input{Topology: &source.Topology{}, SaturationDays: 7, DiskFills: fills})
	var sat *Issue
	for i := range got {
		if got[i].Kind == KindDiskSaturation {
			sat = &got[i]
		}
	}
	if sat == nil {
		t.Fatalf("%+v", got)
	}
	if sat.ID != KindDiskSaturation || sat.Total != 2 || sat.Severity != Severe {
		t.Errorf("%+v", sat)
	}
	// The soonest first, in hours.
	if it := sat.Items; it[0].Name != "1" || it[0].Value != 34 || it[1].Name != "3" || it[1].Value != 156 {
		t.Errorf("items %+v", it)
	}
	if f := sat.Focus.Brokers; len(f) != 2 || f[0] != 1 || f[1] != 3 {
		t.Errorf("focus %v", f)
	}
	// Over two days it is a warning.
	got = Issues(Input{Topology: &source.Topology{}, SaturationDays: 7, DiskFills: fills[:1]})
	if len(got) != 1 || got[0].Severity != Warn {
		t.Errorf("%+v", got)
	}
	// Out of the delay, or with the function off (0), nothing.
	if got := Issues(Input{Topology: &source.Topology{}, SaturationDays: 6, DiskFills: fills[2:]}); len(got) != 0 {
		t.Errorf("above the delay: %+v", got)
	}
	if got := Issues(Input{Topology: &source.Topology{}, SaturationDays: 0, DiskFills: fills}); len(got) != 0 {
		t.Errorf("off: %+v", got)
	}
	if ItemsOf(KindDiskSaturation) != "" || ItemsOf(KindHostDiskSaturation) != "" {
		t.Error("a disk is no team's")
	}
}

func TestTheProblemsOfSaturationOfTheFileSystemsOfHosts(t *testing.T) {
	fills := []HostFill{
		{Host: "kafka-b", Mount: "/data", Brokers: []int32{5, 6}, Days: 4, FullAt: 1},
		{Host: "kafka-a", Mount: "/data", Brokers: []int32{1}, Days: 9, FullAt: 1},
		{Host: "kafka-a", Mount: "/", Brokers: []int32{1}, Days: 0.5, FullAt: 1},
	}
	got := AgentIssues(AgentInput{SaturationDays: 7, Fills: fills})
	if len(got) != 1 || got[0].Kind != KindHostDiskSaturation || got[0].ID != KindHostDiskSaturation || got[0].Total != 2 || got[0].Severity != Severe {
		t.Fatalf("%+v", got)
	}
	if it := got[0].Items; it[0].Name != "kafka-a /" || it[0].Value != 12 || it[1].Name != "kafka-b /data" || it[1].Value != 96 {
		t.Errorf("items %+v", it)
	}
	if f := got[0].Focus; len(f.Brokers) != 3 || f.Machine != "" {
		t.Errorf("focus %+v", f)
	}
	got = AgentIssues(AgentInput{SaturationDays: 7, Fills: fills[:1]})
	if len(got) != 1 || got[0].Severity != Warn || got[0].Focus.Machine != "kafka-b" {
		t.Errorf("%+v", got)
	}
	if got := AgentIssues(AgentInput{SaturationDays: 0, Fills: fills}); len(got) != 0 {
		t.Errorf("off: %+v", got)
	}
}

// A disk already full is a delay of zero hours, which is a value: the item says it, where the
// other items of the problems leave a zero out.
func TestADiskFullNowHasItsZeroHoursInTheItem(t *testing.T) {
	disks := Issues(Input{Topology: &source.Topology{}, SaturationDays: 7, DiskFills: []DiskFill{
		{Broker: 2, Days: 0, FullAt: 1}, {Broker: 4, Days: 0.01, FullAt: 1}, {Broker: 5, Days: 3, FullAt: 1}}})
	hosts := AgentIssues(AgentInput{SaturationDays: 7, Fills: []HostFill{
		{Host: "kafka-a", Mount: "/data", Brokers: []int32{1}, Days: 0, FullAt: 1}, {Host: "kafka-b", Mount: "/", Brokers: []int32{2}, Days: 5, FullAt: 1}}})
	for kind, got := range map[string][]Issue{KindDiskSaturation: disks, KindHostDiskSaturation: hosts} {
		if len(got) != 1 || got[0].Kind != kind {
			t.Fatalf("%s: %+v", kind, got)
		}
		raw, err := json.Marshal(got[0].Items)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(string(raw), `[{"name":`) || !strings.Contains(string(raw), `"value":0}`) {
			t.Errorf("%s: no explicit zero: %s", kind, raw)
		}
		if strings.Count(string(raw), `"value":`) != len(got[0].Items) {
			t.Errorf("%s: an item without its value: %s", kind, raw)
		}
	}
	// What is not a saturation keeps leaving its zero out: the answers of the API stay as they were.
	if raw, _ := json.Marshal(Item{Name: "x"}); string(raw) != `{"name":"x"}` {
		t.Errorf("%s", raw)
	}
}

func TestThePaceOfADiskReadsItsLastDay(t *testing.T) {
	const t0 = 1_800_000_000
	// Flat for six days at 70 %, then 10 % in the last day.
	pts := line(t0, 0.7, 0, 6*day-300)
	pts = append(pts, line(t0+6*day, 0.7, 0.1, day)...)
	now := pts[len(pts)-1].T
	p := DiskPace(pts, now, 0.75)
	if p.Used == nil || math.Abs(*p.Used-0.8) > 1e-9 || p.TakenDay == nil || math.Abs(*p.TakenDay-0.1) > 1e-9 {
		t.Fatalf("%+v", p)
	}
	if want := (now + 2*day) * 1000; math.Abs(float64(p.FullAtDay-want)) > 1000 {
		t.Errorf("full at %d, expected %d", p.FullAtDay, want)
	}
	// 75 % is reached half a day after the climb began, inclusive.
	if want := int64(t0+6*day+day/2) * 1000; math.Abs(float64(p.OverSince-want)) > 300*1000 || p.OverBefore {
		t.Errorf("over since %d (%v), expected %d", p.OverSince, p.OverBefore, want)
	}
}

func TestThePaceOfADiskSaysNothingItDidNotMeasure(t *testing.T) {
	const t0 = 1_800_000_000
	if p := DiskPace(nil, t0, 0.85); p.Used != nil || p.TakenDay != nil || p.FullAtDay != 0 || p.OverSince != 0 || p.OverBefore {
		t.Errorf("no reading: %+v", p)
	}
	// Under a day: the share, no pace.
	pts := line(t0, 0.5, 0.2, day-300)
	if p := DiskPace(pts, pts[len(pts)-1].T, 0.85); p.Used == nil || p.TakenDay != nil || p.FullAtDay != 0 {
		t.Errorf("less than a day: %+v", p)
	}
	for name, c := range map[string]struct{ from, perDay float64 }{"falling": {0.7, -0.05}, "flat": {0.3, 0}, "beyond 60 days": {0.3, 0.001}} {
		pts := line(t0, c.from, c.perDay, 2*day)
		p := DiskPace(pts, pts[len(pts)-1].T, 0.85)
		if p.TakenDay == nil || math.Abs(*p.TakenDay-c.perDay) > 1e-9 || p.FullAtDay != 0 || p.OverSince != 0 || p.OverBefore {
			t.Errorf("%s: %+v", name, p)
		}
	}
	// Over from the first reading: no date of a passage.
	pts = line(t0, 0.9, 0, 2*day)
	if p := DiskPace(pts, pts[len(pts)-1].T, 0.85); !p.OverBefore || p.OverSince != 0 {
		t.Errorf("over before: %+v", p)
	}
}

func TestThePaceOfADiskNotReadForAnHourSaysNoRhythm(t *testing.T) {
	const t0 = 1_800_000_000
	pts := line(t0, 0.5, 0.1, 2*day)
	last := pts[len(pts)-1].T
	if p := DiskPace(pts, last+3600, 0.85); p.At != last*1000 || p.TakenDay == nil || p.FullAtDay == 0 {
		t.Errorf("an hour: %+v", p)
	}
	if p := DiskPace(pts, last+3601, 0.85); p.At != last*1000 || p.Used == nil || p.TakenDay != nil || p.FullAtDay != 0 {
		t.Errorf("older: %+v", p)
	}
}

// The level of a disk is its last reading, the line gives the pace: a disk past its objective is not
// said to reach it in hours because the line runs under the points.
func TestTheLevelOfAProjectionIsTheLastReading(t *testing.T) {
	const t0 = 1_800_000_000
	pts := line(t0, 0.5, 0.05, 7*day)
	pts[len(pts)-1].V += 0.03 // the last reading is above the line
	p := Project(pts, pts[len(pts)-1].T)
	if p.State != StateFull || p.Level != pts[len(pts)-1].V {
		t.Fatalf("%+v", p)
	}
	if want := (1 - p.Level) / p.PerDay; math.Abs(p.Days-want) > 0.01 {
		t.Errorf("full in %.2f days, expected %.2f from the measured level", p.Days, want)
	}
}

// A date is announced within 60 days and within five times what was measured.
func TestADateIsNotToldBeyondWhatWasMeasured(t *testing.T) {
	const t0 = 1_800_000_000
	// 1 % a day from 10 %: full in 90 days, beyond the horizon.
	pts := line(t0, 0.1, 0.01, 7*day)
	if p := Project(pts, pts[len(pts)-1].T); p.State != StateFlat {
		t.Errorf("90 days: %+v", p)
	}
	// 2 days of readings say 10 days at most: 1.5 % a day from 40 % is 33 days.
	pts = line(t0, 0.4, 0.015, 2*day)
	if p := Project(pts, pts[len(pts)-1].T); p.State != StateFlat {
		t.Errorf("33 days on 2 days: %+v", p)
	}
	pts = line(t0, 0.4, 0.015, 7*day)
	if p := Project(pts, pts[len(pts)-1].T); p.State != StateFull {
		t.Errorf("33 days on a week: %+v", p)
	}
}

func TestACopyIsNotGrowth(t *testing.T) {
	const t0 = 1_800_000_000
	// Flat for 7 days, then 3.1 points arrive by copy in the last day.
	pts := line(t0, 0.337, 0, 6*day)
	last := pts[len(pts)-1]
	for i := 1; i <= 288; i++ {
		pts = append(pts, Sample{T: last.T + int64(i)*300, V: 0.337 + 0.031*float64(i)/288})
	}
	now := pts[len(pts)-1].T
	if on, _, _ := FullDate(Project(pts, now), DiskPace(pts, now, 0.85)); on == 0 {
		t.Fatal("without the discount the copy looks like growth")
	}
	fixed := Discount(pts, 0.031)
	pace := DiskPace(fixed, now, 0.85)
	if on, _, _ := FullDate(Project(fixed, now), pace); on != 0 {
		t.Errorf("a copy gives a date: %d", on)
	}
	if fixed[len(fixed)-1].V != pts[len(pts)-1].V {
		t.Error("the last reading is measured")
	}
	if pace.TakenDay == nil || math.Abs(*pace.TakenDay) > 1e-6 {
		t.Errorf("pace %v", pace.TakenDay)
	}
}

func TestOneDateTheNearerOfTheDayAndTheWeek(t *testing.T) {
	week := Projection{State: StateFull, FullAt: 6000, PerDay: 0.02}
	rate := 0.05
	day := Pace{FullAtDay: 2000, TakenDay: &rate}
	for _, c := range []struct {
		name  string
		p     Projection
		pace  Pace
		on    int64
		basis string
	}{
		{"day nearer", week, day, 2000, FullBasisDay},
		{"week nearer", Projection{State: StateFull, FullAt: 1000, PerDay: 0.02}, day, 1000, FullBasisWeek},
		{"tie", Projection{State: StateFull, FullAt: 2000}, day, 2000, FullBasisDay},
		{"week only", week, Pace{}, 6000, FullBasisWeek},
		{"day only", Projection{State: StateFlat}, day, 2000, FullBasisDay},
		{"none", Projection{State: StateFlat}, Pace{}, 0, ""},
	} {
		if on, basis, _ := FullDate(c.p, c.pace); on != c.on || basis != c.basis {
			t.Errorf("%s: %d %q, want %d %q", c.name, on, basis, c.on, c.basis)
		}
	}
}

func TestAPercentNeverSaysALimitThatIsNotReached(t *testing.T) {
	if got := Percent(0.8992, 0.85, 0.90); got != 89 {
		t.Errorf("0.8992: %d, want 89", got)
	}
	if got := Percent(0.8992); got != 90 {
		t.Errorf("0.8992 with no limit: %d, want 90", got)
	}
	if got := Percent(0.90, 0.90); got != 90 {
		t.Errorf("0.90: %d", got)
	}
	if got := Percent(0.866, 0.85); got != 87 {
		t.Errorf("0.866: %d", got)
	}
}

// The same disk is the same percent in the problem of the brokers and in that of the machines.
func TestTheSameDiskIsTheSamePercentInBothProblems(t *testing.T) {
	const used = 0.8992
	host, ok := hostDiskIssue([]HostFS{{Host: "h", Mount: "/data", Used: used}})
	if !ok || len(host.Items) != 1 {
		t.Fatalf("%+v", host)
	}
	in := Input{Topology: &source.Topology{Brokers: []source.Broker{{ID: 3}}, LogDirs: []source.LogDir{{Broker: 3, Dir: "/data", Total: 10000, Usable: 1008}}}}
	var broker Issue
	for _, i := range disks(in, newLayout(in)) {
		if i.Kind == KindDiskFull {
			broker = i
		}
	}
	if len(broker.Items) != 1 || broker.Items[0].Value != host.Items[0].Value {
		t.Errorf("broker %+v, machine %+v", broker.Items, host.Items)
	}
}
