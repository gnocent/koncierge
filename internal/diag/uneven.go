package diag

import (
	"math"
	"slices"
)

// UnevenFrom is from how many times the median of its neighbours a value stands out of the lot: a partition among those of its topic, a
// broker among the brokers. One rule for every screen, always to watch and never to treat: an uneven share breaks nothing by itself.
const UnevenFrom = 2.0

// Median is the middle value of the known ones, 0 without any.
func Median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	v := slices.Sorted(slices.Values(values))
	if n := len(v); n%2 == 0 {
		return (v[n/2-1] + v[n/2]) / 2
	}
	return v[len(v)/2]
}

// Uneven says whether a value stands out of a lot whose median is given. Without a median (most of the lot is at 0) it does as soon as it
// is above the floor: one partition carries everything.
func Uneven(value, median, floor float64) bool {
	if value <= floor {
		return false
	}
	return median <= 0 || value >= UnevenFrom*median
}

// LotMin is how many counted neighbours it takes to judge: the median of two is their mean, which neither is ever twice.
const LotMin = 3

// What Judge says of a value that stands out of its lot; "" for one that is with the others.
const (
	LotOver  = "over"
	LotUnder = "under"
)

// Lot is what a set of neighbours says on one measure.
type Lot struct {
	// Counted is how many values make the lot, and Known whether they are enough to judge (LotMin).
	Counted int
	Known   bool
	// Median of the counted values, given even when the lot is not known.
	Median float64
	// Lo and Hi bound the band where the neighbours stand; both 0 when the lot is not known or its median is 0.
	Lo, Hi float64
	// Floor is the value under which nothing stands out, in the unit of the measure.
	Floor float64
}

// LotOf makes the lot of the values that count: the caller leaves out those that must not weigh on the median.
func LotOf(values []float64, floor float64) Lot {
	l := Lot{Counted: len(values), Known: len(values) >= LotMin, Median: Median(values), Floor: floor}
	if !l.Known || l.Median <= 0 {
		return l
	}
	v := slices.Sorted(slices.Values(values))
	at := func(q float64) float64 { return v[int(math.Round(float64(len(v)-1)*q))] }
	// The 20th and 80th percentiles, held close to the median: a band neither as thin as a line nor as wide as the lot.
	l.Lo = min(max(at(0.2), 0.6*l.Median), 0.85*l.Median)
	l.Hi = max(min(at(0.8), 1.4*l.Median), 1.15*l.Median)
	return l
}

// Judge places a value against the lot: how many times the median it is (nil without a median above 0) and LotOver, LotUnder or "".
// A lot that is not known says nothing. LotUnder is half the median or less, when the median itself is above the floor.
func (l Lot) Judge(v float64) (times *float64, out string) {
	if !l.Known {
		return nil, ""
	}
	if l.Median > 0 {
		t := v / l.Median
		times = &t
	}
	switch {
	case Uneven(v, l.Median, l.Floor):
		out = LotOver
	case l.Median > l.Floor && v <= l.Median/UnevenFrom:
		out = LotUnder
	}
	return times, out
}
