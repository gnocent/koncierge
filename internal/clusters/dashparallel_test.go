package clusters

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"koncierge/internal/diag"
)

func parShape(axes int, names []string, places map[string]parallelPlace, values ...map[string]float64) *parallelData {
	p := &parallelData{Axes: make([]parallelAxis, axes), Rows: []parallelRow{}}
	parallelShape(p, names, values, places)
	return p
}

func parRow(t *testing.T, p *parallelData, name string) parallelRow {
	t.Helper()
	for _, r := range p.Rows {
		if r.Name == name {
			return r
		}
	}
	t.Fatalf("no row %s: %+v", name, p.Rows)
	return parallelRow{}
}

func TestParallelShapeZeroAndTieHaveNoLeader(t *testing.T) {
	p := parShape(3, []string{"a", "b", "c"}, nil,
		map[string]float64{"a": 0, "b": 0, "c": 0},
		map[string]float64{"a": 7, "b": 7, "c": 1},
		map[string]float64{"a": 1, "b": 2, "c": 9})
	if p.Axes[0].Max != 0 || p.Axes[1].Max != 7 || p.Axes[2].Max != 9 {
		t.Errorf("max %+v", p.Axes)
	}
	if a := parRow(t, p, "a"); a.Leads == nil || len(a.Leads) != 0 {
		t.Errorf("a leads %v", a.Leads)
	}
	if b := parRow(t, p, "b"); len(b.Leads) != 0 {
		t.Errorf("b leads %v", b.Leads)
	}
	if c := parRow(t, p, "c"); !slices.Equal(c.Leads, []int{2}) {
		t.Errorf("c leads %v", c.Leads)
	}
}

func TestParallelShapeMissingValues(t *testing.T) {
	p := parShape(2, []string{"a", "b", "c"}, nil,
		map[string]float64{"a": 3},
		map[string]float64{"b": 4})
	if len(p.Rows) != 2 {
		t.Fatalf("an object with no value at all has no row: %+v", p.Rows)
	}
	a, b := parRow(t, p, "a"), parRow(t, p, "b")
	if len(a.Values) != 2 || a.Values[0] == nil || *a.Values[0] != 3 || a.Values[1] != nil || b.Values[0] != nil {
		t.Errorf("values %+v %+v", a.Values, b.Values)
	}
	// alone with a value: first of its axis
	if !slices.Equal(a.Leads, []int{0}) || !slices.Equal(b.Leads, []int{1}) {
		t.Errorf("leads %v %v", a.Leads, b.Leads)
	}
}

func TestParallelShapeEmptyBroker(t *testing.T) {
	br := func(id int32, replicas int, bytes int64) diag.MapBroker {
		return diag.MapBroker{ID: id, Replicas: replicas, Bytes: bytes}
	}
	places := parallelPlaces(diag.Map{Racks: []diag.MapRack{
		{Name: "r1", Machines: []diag.MapMachine{{Brokers: []diag.MapBroker{br(1, 4, 100), br(2, 0, 100)}}}},
		{Name: "r2", Machines: []diag.MapMachine{{Brokers: []diag.MapBroker{br(3, 0, 0)}}}},
	}})
	zero := map[string]float64{"1": 0, "2": 0, "3": 0}
	p := parShape(2, []string{"1", "2", "3"}, places, zero, zero)
	if len(p.Rows) != 3 {
		t.Fatalf("zeros keep their rows: %+v", p.Rows)
	}
	if r := parRow(t, p, "3"); !r.Empty || r.Rack != "r2" {
		t.Errorf("broker 3 %+v", r)
	}
	// bytes left on a broker without replica: not empty
	for _, n := range []string{"1", "2"} {
		if r := parRow(t, p, n); r.Empty || r.Rack != "r1" {
			t.Errorf("broker %s %+v", n, r)
		}
	}
}

func (r *rig) parallel(id string) (int, parallelData, string) {
	r.t.Helper()
	code, _, raw := r.readData(dashAlice, dashPath, id)
	if code != 200 {
		r.t.Fatalf("data %s: %d %s", id, code, raw)
	}
	var a struct {
		More     int          `json:"more"`
		Parallel parallelData `json:"parallel"`
	}
	if err := json.Unmarshal([]byte(raw), &a); err != nil {
		r.t.Fatal(err)
	}
	return a.More, a.Parallel, raw
}

func TestParallelBrokersByRoute(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	if code, _, raw := r.dash(context.Background(), dashAlice, "PUT", "/blocks/p", map[string]any{"form": "parallel", "clusters": []string{"demo"}, "object": "broker",
		"measure": "broker_replicas", "measures": []string{"broker_leaders", "broker_disk"}, "reduce": "each", "window": "now",
		"selection": map[string]any{"mode": "names", "names": []string{"1", "2", "3"}}}); code != 200 {
		t.Fatalf("put %d %v", code, raw)
	}
	_, p, raw := r.parallel("p")
	var axes []string
	for _, a := range p.Axes {
		axes = append(axes, a.Measure)
		if a.Unit == "" || a.Max <= 0 {
			t.Errorf("axis %+v", a)
		}
	}
	if !slices.Equal(axes, []string{"broker_replicas", "broker_leaders", "broker_disk"}) {
		t.Errorf("axes %v", axes)
	}
	if len(p.Rows) < 3 {
		t.Fatalf("rows %s", raw)
	}
	for _, row := range p.Rows {
		if len(row.Values) != 3 || row.Empty || row.Rack == "" {
			t.Errorf("row %+v", row)
		}
	}
}

func TestParallelDropsAGoneName(t *testing.T) {
	r := newRig(t)
	r.overCap("p", 4, map[string]any{"form": "parallel", "measure": "topic_rate", "measures": []string{"topic_size", "topic_bytes_in"},
		"reduce": "each", "window": "now"})
	if code, _, raw := r.dash(context.Background(), dashAlice, "PUT", "/blocks/p", map[string]any{"form": "parallel", "clusters": []string{"demo"}, "object": "topic",
		"measure": "topic_rate", "measures": []string{"topic_size", "topic_bytes_in"}, "reduce": "each", "window": "now",
		"selection": map[string]any{"mode": "names", "names": []string{"ev.00", "ev.01", "ev.02", "ev.03"}}}); code != 200 {
		t.Fatalf("put %d %v", code, raw)
	}
	if err := r.sim.DeleteTopic("ev.01"); err != nil {
		t.Fatal(err)
	}
	r.run(4)
	_, p, raw := r.parallel("p")
	var names []string
	for _, row := range p.Rows {
		names = append(names, row.Name)
		if row.Rack != "" || row.Empty {
			t.Errorf("a topic has no rack: %+v", row)
		}
	}
	if len(names) != 3 || slices.Contains(names, "ev.01") {
		t.Errorf("rows %s", raw)
	}
}

func TestParallelCapsTheObjectsAndCountsTheOthers(t *testing.T) {
	r := newRig(t)
	raw := r.overCap("p", 35, map[string]any{"form": "parallel", "measure": "topic_rate", "measures": []string{"topic_size", "topic_bytes_in"},
		"reduce": "each", "window": "now"})
	var a struct {
		More     int          `json:"more"`
		Parallel parallelData `json:"parallel"`
	}
	if err := json.Unmarshal([]byte(raw), &a); err != nil {
		t.Fatal(err)
	}
	if len(a.Parallel.Rows) == 0 || len(a.Parallel.Rows) > 30 {
		t.Fatalf("rows %d", len(a.Parallel.Rows))
	}
	var names []string
	for _, row := range a.Parallel.Rows {
		names = append(names, row.Name)
	}
	noSmallest(t, names, a.More, 5)
}
