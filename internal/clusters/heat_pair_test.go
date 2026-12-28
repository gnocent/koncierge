package clusters

import (
	"context"
	"testing"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/series"
	"koncierge/internal/store"
)

// A delay older than the series of the ends dates (72 h) has the age that the list says: the one kept by topic. The worst
// partition of the topic takes it, in every column and at the date of the view; a topic that keeps none stays a lower bound.
func TestLagGridOlderThanTheEndsTakesTheAgeOfTheList(t *testing.T) {
	r := newRig(t)
	now := series.SpanStart(r.clk.Now().Unix(), 3600)
	begin := now - 4*3600
	const kept = 400_000 // seconds: 4 d 15 h, past what the ends keep
	var blocks []store.SeriesBlock
	buf := series.NewBuffer(collector.StepAgg, 86400)
	for ts := series.SpanStart(begin-int64(collector.StepAgg), 86400); ts < now; ts += int64(collector.StepAgg) {
		buf.Add("g|t", ts, kept)
	}
	for _, b := range append(buf.Finished(), buf.Dirty()...) {
		blocks = append(blocks, store.SeriesBlock{Key: b.Key, Start: b.Start, Step: collector.StepAgg, Data: b.Data})
	}
	if err := r.c.hist.PutSeries(r.ctx, collector.KindGroupPairBehind, blocks); err != nil {
		t.Fatal(err)
	}
	// Two topics whose end had passed the position before the first point: "t" has an age kept, "u" has none.
	open := func(topic string, id int32) heatRanked {
		cells := []int64{3600, 3700, 3800}
		return heatRanked{topic: topic, id: id, behind: cells, open: true, age: 3800}
	}
	ranked := []heatRanked{open("t", 0), open("t", 1), open("u", 0)}
	ranked[1].behind, ranked[1].age = []int64{4000, 4100, 4200}, 4200
	h := &handlers{reg: r.reg}
	first, colStep := begin, int64(3600)
	if err := h.completeBehind(context.Background(), r.c, "g", ranked, first, now-1, colStep, 3); err != nil {
		t.Fatal(err)
	}
	if got := ranked[1].behind; got[0] != kept || got[1] != kept || got[2] != kept || ranked[1].age != kept || ranked[1].open || !ranked[1].settled {
		t.Errorf("worst partition: %+v", ranked[1])
	}
	if p := ranked[0]; p.behind[2] != 3800 || p.age != 3800 || !p.open || !p.settled {
		t.Errorf("another partition of the topic keeps its own age, still a bound: %+v", p)
	}
	if p := ranked[2]; p.behind[0] != 3600 || !p.open || p.settled || p.openAt != nil {
		t.Errorf("a topic with no age kept: %+v", p)
	}
	// The sums of the grid: the age of the list, and no bound left.
	sums := newLagSums(3)
	sums.add(&ranked[0])
	sums.add(&ranked[1])
	if sums.Open || *sums.Behind[2] != kept {
		t.Errorf("sums of the topic: open %v behind %d", sums.Open, *sums.Behind[2])
	}
	sums.add(&ranked[2])
}

// The lag of a group is one sum, the one of the diagnosis: a topic whose end did not answer is still counted at its last end.
func TestLagOfRowsIsTheSumOfTheDiagnosis(t *testing.T) {
	rows := []diag.GroupLag{{Group: "g", Topic: "a", Lag: 500}, {Group: "g", Topic: "b", Lag: 1200}}
	if got := lagOfRows(rows); got != 1700 {
		t.Errorf("lag %d, want 1700", got)
	}
}

// behindCells dates a message as collector's marks do: by InterpolatedDate between the two points around its offset.
func TestBehindCellsAgeIsTheInterpolatedDate(t *testing.T) {
	first := heatFirst(100 * 3600)
	h := first + 2*heatStep
	end := block(h, 0, 60, 120, 180)
	got, _ := behindCells(end.Points(0, h+heatStep), block(h, 0, 60, 120, 90), first, h+heatStep, heatStep, heatHours)
	if want := h + 180 - collector.InterpolatedDate(h+60, 60, h+120, 120, 90); got[2] != want {
		t.Errorf("age %d, want %d", got[2], want)
	}
}
