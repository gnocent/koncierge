package clusters

import (
	"encoding/json"
	"testing"
	"time"
)

func rankingParis(t *testing.T) *time.Location {
	loc, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Skip("no zone data")
	}
	return loc
}

// Hour slices: the last one holds now (partial), bounds on whole local hours.
func TestRankingSlicesHours(t *testing.T) {
	loc := rankingParis(t)
	now := time.Date(2026, 12, 21, 14, 37, 0, 0, loc)
	starts, step := rankingSlices(now, loc, 6*time.Hour)
	if step != 3600 || len(starts) != 6 {
		t.Fatalf("step %d, %d slices", step, len(starts))
	}
	if want := time.Date(2026, 12, 21, 9, 0, 0, 0, loc).Unix(); starts[0] != want {
		t.Errorf("first %d, want %d", starts[0], want)
	}
	if want := time.Date(2026, 12, 21, 14, 0, 0, 0, loc).Unix(); starts[5] != want {
		t.Errorf("last %d, want %d", starts[5], want)
	}
}

// Over 7 days the slices are 6 h on 0, 6, 12, 18 h; over 15 days they are days from midnight.
func TestRankingSlicesSixHoursAndDays(t *testing.T) {
	loc := rankingParis(t)
	now := time.Date(2026, 12, 21, 17, 59, 0, 0, loc)
	starts, step := rankingSlices(now, loc, 7*24*time.Hour)
	if step != 6*3600 || len(starts) != 28 {
		t.Fatalf("step %d, %d slices", step, len(starts))
	}
	if want := time.Date(2026, 12, 21, 12, 0, 0, 0, loc).Unix(); starts[27] != want {
		t.Errorf("last %d, want noon", starts[27])
	}
	// just after 18 h the current slice changes
	starts, _ = rankingSlices(time.Date(2026, 12, 21, 18, 0, 0, 0, loc), loc, 7*24*time.Hour)
	if want := time.Date(2026, 12, 21, 18, 0, 0, 0, loc).Unix(); starts[27] != want {
		t.Errorf("last %d, want 18 h", starts[27])
	}
	starts, step = rankingSlices(now, loc, 15*24*time.Hour)
	if step != 86400 || len(starts) != 15 {
		t.Fatalf("step %d, %d slices", step, len(starts))
	}
	if want := time.Date(2026, 12, 21, 0, 0, 0, 0, loc).Unix(); starts[14] != want {
		t.Errorf("last %d, want midnight", starts[14])
	}
	if want := time.Date(2026, 12, 7, 0, 0, 0, 0, loc).Unix(); starts[0] != want {
		t.Errorf("first %d, want 7 Dec", starts[0])
	}
}

// Ties go by name, an unknown value has a null rank (and no gap in the others), the partial last slice is a mean of its
// points.
func TestRankingGrid(t *testing.T) {
	starts := []int64{1000, 2000, 3000}
	pts := map[string][]CurvePoint{
		"b": {{T: 1000, V: 5}, {T: 2500, V: 1}, {T: 2900, V: 3}, {T: 3100, V: 8}},
		"a": {{T: 1500, V: 5}, {T: 3000, V: 4}},
		"c": {{T: 900, V: 99}, {T: 1999, V: 7}, {T: 3500, V: 6}},
	}
	g := rankingGrid(starts, 1000, "msg/s", []string{"a", "b", "c"}, func(n string) []CurvePoint { return pts[n] })
	if g.From != 1000 || g.Step != 1000 || g.Unit != "msg/s" || len(g.Rows) != 3 {
		t.Fatalf("%+v", g)
	}
	rank := func(row, k int) int {
		if g.Rows[row].Ranks[k] == nil {
			return 0
		}
		return *g.Rows[row].Ranks[k]
	}
	// slice 0: a=5, b=5 (tie, a first), c=7 -> c, a, b
	if rank(0, 0) != 2 || rank(1, 0) != 3 || rank(2, 0) != 1 {
		t.Errorf("slice 0 ranks %d %d %d", rank(0, 0), rank(1, 0), rank(2, 0))
	}
	// slice 1: a unknown, b=2 (1 and 3), c unknown -> b alone
	if g.Rows[0].Ranks[1] != nil || g.Rows[0].Values[1] != nil || rank(1, 1) != 1 || g.Rows[2].Ranks[1] != nil {
		t.Errorf("slice 1 %+v", g.Rows)
	}
	if *g.Rows[1].Values[1] != 2 {
		t.Errorf("mean %v, want 2", *g.Rows[1].Values[1])
	}
	// slice 2 (the current one, partial): a=4, b=8, c=6
	if rank(1, 2) != 1 || rank(2, 2) != 2 || rank(0, 2) != 3 {
		t.Errorf("slice 2 ranks %d %d %d", rank(0, 2), rank(1, 2), rank(2, 2))
	}
}

func TestRankingCapsTheObjectsAndCountsTheOthers(t *testing.T) {
	r := newRig(t)
	raw := r.overCap("rk", 13, map[string]any{"form": "ranking", "measure": "topic_rate", "reduce": "each", "window": "6h"})
	var a struct {
		More    int          `json:"more"`
		Ranking *rankingData `json:"ranking"`
	}
	if err := json.Unmarshal([]byte(raw), &a); err != nil || a.Ranking == nil {
		t.Fatalf("%v %s", err, raw)
	}
	if len(a.Ranking.Rows) == 0 || len(a.Ranking.Rows) > dashRankingMax {
		t.Fatalf("rows %d", len(a.Ranking.Rows))
	}
	names := []string{}
	for _, row := range a.Ranking.Rows {
		names = append(names, row.Name)
	}
	noSmallest(t, names, a.More, 3)
}
