package clusters

import (
	"fmt"
	"math/rand"
	"runtime"
	"slices"
	"testing"

	"koncierge/internal/series"
)

func pt(t, v int64) series.Point { return series.Point{T: t, V: v} }

func TestGrowthIsTheLastOfTheColumnMinusTheLastKnownBefore(t *testing.T) {
	// 4 columns of 100 s from 1000: before the period 50, then 70 and 90 in column 0, nothing in column 1, 60 in column 2 (a fall).
	cells, has := growthCells([]series.Point{pt(900, 50), pt(1010, 70), pt(1090, 90), pt(1250, 60)}, 1000, 1400, 4)
	want, wantHas := []float64{40, 0, -30, 0}, []bool{true, false, true, false}
	for i := range want {
		if has[i] != wantHas[i] || cells[i] != want[i] {
			t.Fatalf("column %d = %v %v, want %v %v", i, cells[i], has[i], want[i], wantHas[i])
		}
	}
	sum := 0.0
	for i := range cells {
		sum += cells[i]
	}
	if sum != 10 {
		t.Fatalf("the columns give %v, the period is 60-50 = 10", sum)
	}
}

func TestGrowthOfASeriesBornInThePeriodStartsFromTheFirstOfItsColumn(t *testing.T) {
	cells, has := growthCells([]series.Point{pt(1120, 10), pt(1180, 25), pt(1320, 100)}, 1000, 1400, 4)
	if has[0] || has[1+0] == false || cells[1] != 15 || !has[3] || cells[3] != 75 {
		t.Fatalf("cells %v has %v", cells, has)
	}
}

func TestGrowthWithoutAnyMeasureInTheWindowIsAbsent(t *testing.T) {
	_, has := growthCells([]series.Point{pt(900, 5), pt(1500, 9)}, 1000, 1400, 4)
	for i, h := range has {
		if h {
			t.Fatalf("column %d has a measure", i)
		}
	}
}

func growthRowOf(name string, cells ...float64) growthItem {
	o := newOrgCells(len(cells))
	for i, c := range cells {
		o.sum[i], o.has[i] = c, true
	}
	return growthItem{name, o}
}

func TestGrowthRankKeeps36GrowthsAnd12FallsAndFoldsTheSignedSum(t *testing.T) {
	var list []growthItem
	for i := 0; i < 50; i++ { // 50 growths 1..50
		list = append(list, growthRowOf("u"+string(rune('A'+i/26))+string(rune('a'+i%26)), float64(i+1), 0))
	}
	for i := 0; i < 20; i++ { // 20 falls -1..-20
		list = append(list, growthRowOf("d"+string(rune('a'+i)), -float64(i+1), 0))
	}
	drawn, rest, after, positive := rankGrowth(list, 48)
	if len(drawn) != 48 || len(rest) != 22 || after != 36 {
		t.Fatalf("drawn %d rest %d after %d", len(drawn), len(rest), after)
	}
	if drawn[0].o.total() != 50 || drawn[35].o.total() != 15 || drawn[36].o.total() != -9 || drawn[47].o.total() != -20 {
		t.Fatalf("order %v %v %v %v", drawn[0].o.total(), drawn[35].o.total(), drawn[36].o.total(), drawn[47].o.total())
	}
	if positive != 1275 {
		t.Fatalf("positive %v", positive)
	}
	fold, share := foldGrowth(rest, 2, positive)
	// folded: growths 1..14 (105) and falls -1..-8 (-36): signed 69.
	if fold.sum[0] != 69 || *share != 105.0/1275 {
		t.Fatalf("fold %v share %v", fold.sum[0], *share)
	}
}

