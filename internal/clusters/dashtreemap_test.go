package clusters

import (
	"fmt"
	"math"
	"testing"

	"koncierge/internal/dashboard"
)

func tmNear(a *float64, want float64) bool { return a != nil && math.Abs(*a-want) < 1e-9 }

func TestTreemapCellsTwelveTopicsByValue(t *testing.T) {
	vals := map[string]float64{}
	var names []string
	for i := 0; i < 12; i++ {
		n := fmt.Sprintf("t%02d", i)
		names = append(names, n)
		vals[n] = float64(100 * (i + 1))
	}
	objs, others := treemapCells(names, vals, vals, nil)
	if len(objs) != 12 || others != nil || objs[0].Name != "t11" || objs[11].Name != "t00" {
		t.Fatalf("%d objects, others %v, first %s", len(objs), others, objs[0].Name)
	}
	if objs[0].Growth != nil {
		t.Errorf("no point in the window: no growth")
	}
}

func TestTreemapCellsCapsAtThirtyWithOthers(t *testing.T) {
	vals := map[string]float64{}
	var names []string
	for i := 0; i < 35; i++ {
		n := fmt.Sprintf("t%02d", i)
		names = append(names, n)
		vals[n] = float64(i + 1)
	}
	objs, others := treemapCells(names, vals, vals, nil)
	// the 29 biggest are t06..t34; the 6 others are 1..6
	if len(objs) != 29 || others == nil || others.Count != 6 || others.Value != 21 || objs[28].Name != "t06" {
		t.Fatalf("%d objects, others %+v", len(objs), others)
	}
	if objs, others = treemapCells(names[:30], vals, vals, nil); len(objs) != 30 || others != nil {
		t.Errorf("30 topics are all kept: %d %v", len(objs), others)
	}
}

func TestTreemapCellsGrowth(t *testing.T) {
	vals := map[string]float64{"up": 1000, "down": 800, "flat": 500, "new": 300, "nowin": 200, "nosize": 100}
	sizes := map[string]float64{"up": 1000, "down": 800, "flat": 500, "new": 300, "nowin": 200}
	deltas := map[string]float64{"up": 250, "down": -200, "flat": 0, "new": 300, "nosize": 10}
	objs, _ := treemapCells([]string{"up", "down", "flat", "new", "nowin", "nosize"}, vals, sizes, deltas)
	by := map[string]dataObject{}
	for _, o := range objs {
		by[o.Name] = o
	}
	if !tmNear(by["up"].Growth, 250.0/750) || !tmNear(by["down"].Growth, -200.0/1000) || !tmNear(by["flat"].Growth, 0) {
		t.Errorf("growth: up %v down %v flat %v", by["up"].Growth, by["down"].Growth, by["flat"].Growth)
	}
	if by["new"].Growth != nil || by["nowin"].Growth != nil || by["nosize"].Growth != nil {
		t.Errorf("zero base, no point in the window and no size have no growth")
	}
}

func TestTreemapCellsTopicWithoutValueIsKeptLastAndCounted(t *testing.T) {
	vals := map[string]float64{"a": 5, "b": 3}
	objs, _ := treemapCells([]string{"zz", "b", "a"}, vals, vals, nil)
	if len(objs) != 3 || objs[2].Name != "zz" || objs[2].Value != nil || objs[0].Value == nil {
		t.Errorf("%+v", objs)
	}
	// past the cap, the topics with no value are counted in "others", not lost
	names := []string{}
	all := map[string]float64{}
	for i := 0; i < 31; i++ {
		n := fmt.Sprintf("t%02d", i)
		names = append(names, n)
		if i < 30 {
			all[n] = 10
		}
	}
	_, others := treemapCells(names, all, all, nil)
	if others == nil || others.Count != 2 || others.Value != 10 {
		t.Errorf("others %+v", others)
	}
	if one, o := treemapCells([]string{"solo"}, map[string]float64{"solo": 1}, nil, nil); len(one) != 1 || o != nil {
		t.Errorf("single topic: %v %v", one, o)
	}
}

func TestTreemapDataOnTheRig(t *testing.T) {
	r, h := newValuesRig(t)
	names := r.c.coll.Latest().Topology.TopicNames()
	for _, measure := range []string{"topic_size", "topic_rate"} {
		m := measureOf(t, measure)
		b := dashboard.Block{Form: "treemap", Object: "topic", Measure: measure, Reduce: "each", Window: "24h"}
		out, err := h.treemapData(r.ctx, r.c, b, m, names, map[string]bool{"orders": true}, blockData{Form: "treemap", Objects: []dataObject{}})
		if err != nil || len(out.Objects) != len(names)-1 || out.Others != nil {
			t.Fatalf("%s: %d objects %v", measure, len(out.Objects), err)
		}
		withGrowth := 0
		for i, o := range out.Objects {
			if o.Name == "orders" {
				t.Errorf("%s: a gone topic is not drawn", measure)
			}
			if i > 0 && o.Value != nil && out.Objects[i-1].Value != nil && *o.Value > *out.Objects[i-1].Value {
				t.Errorf("%s: not by decreasing value", measure)
			}
			if o.Growth != nil {
				withGrowth++
			}
		}
		if withGrowth == 0 {
			t.Errorf("%s: the colour is the growth of the size, whatever the measure", measure)
		}
	}
}
