package diag

import (
	"math"
	"testing"
)

func TestMedian(t *testing.T) {
	for _, tc := range []struct {
		values []float64
		want   float64
	}{
		{nil, 0},
		{[]float64{3}, 3},
		{[]float64{9, 1, 2}, 2},
		{[]float64{4, 1, 9, 2}, 3},
	} {
		if got := Median(tc.values); got != tc.want {
			t.Errorf("Median(%v) = %v, want %v", tc.values, got, tc.want)
		}
	}
}

func TestUnevenStartsAtTwiceTheMedian(t *testing.T) {
	for _, tc := range []struct {
		value, median, floor float64
		want                 bool
	}{
		{19.9, 10, 1, false},
		{20, 10, 1, true},
		{5, 0, 1, true}, // the others carry nothing
		{0.5, 0, 1, false},
		{0.9, 0.1, 1, false}, // nine times next to nothing is next to nothing
	} {
		if got := Uneven(tc.value, tc.median, tc.floor); got != tc.want {
			t.Errorf("Uneven(%v, %v, %v) = %v", tc.value, tc.median, tc.floor, got)
		}
	}
}

func TestLot(t *testing.T) {
	// Fewer than three values: nobody stands out, however far apart they are.
	for _, values := range [][]float64{nil, {100}, {100, 1}} {
		l := LotOf(values, 1)
		if times, out := l.Judge(100); l.Known || l.Lo != 0 || l.Hi != 0 || times != nil || out != "" || l.Counted != len(values) || l.Median != Median(values) {
			t.Errorf("%v: %+v, %v %q", values, l, times, out)
		}
	}
	ten := []float64{10, 10, 10, 10, 10, 10, 10, 10, 10, 100}
	for _, tc := range []struct {
		values []float64
		floor  float64
		value  float64
		times  float64 // -1 for none
		out    string
	}{
		{[]float64{100, 10, 10}, 1, 100, 10, LotOver},
		{ten, 1, 100, 10, LotOver},
		{ten, 1, 10, 1, ""},
		{[]float64{10, 10, 10}, 1, 20, 2, LotOver},
		{[]float64{10, 10, 10}, 1, 19.9, 1.99, ""},
		{[]float64{10, 10, 10}, 1, 5, 0.5, LotUnder},
		{[]float64{10, 10, 10}, 1, 5.1, 0.51, ""},
		{[]float64{0, 0, 7}, 1, 7, -1, LotOver},
		{[]float64{0, 0, 7}, 1, 0, -1, ""},
		{[]float64{1, 1, 1}, 1, 0, 0, ""}, // a median at the floor: nothing is under it
	} {
		times, out := LotOf(tc.values, tc.floor).Judge(tc.value)
		got := -1.0
		if times != nil {
			got = *times
		}
		if math.Abs(got-tc.times) > 1e-9 || out != tc.out {
			t.Errorf("%v in %v: %v %q, want %v %q", tc.value, tc.values, got, out, tc.times, tc.out)
		}
	}
	// The band is the 20th and 80th percentiles, held between 0.6 and 0.85 of the median, and between 1.15 and 1.4.
	for _, tc := range []struct {
		values []float64
		lo, hi float64
	}{
		{[]float64{100, 100, 100}, 85, 115},
		{[]float64{1, 1, 100, 500, 500}, 60, 140},
		{[]float64{50, 70, 100, 100, 130, 200}, 70, 130},
		{[]float64{0, 0, 7}, 0, 0},
	} {
		if l := LotOf(tc.values, 1); math.Abs(l.Lo-tc.lo) > 1e-9 || math.Abs(l.Hi-tc.hi) > 1e-9 {
			t.Errorf("%v: band %v to %v, want %v to %v", tc.values, l.Lo, l.Hi, tc.lo, tc.hi)
		}
	}
}
