package series

import (
	"math"
	"testing"
)

// hourly is a 15 s block starting at 36000 (10:00) with gaps: slots 0, 2, 3
// and 239 present.
func hourly() Block {
	vals := missingSlice(240)
	vals[0], vals[2], vals[3], vals[239] = 10, 12, 13, 99
	return Block{Start: 36000, Step: 15, Vals: vals}
}

func TestBlockBasics(t *testing.T) {
	b := hourly()
	if b.Len() != 240 || b.End() != 39600 || b.Present() != 4 {
		t.Fatalf("Len %d End %d Present %d", b.Len(), b.End(), b.Present())
	}
	var zero Block
	if zero.Len() != 0 || zero.End() != 0 || zero.Present() != 0 {
		t.Fatal("zero block")
	}
	if _, ok := zero.At(0); ok {
		t.Fatal("zero At")
	}
	if _, _, ok := zero.LastAtOrBefore(0); ok {
		t.Fatal("zero LastAtOrBefore")
	}
	if zero.Points(math.MinInt64, math.MaxInt64) != nil {
		t.Fatal("zero Points")
	}
}

func TestBlockAt(t *testing.T) {
	b := hourly()
	cases := []struct {
		t    int64
		v    int64
		want bool
	}{
		{35999, 0, false}, {36000, 10, true}, {36014, 10, true}, {36015, 0, false},
		{36030, 12, true}, {36044, 12, true}, {36045, 13, true}, {39585, 99, true},
		{39599, 99, true}, {39600, 0, false}, {math.MinInt64, 0, false}, {math.MaxInt64, 0, false},
	}
	for _, c := range cases {
		v, ok := b.At(c.t)
		if ok != c.want || (ok && v != c.v) {
			t.Errorf("At(%d) = %d, %v; want %d, %v", c.t, v, ok, c.v, c.want)
		}
	}
}

func TestBlockLastAtOrBefore(t *testing.T) {
	b := hourly()
	cases := []struct {
		t      int64
		ts, v  int64
		wantOK bool
	}{
		{35999, 0, 0, false}, {36000, 36000, 10, true}, {36014, 36000, 10, true},
		{36015, 36000, 10, true}, {36029, 36000, 10, true}, {36030, 36030, 12, true},
		{36045, 36045, 13, true}, {39584, 36045, 13, true}, {39585, 39585, 99, true},
		{39600, 39585, 99, true}, {math.MaxInt64, 39585, 99, true}, {math.MinInt64, 0, 0, false},
	}
	for _, c := range cases {
		ts, v, ok := b.LastAtOrBefore(c.t)
		if ok != c.wantOK || (ok && (ts != c.ts || v != c.v)) {
			t.Errorf("LastAtOrBefore(%d) = %d, %d, %v; want %d, %d, %v", c.t, ts, v, ok, c.ts, c.v, c.wantOK)
		}
	}
	empty := Block{Start: 0, Step: 15, Vals: missingSlice(3)}
	if _, _, ok := empty.LastAtOrBefore(100); ok {
		t.Fatal("all missing")
	}
}

func TestBlockPoints(t *testing.T) {
	b := hourly()
	all := []Point{{36000, 10}, {36030, 12}, {36045, 13}, {39585, 99}}
	cases := []struct {
		from, to int64
		want     []Point
	}{
		{math.MinInt64, math.MaxInt64, all},
		{36000, 39600, all},
		{36001, 39600, all[1:]},
		{36000, 39585, all[:3]},
		{36000, 39586, all},
		{36030, 36046, all[1:3]},
		{36031, 36045, nil},
		{39600, 40000, nil},
		{0, 36000, nil},
		{36050, 36040, nil},
	}
	for _, c := range cases {
		got := b.Points(c.from, c.to)
		if len(got) != len(c.want) {
			t.Errorf("Points(%d, %d) = %v, want %v", c.from, c.to, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("Points(%d, %d) = %v, want %v", c.from, c.to, got, c.want)
				break
			}
		}
	}
}

func TestDownsample15to60(t *testing.T) {
	vals := missingSlice(240)
	for i := range vals {
		if i%7 != 3 { // slot 3 of each group of 7 missing
			vals[i] = int64(i) * 100
		}
	}
	vals[4], vals[5], vals[6], vals[7] = Missing, Missing, Missing, Missing // minute 1 entirely missing
	src := Block{Start: 36000, Step: 15, Vals: vals}
	got := Downsample(src, 60)
	if got.Start != 36000 || got.Step != 60 || got.Len() != 60 || got.End() != src.End() {
		t.Fatalf("got start %d step %d len %d", got.Start, got.Step, got.Len())
	}
	for m := 0; m < 60; m++ {
		want := Missing
		for i := m * 4; i < m*4+4; i++ {
			if vals[i] != Missing {
				want = vals[i]
			}
		}
		if got.Vals[m] != want {
			t.Fatalf("minute %d: got %d, want %d", m, got.Vals[m], want)
		}
	}
	if got.Vals[1] != Missing {
		t.Fatal("minute 1 should be missing")
	}
}

