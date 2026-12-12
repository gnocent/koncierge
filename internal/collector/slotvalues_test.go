package collector

import (
	"testing"

	"koncierge/internal/series"
	"koncierge/internal/store"
)

// SlotValues gives the measure of the slots asked and nothing else: a slot with none stays
// missing though an earlier one has a value, and what is still in memory wins over the store.
func TestSlotValuesNeverFallsBackOnAnEarlierSlot(t *testing.T) {
	r := newRig(t)
	const step = int64(StepAgg)
	day := series.DayStart(start.Unix())
	vals := make([]int64, 86400/step)
	for i := range vals {
		vals[i] = series.Missing
	}
	slot := func(h, m int) int64 { return day + int64(h*3600+m*60) }
	idx := func(t int64) int { return int((t - day) / step) }
	vals[idx(slot(9, 0))] = 100 // the slot before the hole
	vals[idx(slot(10, 0))] = 200
	vals[idx(slot(10, 10))] = 400 // 10:05 is a hole
	block := store.SeriesBlock{Key: "k", Start: day, Step: int32(step), Data: series.Encode(day, int32(step), vals)}
	if err := r.hist.PutSeries(r.ctx, KindTopicBytes, []store.SeriesBlock{block}); err != nil {
		t.Fatal(err)
	}
	got, err := r.coll.SlotValues(r.ctx, KindTopicBytes, []string{"k", "absent"}, []int64{slot(10, 0), slot(10, 5), slot(10, 10), slot(8, 0)})
	if err != nil {
		t.Fatal(err)
	}
	row := got["k"]
	if len(row) != 4 || row[0] != 200 || row[1] != series.Missing || row[2] != 400 || row[3] != series.Missing {
		t.Fatalf("%v", row)
	}
	if _, ok := got["absent"]; ok {
		t.Error("a key without any of the slots is in the answer")
	}

	// The block in progress wins on the same slot.
	r.coll.bufMu.Lock()
	r.coll.aggTopicBytes.Add("k", slot(10, 0), 250)
	r.coll.aggTopicBytes.Add("m", slot(10, 5), 7)
	r.coll.bufMu.Unlock()
	got, err = r.coll.SlotValues(r.ctx, KindTopicBytes, []string{"k", "m"}, []int64{slot(10, 0), slot(10, 5)})
	if err != nil {
		t.Fatal(err)
	}
	if row := got["k"]; row[0] != 250 || row[1] != series.Missing {
		t.Errorf("k: %v", row)
	}
	if row := got["m"]; row[0] != series.Missing || row[1] != 7 {
		t.Errorf("m: %v", row)
	}
}
