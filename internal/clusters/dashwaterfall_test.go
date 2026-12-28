package clusters

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"koncierge/internal/dashboard"
)

const wfH = int64(3600)

// Fixed hours: a window of 3 h from 0 to 3 h; the first hour is [0, 1 h), the last is (2 h, 3 h].
func wfSeries(first, last *float64) []CurvePoint {
	var p []CurvePoint
	if first != nil {
		p = append(p, CurvePoint{T: 0, V: *first}, CurvePoint{T: 600, V: *first})
	}
	p = append(p, CurvePoint{T: wfH + 1800, V: 999})
	if last != nil {
		p = append(p, CurvePoint{T: 2*wfH + 600, V: *last}, CurvePoint{T: 3 * wfH, V: *last})
	}
	return p
}

func wfv(v float64) *float64 { return &v }

func TestWaterfallAppearedDisappeared(t *testing.T) {
	w := waterfallOf("p", "u", 0, 3*wfH, map[string][]CurvePoint{
		"stay": wfSeries(wfv(10), wfv(12)),
		"new":  wfSeries(nil, wfv(5)),
		"gone": wfSeries(wfv(7), nil),
		"none": {{T: wfH + 100, V: 50}}, // between the two hours: left out
	})
	if w.Start == nil || *w.Start != 17 || *w.End != 17 || len(w.Steps) != 3 || w.Others != 0 {
		t.Fatalf("%+v", w)
	}
	want := map[string]float64{"stay": 2, "new": 5, "gone": -7}
	for _, s := range w.Steps {
		if want[s.Name] != s.Delta {
			t.Errorf("%s delta %v", s.Name, s.Delta)
		}
	}
	if w.Steps[0].Name != "gone" || w.Steps[1].Name != "new" || w.Steps[2].Name != "stay" {
		t.Errorf("order %+v", w.Steps)
	}
}

func TestWaterfallMoreThanFiveAndTies(t *testing.T) {
	by := map[string][]CurvePoint{}
	for i, n := range []string{"g", "f", "e", "d", "c", "b", "a"} {
		by[n] = wfSeries(wfv(1), wfv(1+float64(i/2+1))) // deltas 1 1 2 2 3 3 4 : g f=1, e d=2, c b=3, a=4
	}
	by["a"] = wfSeries(wfv(0), wfv(4))
	w := waterfallOf("p", "u", 0, 3*wfH, by)
	var names []string
	for _, s := range w.Steps {
		names = append(names, s.Name)
	}
	if len(names) != 5 || names[0] != "a" || names[1] != "b" || names[2] != "c" || names[3] != "d" || names[4] != "e" {
		t.Fatalf("named %v", names)
	}
	if w.Others != 2 || w.OthersDelta != 2 {
		t.Errorf("others %d %v", w.Others, w.OthersDelta)
	}
}

// A cluster younger than the window: nothing in the first hour, the block is empty.
func TestWaterfallYoungCluster(t *testing.T) {
	w := waterfallOf("p", "u", 0, 3*wfH, map[string][]CurvePoint{"a": wfSeries(nil, wfv(5))})
	if w.Start != nil || w.End != nil || len(w.Steps) != 0 || w.Steps == nil {
		t.Errorf("%+v", w)
	}
	w = waterfallOf("p", "u", 0, 3*wfH, nil)
	if len(w.Steps) != 0 || w.Steps == nil {
		t.Errorf("%+v", w)
	}
}

// On a long window the points of a read are as coarse as the window is long: only the reads of the first and of the
// last hour give points inside them.
func TestWaterfallSeriesReadsTheTwoHours(t *testing.T) {
	for _, days := range []int64{7, 15} {
		to := days * 24 * wfH
		var ranges [][2]int64
		read := func(f, e int64) (map[string][]CurvePoint, error) {
			ranges = append(ranges, [2]int64{f, e})
			if e-f > 2*wfH { // a coarse read: one point per 72 min, none in the first hour
				return map[string][]CurvePoint{"a": {{T: f + 4320, V: 1}}}, nil
			}
			return map[string][]CurvePoint{"a": {{T: f + 600, V: 4}, {T: e, V: float64(e - f)}}}, nil
		}
		by, err := waterfallSeries(0, to, read)
		if err != nil {
			t.Fatal(err)
		}
		if len(ranges) != 2 || ranges[0] != [2]int64{0, wfH} || ranges[1] != [2]int64{to - wfH, to} {
			t.Fatalf("%d d: reads %v", days, ranges)
		}
		w := waterfallOf("p", "u", 0, to, by)
		if w.Start == nil || len(w.Steps) != 1 || w.Steps[0].Name != "a" {
			t.Errorf("%d d: %+v", days, w)
		}
	}
}

// A topic deleted in the window is a child that starts with its share and ends at 0: a negative step at its name.
func TestWaterfallGoneChildIsAStep(t *testing.T) {
	child := dashboard.Measure{Name: "topic_size"}
	keys, labels := withGone(child, []string{"a"}, []string{"a"}, []string{"a", "old"})
	if len(keys) != 2 || labels[1] != "old" || keys[1] != "old" {
		t.Fatalf("keys %v labels %v", keys, labels)
	}
	w := waterfallOf("c", "bytes", 0, 3*wfH, map[string][]CurvePoint{"a": wfSeries(wfv(10), wfv(10)), "old": wfSeries(wfv(500), nil)})
	if len(w.Steps) != 2 || w.Steps[0].Name != "old" || w.Steps[0].Delta != -500 {
		t.Errorf("steps %+v", w.Steps)
	}
}

// A broker that stopped leaves a topic with a copy on it, and the disks, with the last size they had: the size of the
// cluster does not lose them as a step.
func TestWaterfallSizeKeepsWhatAStoppedBrokerHolds(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.clk.Advance(30 * time.Hour)
	now := r.clk.Now()
	from, last := now.Add(-26*time.Hour), now.Add(-3*time.Hour)
	topics := r.c.coll.Latest().Topology.TopicNames()
	ts, _ := dashboard.MeasureByName("topic_size")
	bd, _ := dashboard.MeasureByName("broker_disk")
	r.seedSeries(ts.Kind, seriesKey(ts, topics[0]), from, last, func(time.Time) float64 { return 100 })
	for _, b := range r.c.coll.Latest().Topology.Brokers {
		r.seedSeries(bd.Kind, seriesKey(bd, strconv.Itoa(int(b.ID))), from, last, func(time.Time) float64 { return 50 })
	}
	raw := r.rawDataNull("wf", map[string]any{"form": "waterfall", "clusters": []string{"demo"}, "object": "cluster",
		"selection": map[string]any{"mode": "all"}, "measure": "cluster_size", "window": "24h"})
	var a struct {
		Waterfall *waterfallData `json:"waterfall"`
	}
	if err := json.Unmarshal([]byte(raw), &a); err != nil || a.Waterfall == nil || a.Waterfall.Start == nil {
		t.Fatalf("answer %s: %v", raw, err)
	}
	w := a.Waterfall
	if *w.Start != *w.End || w.Rest != 0 {
		t.Errorf("disks %v to %v, rest %v", *w.Start, *w.End, w.Rest)
	}
	for _, s := range w.Steps {
		if s.Name == topics[0] && s.Delta != 0 {
			t.Errorf("topic %s: step %v", s.Name, s.Delta)
		}
	}
}
