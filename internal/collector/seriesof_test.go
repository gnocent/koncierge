package collector

import (
	"slices"
	"testing"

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
