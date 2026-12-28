package collector

import (
	"slices"
	"testing"
	"time"

	"koncierge/internal/series"
	"koncierge/internal/store"
)

// SeriesOf gives each key what Series gives it, stored and in memory, and a closed hour stored while the read goes by
// is not lost.
func TestSeriesOfGivesWhatSeriesGives(t *testing.T) {
	r := newRig(t)
	at := closeAnHour(r)
	hour := at - at%3600
	// Another hour of "t/1", stored: the second slice of the window.
	older := series.Encode(hour-3600, StepCoarse, func() []int64 {
		v := make([]int64, 60)
		for i := range v {
			v[i] = int64(i)
		}
		return v
	}())
	if err := r.hist.PutSeries(r.ctx, KindEnd, []store.SeriesBlock{{Key: "t/1", Start: hour - 3600, Step: StepCoarse, Data: older}}); err != nil {
		t.Fatal(err)
	}
	r.coll.afterStored = func() { r.coll.flush(r.ctx) }
	keys := []string{"t/0", "t/1", "absent"}
	got, err := r.coll.SeriesOf(r.ctx, KindEnd, keys, StepCoarse, hour-3600, hour+7200)
	if err != nil {
		t.Fatal(err)
	}
	r.coll.afterStored = nil
	if _, ok := got["absent"]; ok {
		t.Error("a key without a block is in the answer")
	}
	for _, key := range keys[:2] {
		want, err := r.coll.Series(r.ctx, KindEnd, key, StepCoarse, hour-3600, hour+7200)
		if err != nil {
			t.Fatal(err)
		}
		if g := got[key]; g.Start != want.Start || g.Step != want.Step || !slices.Equal(g.Vals, want.Vals) {
			t.Errorf("%s: SeriesOf %+v, Series %+v", key, g, want)
		}
	}
	if v, ok := got["t/0"].At(at); !ok || v != 10 {
		t.Errorf("the hour closed during the read: %v %v", v, ok)
	}
	if v, ok := got["t/1"].At(hour - 3600 + 5*60); !ok || v != 5 {
		t.Errorf("the stored hour: %v %v", v, ok)
	}
}

// FoldSeries gives what SeriesOf gives, block by block and without keeping them: a block in memory is laid over the stored one that starts
// where it does, and when it runs past it (the stored one is shorter) its tail is kept.
func TestFoldSeriesLaysTheBlockInMemoryOverTheStoredOne(t *testing.T) {
	r := newRig(t)
	hour := start.Unix() - start.Unix()%3600
	// Stored: the first 30 minutes, 0 to 29. In memory: from the 20th minute to the 40th, 100 to 120, so the end of it runs past the stored block.
	stored := make([]int64, 30)
	for i := range stored {
		stored[i] = int64(i)
	}
	if err := r.hist.PutSeries(r.ctx, KindEnd, []store.SeriesBlock{{Key: "k/0", Start: hour, Step: StepCoarse, Data: series.Encode(hour, StepCoarse, stored)}}); err != nil {
		t.Fatal(err)
	}
	r.coll.bufMu.Lock()
	for j := 20; j <= 40; j++ {
		r.coll.coarseEnd.Add("k/0", hour+int64(j)*60, int64(100+j))
	}
	r.coll.bufMu.Unlock()
	want, err := r.coll.SeriesOf(r.ctx, KindEnd, []string{"k/0"}, StepCoarse, hour, hour+3600)
	if err != nil {
		t.Fatal(err)
	}
	var got []series.Block
	err = r.coll.FoldSeries(r.ctx, KindEnd, []string{"k/0", "absent"}, StepCoarse, hour, hour+3600, func(key string, b series.Block) {
		if key != "k/0" {
			t.Errorf("a block of %s", key)
		}
		b.Vals = slices.Clone(b.Vals) // reused after emit returns
		got = append(got, b)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("%d blocks, want one: %+v", len(got), got)
	}
	w := want["k/0"]
	if got[0].Start != w.Start || !slices.Equal(got[0].Vals, w.Vals) {
		t.Errorf("fold %v, SeriesOf %v", got[0].Vals, w.Vals)
	}
	// The slots past the stored block are the ones in memory, those before are the stored ones, the overlap is the memory's.
	for j, want := range map[int]int64{5: 5, 19: 19, 25: 125, 40: 140} {
		if v, ok := (series.Block{Start: got[0].Start, Step: got[0].Step, Vals: got[0].Vals}).At(hour + int64(j)*60); !ok || v != want {
			t.Errorf("slot %d: %v %v, want %d", j, v, ok, want)
		}
	}
}

// A slice cut by restarts, one stored block per run of the server and the last still in memory, is emitted once: a reader that sums what it
// is given (the curves of a flow) would count a measure once for each block of the day.
func TestFoldSeriesGivesASliceCutByRestartsOnce(t *testing.T) {
	r := newRig(t)
	day := series.DayStart(start.Unix())
	// Each run of the server writes under a segment of its own, the date it opened.
	restart := func() {
		if err := r.hist.Close(); err != nil {
			t.Fatal(err)
		}
		r.clk.Advance(time.Minute)
		r.open()
	}
	run := func(from, to int) store.SeriesBlock {
		v := make([]int64, to)
		for i := range v {
			v[i] = series.Missing
		}
		for i := from; i < to; i++ {
			v[i] = int64(i)
		}
		return store.SeriesBlock{Key: "t", Start: day, Step: StepAgg, Data: series.Encode(day, StepAgg, v)}
	}
	// Two runs before this one, each a segment of its own of the same day; a day before, closed by a single one.
	if err := r.hist.PutSeries(r.ctx, KindTopicEnd, []store.SeriesBlock{
		{Key: "t", Start: day - 86400, Step: StepAgg, Data: series.Encode(day-86400, StepAgg, []int64{7, 8, 9})}, run(0, 10)}); err != nil {
		t.Fatal(err)
	}
	restart()
	if err := r.hist.PutSeries(r.ctx, KindTopicEnd, []store.SeriesBlock{run(12, 20)}); err != nil {
		t.Fatal(err)
	}
	restart()
	r.coll.bufMu.Lock()
	for j := 22; j < 30; j++ {
		r.coll.aggTopicEnd.Add("t", day+int64(j)*int64(StepAgg), int64(j))
	}
	r.coll.bufMu.Unlock()
	want, err := r.coll.SeriesOf(r.ctx, KindTopicEnd, []string{"t"}, StepAgg, day, day+86400)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[int64]int{}
	var last int64
	err = r.coll.FoldSeries(r.ctx, KindTopicEnd, []string{"t"}, StepAgg, day-86400, day+86400, func(_ string, b series.Block) {
		if b.Start <= last {
			t.Errorf("the slice of %d comes after that of %d", b.Start, last)
		}
		last = b.Start
		for i, v := range b.Vals {
			if v == series.Missing {
				continue
			}
			at := b.Start + int64(i)*int64(b.Step)
			seen[at]++
			if b.Start == day {
				if w, ok := want["t"].At(at); !ok || w != v {
					t.Errorf("slot %d: %d, SeriesOf %d %v", i, v, w, ok)
				}
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(seen) != 3+10+8+8 {
		t.Errorf("%d slots, want 29", len(seen))
	}
	for at, n := range seen {
		if n != 1 {
			t.Errorf("the measure of %d is given %d times", at, n)
		}
	}
}
