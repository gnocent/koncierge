package clusters

import (
	"testing"
	"time"
)

func usualHrs(loc *time.Location, start time.Time, bands ...[3]float64) []UsualHour { // lo, hi, known (1)
	var out []UsualHour
	for i, b := range bands {
		out = append(out, UsualHour{Start: start.Add(time.Duration(i) * time.Hour).Unix(),
			Usual: Usual{Lo: b[0], Hi: b[1], Known: b[2] == 1}})
	}
	return out
}

func TestUsualAlignJudgesTheMeanOfEachHourAgainstTheBand(t *testing.T) {
	loc := time.FixedZone("half", 5*3600+1800) // +05:30: the hours start at :30 UTC
	h0 := time.Date(2026, 6, 9, 10, 0, 0, 0, loc)
	at := func(h, min int) int64 {
		return h0.Add(time.Duration(h)*time.Hour + time.Duration(min)*time.Minute).Unix()
	}
	pts := []CurvePoint{
		{at(0, 10), 10}, {at(0, 40), 10}, // hour 0: in the band [8, 12]
		{at(1, 10), 12.2},             // hour 1: above 12 but within 3 %: in
		{at(2, 20), 13},               // hour 2: above 12.36: out, +1
		{at(3, 5), 7},                 // hour 3: below 7.76: out, -1
		{at(4, 5), 5},                 // hour 4: no band
		{at(5, 5), 1}, {at(5, 35), 3}, // hour 5: band [0, 0], mean 2: above, the gap in value
		{at(6, 5), 0},  // hour 6: band [0, 0], mean 0: in
		{at(7, 5), 40}, // hour 7: unknown band
	}
	hours := usualHrs(loc, h0, [3]float64{8, 12, 1}, [3]float64{8, 12, 1}, [3]float64{8, 12, 1}, [3]float64{8, 12, 1},
		[3]float64{}, [3]float64{0, 0, 1}, [3]float64{0, 0, 1}, [3]float64{8, 12, 0})
	hours[4].Known = false
	d, ok := usualAlign(pts, hours, loc)
	if !ok {
		t.Fatal("no band")
	}
	wantOut := []int{0, 0, 0, 1, -1, 0, 1, 1, 0, 0}
	for i, w := range wantOut {
		if d.Out[i] != w {
			t.Errorf("out[%d] = %d, want %d (%v)", i, d.Out[i], w, d.Out)
		}
	}
	for i, null := range []bool{false, false, false, false, false, true, false, false, false, true} {
		if (d.Lo[i] == nil) != null || (d.Hi[i] == nil) != null {
			t.Errorf("lo/hi[%d] null = %v, want %v", i, d.Lo[i] == nil, null)
		}
	}
	// The hour 5 (band ending at 0) is the farthest, its gap is in value.
	if d.Worst == nil || d.Worst.T != hours[5].Start || d.Worst.Value != 2 || d.Worst.Bound != 0 {
		t.Errorf("worst = %+v", d.Worst)
	}
}

func TestUsualAlignWorstIsTheLargestRelativeGapAndNullWhenNothingIsOut(t *testing.T) {
	loc := time.UTC
	h0 := time.Date(2026, 6, 9, 10, 0, 0, 0, loc)
	hours := usualHrs(loc, h0, [3]float64{10, 20, 1}, [3]float64{10, 20, 1}, [3]float64{10, 20, 1})
	pts := []CurvePoint{{h0.Unix() + 60, 30}, {h0.Unix() + 3660, 5}, {h0.Unix() + 7260, 15}}
	d, _ := usualAlign(pts, hours, loc)
	// +50 % above 20, -50 % below 10: the same gap, the earlier hour wins.
	if d.Worst == nil || d.Worst.T != h0.Unix() || d.Worst.Value != 30 || d.Worst.Bound != 20 {
		t.Errorf("worst = %+v", d.Worst)
	}
	d, ok := usualAlign([]CurvePoint{{h0.Unix() + 7260, 15}}, hours, loc)
	if !ok || d.Worst != nil || d.Out[0] != 0 {
		t.Errorf("in the band: %+v", d)
	}
	if _, ok := usualAlign(pts, nil, loc); ok {
		t.Error("no hour: band reported")
	}
}
