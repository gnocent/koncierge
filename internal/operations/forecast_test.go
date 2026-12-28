package operations

import (
	"reflect"
	"testing"
)

func TestForecast(t *testing.T) {
	usual := &Usual{DownMs: 60, SyncMs: 40}
	h1 := Stop{Unit: "h1", Down: 100, Back: 160, Synced: 200, Checked: 220}
	u := func(unit string, down, back, synced, checked int64) UnitForecast {
		return UnitForecast{Unit: unit, Down: down, Back: back, Synced: synced, Checked: checked}
	}
	for _, c := range []struct {
		name string
		in   ForecastInput
		want ForecastResult
	}{
		{"observed from one unit, no gap seen",
			ForecastInput{Now: 300, Done: []Stop{h1}, Left: []string{"h2", "h3"}, Parallel: 1, Usual: &Usual{DownMs: 999, SyncMs: 999}},
			ForecastResult{Units: []UnitForecast{u("h2", 300, 360, 400, 420), u("h3", 420, 480, 520, 540)}, EndMs: 540, Earliest: true, From: FromObserved}},
		{"check and gap observed",
			ForecastInput{Now: 450, Done: []Stop{h1, {Unit: "h2", Down: 320, Back: 380, Synced: 420, Checked: 440}}, Left: []string{"h3"}},
			ForecastResult{Units: []UnitForecast{u("h3", 540, 600, 640, 660)}, EndMs: 660, From: FromObserved}},
		{"usual, nothing of the check: brokers left with no operation",
			ForecastInput{Now: 1000, Left: []string{"1", "2"}, Usual: usual},
			ForecastResult{Units: []UnitForecast{u("1", 1000, 1060, 1100, 0), u("2", 1100, 1160, 1200, 0)}, EndMs: 1200, Earliest: true, From: FromUsual}},
		{"nothing known", ForecastInput{Now: 1000, Left: []string{"1"}}, ForecastResult{}},
		{"a catching up never measured is not one of 0 ms", ForecastInput{Now: 1000, Left: []string{"1"}, Usual: &Usual{DownMs: 60}}, ForecastResult{}},
		{"a machine takes the longest of its brokers",
			ForecastInput{Now: 1000, Left: []string{"m1"}, Usual: LongestUsual([]Usual{{DownMs: 60, SyncMs: 10}, {DownMs: 30, SyncMs: 40}})},
			ForecastResult{Units: []UnitForecast{u("m1", 1000, 1060, 1100, 0)}, EndMs: 1100, Earliest: true, From: FromUsual}},
		{"late",
			ForecastInput{Now: 221, Running: []Stop{{Unit: "h2", Down: 100}}, Left: []string{"h3"}, Usual: usual},
			ForecastResult{Late: &LateUnit{Unit: "h2", Since: 100, UsualMs: 60}, Earliest: true, From: FromUsual}},
		{"overdue but not late yet",
			ForecastInput{Now: 220, Running: []Stop{{Unit: "h2", Down: 100}}, Usual: usual},
			ForecastResult{Units: []UnitForecast{u("h2", 0, 220, 260, 0)}, EndMs: 260, Earliest: true, From: FromUsual}},
		{"a stop with no date is left out",
			ForecastInput{Now: 9999, Running: []Stop{{Unit: "h2"}}, Usual: usual},
			ForecastResult{Earliest: true, From: FromUsual}},
		{"never late with no usual duration", ForecastInput{Now: 9999, Running: []Stop{{Unit: "h2", Down: 100}}}, ForecastResult{}},
		{"catching up takes the estimate of the ISR",
			ForecastInput{Now: 400, Done: []Stop{h1}, Running: []Stop{{Unit: "h2", Down: 300, Back: 360}}, ISRBack: 500},
			ForecastResult{Units: []UnitForecast{u("h2", 0, 0, 500, 520)}, EndMs: 520, From: FromObserved}},
		{"by pairs",
			ForecastInput{Now: 1000, Left: []string{"1", "2", "3"}, Parallel: 2, Usual: usual},
			ForecastResult{Units: []UnitForecast{u("1", 1000, 1060, 1100, 0), u("2", 1000, 1060, 1100, 0), u("3", 1100, 1160, 1200, 0)},
				EndMs: 1200, Earliest: true, From: FromUsual}},
		{"a deduced unit tells no duration",
			ForecastInput{Now: 1000, Done: []Stop{{Unit: "h1", Down: 100, Back: 100, Synced: 110, Deduced: true}}, Left: []string{"h2"}, Usual: usual},
			ForecastResult{Units: []UnitForecast{u("h2", 1000, 1060, 1100, 0)}, EndMs: 1100, Earliest: true, From: FromUsual}},
		{"programmed",
			ForecastInput{Now: 1000, Start: 5000, Left: []string{"h1"}, Usual: usual},
			ForecastResult{Units: []UnitForecast{u("h1", 5000, 5060, 5100, 0)}, EndMs: 5100, Earliest: true, From: FromUsual}},
		{"an end is never in the past",
			ForecastInput{Now: 600, Running: []Stop{{Unit: "h2", Down: 100, Back: 160, Synced: 200}}, Usual: usual},
			ForecastResult{Units: []UnitForecast{u("h2", 0, 0, 0, 0)}, EndMs: 600, Earliest: true, From: FromUsual}},
		{"a unit with no date leaves the end unknown",
			ForecastInput{Now: 600, Done: []Stop{h1}, Running: []Stop{{Unit: "h2"}}, Left: []string{"h3"}},
			ForecastResult{From: FromObserved, Earliest: true}},
		{"a catching up overdue with no estimate leaves the end unknown",
			ForecastInput{Now: 9999, Running: []Stop{{Unit: "h2", Down: 100, Back: 160}}, Left: []string{"h3"}, Usual: usual},
			ForecastResult{Earliest: true, From: FromUsual}},
		{"frozen", ForecastInput{Now: 1000, Left: []string{"h1"}, Usual: usual, Frozen: true}, ForecastResult{}},
	} {
		if got := Forecast(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v %+v\nwant %+v %+v", c.name, got, got.Late, c.want, c.want.Late)
		}
	}
}
