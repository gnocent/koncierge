package clusters

import (
	"encoding/json"
	"fmt"
	"testing"

	"koncierge/internal/sim"
)

func quadShape(size string, names []string, xs, ys, sizes map[string]float64) *quadrantData {
	q := &quadrantData{Size: size, Points: []quadrantPoint{}}
	quadrantShape(q, names, xs, ys, sizes)
	return q
}

func TestQuadrantShapeZeroAndMissingY(t *testing.T) {
	q := quadShape("", []string{"a", "b", "c"},
		map[string]float64{"a": 0, "b": 4, "c": 8},
		map[string]float64{"a": 1, "c": 3}, nil)
	if len(q.Points) != 2 || q.Points[0].Name != "a" || q.Points[1].Name != "c" {
		t.Fatalf("points %+v", q.Points)
	}
	if q.Points[0].X == nil || *q.Points[0].X != 0 {
		t.Errorf("a zero stays a zero: %+v", q.Points[0])
	}
	if q.Points[0].Size != nil {
		t.Errorf("no size measure, size must be null")
	}
	if q.MedianX != 4 || q.MedianY != 2 {
		t.Errorf("medians x %v y %v, want 4 and 2 (mean of the two kept)", q.MedianX, q.MedianY)
	}
	if q.LogX || q.LogY {
		t.Errorf("no log expected")
	}
}

func TestQuadrantShapeLogRatio(t *testing.T) {
	for _, c := range []struct {
		hi   float64
		want bool
	}{{100, false}, {101, true}} {
		q := quadShape("", []string{"a", "b", "z"},
			map[string]float64{"a": 1, "b": c.hi, "z": 0},
			map[string]float64{"a": 1, "b": 2, "z": 3}, nil)
		if q.LogX != c.want || q.LogY {
			t.Errorf("ratio %v: log_x %v log_y %v, want %v and false", c.hi, q.LogX, q.LogY, c.want)
		}
	}
}

func TestQuadrantShapeSizeAndHot(t *testing.T) {
	names := []string{"a", "b", "c"}
	xs := map[string]float64{"a": 1, "b": 2, "c": 3}
	ys := map[string]float64{"a": 1, "b": 2, "c": 3}
	sizes := map[string]float64{"a": 2e6, "b": 1e6}
	q := quadShape("group_lag", names, xs, ys, sizes)
	if !q.Points[0].Hot || q.Points[1].Hot || q.Points[2].Hot {
		t.Errorf("hot: %+v", q.Points)
	}
	if q.Points[2].Size != nil {
		t.Errorf("unknown size must be null")
	}
	if q := quadShape("topic_size", names, xs, ys, sizes); q.Points[0].Hot {
		t.Errorf("a size that is not a lag is never hot")
	}
}

func TestQuadrantShapeEmpty(t *testing.T) {
	q := quadShape("", nil, nil, nil, nil)
	if len(q.Points) != 0 || q.MedianX != 0 || q.LogX {
		t.Errorf("%+v", q)
	}
}

// overCap makes a pattern of 3 topics ev.00.., puts the block, then grows the pattern to total topics whose rate rises
// with the name (the last by the alphabet are the first by the measure), and returns the raw answer of the block.
func (r *rig) overCap(id string, total int, b map[string]any) string {
	r.t.Helper()
	mk := func(from, to int) {
		for i := from; i < to; i++ {
			if err := r.sim.CreateTopic(sim.TopicSpec{Name: fmt.Sprintf("ev.%02d", i), Partitions: 1, RF: 3, RateMsgsPerSec: float64(100 * (i + 1))}); err != nil {
				r.t.Fatal(err)
			}
		}
	}
	mk(0, 3)
	r.run(4 * 40)
	b["clusters"], b["object"] = []string{"demo"}, "topic"
	b["selection"] = map[string]any{"mode": "pattern", "pattern": "ev.*"}
	if code := r.putBlock(dashAlice, id, b); code != 200 {
		r.t.Fatalf("put %s: %d", id, code)
	}
	mk(3, total)
	r.run(4 * 40)
	code, _, raw := r.readData(dashAlice, dashPath, id)
	if code != 200 {
		r.t.Fatalf("data %s: %d %s", id, code, raw)
	}
	return raw
}

// The first by the measure are kept, not the first by the alphabet: ev.00 is the smallest.
func noSmallest(t *testing.T, names []string, more, want int) {
	t.Helper()
	if more != want {
		t.Errorf("more %d, want %d", more, want)
	}
	for _, n := range names {
		if n == "ev.00" {
			t.Errorf("the smallest topic is kept: %v", names)
		}
	}
}

func TestQuadrantCapsTheObjectsAndCountsTheOthers(t *testing.T) {
	r := newRig(t)
	raw := r.overCap("q", 35, map[string]any{"form": "quadrant", "measure": "topic_rate", "measure_y": "topic_size", "reduce": "each", "window": "now"})
	var a struct {
		More     int `json:"more"`
		Quadrant struct {
			Points []quadrantPoint `json:"points"`
		} `json:"quadrant"`
	}
	if err := json.Unmarshal([]byte(raw), &a); err != nil {
		t.Fatal(err)
	}
	if len(a.Quadrant.Points) == 0 || len(a.Quadrant.Points) > 30 {
		t.Fatalf("points %d", len(a.Quadrant.Points))
	}
	names := []string{}
	for _, p := range a.Quadrant.Points {
		names = append(names, p.Name)
	}
	noSmallest(t, names, a.More, 5)
}