func TestGrowthRankGivesTheFreePlacesToTheOtherSide(t *testing.T) {
	var list []growthItem
	for i := 0; i < 60; i++ {
		list = append(list, growthRowOf("u"+string(rune('A'+i/26))+string(rune('a'+i%26)), float64(i+1)))
	}
	list = append(list, growthRowOf("zz", -5))
	drawn, rest, after, _ := rankGrowth(list, 48)
	if len(drawn) != 48 || after != 47 || drawn[47].name != "zz" || len(rest) != 13 {
		t.Fatalf("drawn %d after %d rest %d last %s", len(drawn), after, len(rest), drawn[47].name)
	}
	list = list[:0]
	for i := 0; i < 5; i++ {
		list = append(list, growthRowOf("u"+string(rune('a'+i)), float64(i+1)))
	}
	for i := 0; i < 60; i++ {
		list = append(list, growthRowOf("d"+string(rune('A'+i/26))+string(rune('a'+i%26)), -float64(i+1)))
	}
	drawn, rest, after, _ = rankGrowth(list, 48)
	if len(drawn) != 48 || after != 5 || len(rest) != 17 {
		t.Fatalf("drawn %d after %d rest %d", len(drawn), after, len(rest))
	}
}

// growthCellsRef is the growth of a series from all its points together (the first form of growthCells), the reference of the run.
func growthCellsRef(pts []series.Point, from, to int64, cols int) ([]float64, []bool) {
	out, has := make([]float64, cols), make([]bool, cols)
	first, last := make([]float64, cols), make([]float64, cols)
	var before float64
	known, lastT := false, int64(0)
	for i, p := range pts {
		if i > 0 && p.T <= lastT {
			continue
		}
		lastT = p.T
		if p.T >= to {
			break
		}
		if p.T < from {
			before, known = float64(p.V), true
			continue
		}
		c := int((p.T - from) * int64(cols) / (to - from))
		if c >= cols {
			continue
		}
		if !has[c] {
			first[c], has[c] = float64(p.V), true
		}
		last[c] = float64(p.V)
	}
	for c := range out {
		if !has[c] {
			continue
		}
		base := first[c]
		if known {
			base = before
		}
		out[c], before, known = last[c]-base, last[c], true
	}
	return out, has
}

// A series fed block by block gives the cells of the same series taken whole, whatever the cut into blocks (with gaps, repeats
// and points out of the period).
func TestGrowthRunGivesTheCellsOfTheWholeSeries(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	for round := 0; round < 200; round++ {
		var pts []series.Point
		ts := int64(500)
		for i := rng.Intn(60); i > 0; i-- {
			ts += int64(rng.Intn(80)) // 0 gives a repeat
			pts = append(pts, pt(ts, int64(rng.Intn(1000))))
		}
		cols := 1 + rng.Intn(6)
		want, wantHas := growthCellsRef(pts, 1000, 1400, cols)
		run := newGrowthRun(1000, 1400, cols)
		for rest := pts; len(rest) > 0; {
			n := min(1+rng.Intn(7), len(rest))
			run.feed(rest[:n])
			rest = rest[n:]
		}
		got, gotHas := run.cells()
		if !slices.Equal(got, want) || !slices.Equal(gotHas, wantHas) {
			t.Fatalf("round %d: %v %v, want %v %v", round, got, gotHas, want, wantHas)
		}
	}
}

// A series of 300,000 points keeps the size of its columns, not of its points.
func TestGrowthRunKeepsNoPoints(t *testing.T) {
	var before, held runtime.MemStats
	run := newGrowthRun(0, 300_000, 4)
	runtime.GC()
	runtime.ReadMemStats(&before)
	for b := int64(0); b < 1000; b++ {
		blk := make([]series.Point, 300)
		for i := range blk {
			blk[i] = pt(b*300+int64(i), b*300+int64(i))
		}
		run.feed(blk)
	}
	runtime.GC()
	runtime.ReadMemStats(&held)
	if got, _ := run.cells(); len(got) != 4 {
		t.Fatalf("cells: %v", got)
	}
	if grown := int64(held.HeapAlloc) - int64(before.HeapAlloc); grown > 1<<20 {
		t.Errorf("the run holds %d bytes for 300,000 points", grown)
	}
}

func TestGrowthRankKeepsThreeQuartersOfTheRowsAsked(t *testing.T) {
	var list []growthItem
	for i := 0; i < 200; i++ {
		list = append(list, growthRowOf(fmt.Sprintf("u%03d", i), float64(i+1)), growthRowOf(fmt.Sprintf("d%03d", i), -float64(i+1)))
	}
	drawn, rest, after, _ := rankGrowth(list, 200)
	if len(drawn) != 200 || after != 150 || len(rest) != 200 {
		t.Fatalf("drawn %d after %d rest %d", len(drawn), after, len(rest))
	}
}
