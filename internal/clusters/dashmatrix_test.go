package clusters

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"koncierge/internal/diag"
)

func TestMatrixShapeTwoGroupsOneCommonTopic(t *testing.T) {
	lags := []diag.GroupLag{
		{Group: "a", Topic: "x", Lag: 0},
		{Group: "a", Topic: "y", Lag: 5, Lost: true},
		{Group: "b", Topic: "x", Lag: 30},
		{Group: "b", Topic: "z", Unreadable: "share"}, // not drawn
		{Group: "other", Topic: "x", Lag: 999},        // not in the selection
	}
	m := matrixShape([]string{"a", "b", "c"}, map[string]string{"a": "Stable", "b": "Empty"}, lags)
	wantG := []matrixGroup{{"b", "Empty"}, {"a", "Stable"}, {"c", ""}} // c: no position, last, no bubble
	if !reflect.DeepEqual(m.Groups, wantG) {
		t.Errorf("groups %+v", m.Groups)
	}
	if !reflect.DeepEqual(m.Topics, []string{"x", "y"}) { // x: 30, y: 5; z is unreadable
		t.Errorf("topics %v", m.Topics)
	}
	wantP := []matrixPair{{G: 0, T: 0, Lag: 30}, {G: 1, T: 0}, {G: 1, T: 1, Lag: 5, Lost: true}}
	if !reflect.DeepEqual(m.Pairs, wantP) {
		t.Errorf("pairs %+v", m.Pairs)
	}
	if m.MoreGroups != 0 || m.MoreTopics != 0 {
		t.Errorf("more %+v", m)
	}
}

func TestMatrixShapeThirteenBySide(t *testing.T) {
	var names []string
	var lags []diag.GroupLag
	for i := 0; i < 13; i++ {
		names = append(names, fmt.Sprintf("g%02d", i))
		for j := 0; j < 13; j++ {
			lags = append(lags, diag.GroupLag{Group: fmt.Sprintf("g%02d", i), Topic: fmt.Sprintf("t%02d", j), Lag: int64(1 + i + j)})
		}
	}
	m := matrixShape(names, nil, lags)
	if len(m.Groups) != 12 || len(m.Topics) != 12 || m.MoreGroups != 1 || m.MoreTopics != 1 || len(m.Pairs) != 144 {
		t.Fatalf("%d groups, %d topics, %+v", len(m.Groups), len(m.Topics), m)
	}
	if m.Groups[0].Name != "g12" || m.Topics[0] != "t12" || m.Groups[11].Name != "g01" {
		t.Errorf("rank %v %v", m.Groups, m.Topics)
	}
	for i := 1; i < len(m.Pairs); i++ {
		p, q := m.Pairs[i-1], m.Pairs[i]
		if p.G > q.G || (p.G == q.G && p.T >= q.T) {
			t.Fatalf("pairs not sorted at %d", i)
		}
	}
}

func TestMatrixShapeTiesByName(t *testing.T) {
	m := matrixShape([]string{"b", "a"}, nil, []diag.GroupLag{{Group: "a", Topic: "y", Lag: 1}, {Group: "b", Topic: "x", Lag: 1}})
	if m.Groups[0].Name != "a" || m.Topics[0] != "x" {
		t.Errorf("%+v", m)
	}
}

func TestMatrixOnTheRig(t *testing.T) {
	r := newRig(t)
	r.c.coll.CollectTopology(r.ctx) // the groups are known, their positions are not
	block := map[string]any{"form": "matrix", "clusters": []string{"demo"}, "object": "group",
		"selection": map[string]any{"mode": "names", "names": r.c.coll.Latest().Topology.GroupNames()}, "window": "now"}
	// before the first reading of the positions: the empty answer
	raw := r.rawDataNull("m0", block)
	var d blockData
	if err := json.Unmarshal([]byte(raw), &d); err != nil || d.Matrix == nil || len(d.Matrix.Groups) != 0 || len(d.Matrix.Pairs) != 0 {
		t.Fatalf("before: %s %v", raw, err)
	}
	r.run(4)
	raw = r.rawDataNull("m1", block)
	d = blockData{}
	if err := json.Unmarshal([]byte(raw), &d); err != nil || d.Matrix == nil || len(d.Matrix.Groups) == 0 || len(d.Matrix.Pairs) == 0 {
		t.Fatalf("after: %s %v", raw, err)
	}
	for _, p := range d.Matrix.Pairs {
		if p.G >= len(d.Matrix.Groups) || p.T >= len(d.Matrix.Topics) {
			t.Errorf("index out of range: %+v", p)
		}
	}
}

func TestMatrixDelaysPerPair(t *testing.T) {
	m := matrixShape([]string{"a", "b"}, nil, []diag.GroupLag{{Group: "a", Topic: "x", Lag: 2}, {Group: "b", Topic: "x", Lag: 1}})
	matrixDelays(m, map[string]float64{"a|x": 12.5}, "group_topic_delay")
	if m.Measure != "group_topic_delay" || len(m.Pairs) != 2 {
		t.Fatalf("%+v", m)
	}
	for _, p := range m.Pairs {
		switch m.Groups[p.G].Name {
		case "a":
			if p.Delay == nil || *p.Delay != 12.5 {
				t.Errorf("a: %+v", p)
			}
		case "b":
			if p.Delay != nil {
				t.Errorf("b has no series, got %v", *p.Delay)
			}
		}
	}
}

func TestMatrixDelayMeasureOnTheRig(t *testing.T) {
	r := newRig(t)
	r.c.coll.CollectTopology(r.ctx)
	r.run(4)
	block := map[string]any{"form": "matrix", "clusters": []string{"demo"}, "object": "group", "measure": "group_topic_delay",
		"selection": map[string]any{"mode": "names", "names": r.c.coll.Latest().Topology.GroupNames()}, "window": "now"}
	var d blockData
	if err := json.Unmarshal([]byte(r.rawDataNull("m2", block)), &d); err != nil || d.Matrix == nil || d.Matrix.Measure != "group_topic_delay" || len(d.Matrix.Pairs) == 0 {
		t.Fatalf("%+v %v", d.Matrix, err)
	}
}