func TestDownsample60to300(t *testing.T) {
	vals := make([]int64, 60)
	for i := range vals {
		vals[i] = int64(1000 + i)
	}
	got := Downsample(Block{Start: 36000, Step: 60, Vals: vals}, 300)
	if got.Len() != 12 || got.Start != 36000 {
		t.Fatalf("got len %d start %d", got.Len(), got.Start)
	}
	for i, v := range got.Vals {
		if v != int64(1000+i*5+4) {
			t.Fatalf("slot %d: got %d", i, v)
		}
	}
}

func TestDownsampleUnaligned(t *testing.T) {
	// Starts 30 s into a minute: the first new slot starts on the minute
	// before and the last is partial.
	src := Block{Start: 36030, Step: 15, Vals: []int64{1, 2, 3, 4, 5}} // 36030..36105
	got := Downsample(src, 60)
	if got.Start != 36000 || got.Len() != 2 {
		t.Fatalf("got start %d len %d", got.Start, got.Len())
	}
	if got.Vals[0] != 2 || got.Vals[1] != 5 {
		t.Fatalf("got %v", got.Vals)
	}
	same := Downsample(src, 15)
	equalBlock(t, src, same)
	empty := Downsample(Block{Start: 36000, Step: 15}, 60)
	if empty.Len() != 0 || empty.Step != 60 {
		t.Fatalf("empty: %+v", empty)
	}
	mustPanic(t, "smaller step", func() { Downsample(src, 5) })
	mustPanic(t, "not a multiple", func() { Downsample(src, 20) })
	mustPanic(t, "zero block", func() { Downsample(Block{}, 60) })
}

func TestMergeWithGaps(t *testing.T) {
	a := Block{Start: 0, Step: 60, Vals: []int64{1, 2, Missing}} // 0..180
	c := Block{Start: 300, Step: 60, Vals: []int64{Missing, 7}}  // 300..420
	d := Block{Start: 420, Step: 60, Vals: []int64{8}}           // 420..480, contiguous with c
	got := Merge(c, Block{Step: 60}, a, d)
	want := Block{Start: 0, Step: 60, Vals: []int64{1, 2, Missing, Missing, Missing, Missing, 7, 8}}
	equalBlock(t, want, got)
	if got.Points(0, 480)[2].T != 360 {
		t.Fatalf("points %v", got.Points(0, 480))
	}
}

func TestMergeOverlapAndEmpty(t *testing.T) {
	a := Block{Start: 0, Step: 15, Vals: []int64{1, 2, 3}}
	b := Block{Start: 15, Step: 15, Vals: []int64{20, Missing}}
	got := Merge(a, b)
	equalBlock(t, Block{Start: 0, Step: 15, Vals: []int64{1, 20, 3}}, got)
	got = Merge(b, a)
	equalBlock(t, Block{Start: 0, Step: 15, Vals: []int64{1, 2, 3}}, got)
	if m := Merge(); m.Len() != 0 || m.Step != 0 {
		t.Fatalf("Merge() = %+v", m)
	}
	if m := Merge(Block{Step: 15}, Block{Step: 60}); m.Len() != 0 {
		t.Fatalf("empty blocks: %+v", m)
	}
	single := Merge(a)
	equalBlock(t, a, single)
	single.Vals[0] = 42
	if a.Vals[0] != 1 {
		t.Fatal("Merge must copy")
	}
	mustPanic(t, "step mismatch", func() { Merge(a, Block{Start: 0, Step: 60, Vals: []int64{1}}) })
}

func TestSpans(t *testing.T) {
	cases := []struct {
		t, hour, day int64
	}{
		{0, 0, 0}, {1, 0, 0}, {3599, 0, 0}, {3600, 3600, 0}, {86399, 82800, 0}, {86400, 86400, 86400},
		{-1, -3600, -86400}, {-3600, -3600, -86400}, {-86401, -90000, -172800},
		{1_800_000_123, 1_800_000_000, 1_799_971_200},
	}
	for _, c := range cases {
		if h := HourStart(c.t); h != c.hour {
			t.Errorf("HourStart(%d) = %d, want %d", c.t, h, c.hour)
		}
		if d := DayStart(c.t); d != c.day {
			t.Errorf("DayStart(%d) = %d, want %d", c.t, d, c.day)
		}
	}
	if SlotsPerHour(15) != 240 || SlotsPerHour(60) != 60 || SlotsPerHour(300) != 12 {
		t.Fatal("SlotsPerHour")
	}
	if SpanStart(86400+300, 86400) != 86400 {
		t.Fatal("SpanStart")
	}
}
