package operations

import "testing"

// What is usual is that of each unit: the long stop of one says nothing of the others.
func TestForecastUsualByUnit(t *testing.T) {
	const min = int64(60_000)
	by := map[string]*Usual{"1": {DownMs: 2 * min, SyncMs: min}, "9": {DownMs: 180 * min, SyncMs: min}}
	got := Forecast(ForecastInput{Now: 100 * min, Running: []Stop{{Unit: "1", Down: 90 * min}}, Left: []string{"9"}, Parallel: 1, ByUnit: by})
	must(t, got.Late != nil && got.Late.Unit == "1" && got.Late.UsualMs == 2*min, "%+v", got.Late)
	got = Forecast(ForecastInput{Now: 100 * min, Left: []string{"1", "9"}, Parallel: 1, ByUnit: by})
	must(t, got.EndMs == 100*min+3*min+181*min && got.Units[0].Synced == 103*min, "%+v", got)
}
