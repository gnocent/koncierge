package clusters

import (
	"math"
	"testing"

	"koncierge/internal/series"
)

// A collection that stopped for hours is a hole, whatever the steps around it: the hour it resumes in reads the speed of
// its own readings, not a mean with the speed of the whole hole.
func TestRateColumnsOfAHoleOfCollection(t *testing.T) {
	var pts []series.Point
	v := int64(0)
	for ts := int64(0); ts < 3600; ts += 60 {
		v += 600 // 10 msg/s
		pts = append(pts, series.Point{T: ts, V: v})
	}
	for ts := int64(11 * 3600); ts < 12*3600; ts += 60 {
		v += 60000 // 1000 msg/s
		pts = append(pts, series.Point{T: ts, V: v})
	}
	cells := rateCellsOf(pts, 0, 3600, 12)
	if cells[11] == nil || math.Abs(*cells[11]-1000) > 0.5 {
		t.Errorf("the hour of the resumption: %v, want 1000", cells[11])
	}
	for i := 1; i < 11; i++ {
		if cells[i] != nil {
			t.Errorf("hour %d is the hole and has a speed: %v", i, *cells[i])
		}
	}
}

// Readings that come every 60 s into a series that is read at 15 s are not holes: the grid is not emptied.
func TestSpeedsOfSparserReadingsThanTheStepAreMeasured(t *testing.T) {
	var pts []series.Point
	for i := int64(0); i < 40; i++ {
		pts = append(pts, series.Point{T: i * 60, V: i * 6000})
	}
	cells := gridCellsOver(curveValues(pts, true), speedCovers(pts, 15), 0, 2400, 4, foldRate)
	for i, c := range cells {
		if c == nil || math.Abs(*c-100) > 0.5 {
			t.Errorf("column %d: %v, want 100", i, c)
		}
	}
	// A real hole in such a series is still one.
	pts = append(pts[:20:20], pts[30:]...)
	if got := speedCovers(pts, 15)(pts[20].T); got != 0 {
		t.Errorf("a hole of ten readings covers %d", got)
	}
}

// A partition that comes back adds its messages to a series after a hole: that rise is no speed, in the curve, the
// table and the speed of the slice in progress.
func TestNoSpeedOverAHole(t *testing.T) {
	var pts []series.Point
	v := int64(0)
	for ts := int64(0); ts < 3000; ts += 300 {
		v += 6000 // 20 msg/s
		pts = append(pts, series.Point{T: ts, V: v})
	}
	v += 200_000_000
	pts = append(pts, series.Point{T: 3000 + 3*300, V: v})
	for ts := int64(3000 + 4*300); ts < 6000; ts += 300 {
		v += 6000
		pts = append(pts, series.Point{T: ts, V: v})
	}
	for _, c := range curveValues(pts, true) {
		if c.V > 100 {
			t.Errorf("speed of %v at %d drawn over a hole", c.V, c.T)
		}
	}
	for _, c := range curve(pts, true, 3000) {
		if c.V > 100 {
			t.Errorf("curve: speed of %v at %d", c.V, c.T)
		}
	}
	prev, last := pts[9], pts[10] // the two sides of the hole
	times := &relTimes{at: []int64{prev.T, last.T}}
	if open := openSpeed(prev, last, times); open != nil {
		t.Errorf("open speed over a hole: %v", open.V)
	}
}
