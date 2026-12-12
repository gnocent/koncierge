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
