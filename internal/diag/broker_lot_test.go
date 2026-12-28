package diag

import (
	"math"
	"slices"
	"testing"
)

func lotBroker(id int32, state string, values map[string]float64) LotBroker {
	b := LotBroker{ID: id, State: state, Cells: map[string]LotCell{}}
	for m, v := range values {
		b.Cells[m] = LotCell{Value: v}
	}
	return b
}

func measureOf(t *testing.T, r LotResult, id string) LotMeasure {
	t.Helper()
	for _, m := range r.Measures {
		if m.ID == id {
			return m
		}
	}
	t.Fatalf("no measure %s", id)
	return LotMeasure{}
}

func TestBrokerLots(t *testing.T) {
	for _, tc := range []struct {
		fenced, lost, stale, empty bool
		want                       string
	}{
		{true, true, true, true, LotFenced},
		{false, true, true, true, LotLost},
		{false, false, true, true, LotStale},
		{false, false, false, true, LotEmpty},
		{false, false, false, false, LotOK},
	} {
		if got := LotState(tc.fenced, tc.lost, tc.stale, tc.empty); got != tc.want {
			t.Errorf("state %s, want %s", got, tc.want)
		}
	}

	in := []LotBroker{
		lotBroker(1, LotOK, map[string]float64{"leaders": 30, "disk": 0.40, "cpu": 0.20}),
		lotBroker(2, LotOK, map[string]float64{"leaders": 10, "disk": 0.40}),
		lotBroker(3, LotOK, map[string]float64{"leaders": 10, "disk": 0.40, "cpu": 0.20}),
		lotBroker(4, LotOK, map[string]float64{"leaders": 4, "disk": 0.40, "cpu": 0.20}),
		// Served, neither in the median nor judged.
		lotBroker(5, LotEmpty, map[string]float64{"leaders": 0, "cpu": 0.99}),
		lotBroker(6, LotStale, map[string]float64{"leaders": 500}),
		// No cell at all.
		lotBroker(7, LotLost, map[string]float64{"leaders": 40}),
		lotBroker(8, LotFenced, map[string]float64{"leaders": 40}),
	}
	got := BrokerLots(in, 0)
	leaders := measureOf(t, got, "leaders")
	if leaders.Counted != 4 || leaders.Median == nil || *leaders.Median != 10 || *leaders.Lo != 8.5 || *leaders.Hi != 11.5 || *leaders.Max != 500 || leaders.Warn != 0 {
		t.Errorf("leaders: %+v", leaders)
	}
	one := got.Brokers[0].Cells["leaders"]
	if one.Times == nil || math.Abs(*one.Times-3) > 1e-9 || one.Out != LotOver || !one.Uneven || one.Level != LevelWarn {
		t.Errorf("broker 1: %+v", one)
	}
	if four := got.Brokers[3].Cells["leaders"]; four.Out != LotUnder || four.Uneven || four.Level != "" {
		t.Errorf("broker 4: %+v", four)
	}
	for i, id := range []int32{5, 6} {
		if c := got.Brokers[4+i].Cells["leaders"]; c.Times != nil || c.Out != "" || c.Uneven || c.Level != "" {
			t.Errorf("broker %d: %+v", id, c)
		}
	}
	if c := got.Brokers[4].Cells["cpu"]; c.Value != 0.99 || c.Out != "" || c.Level != "" {
		t.Errorf("empty, processor: %+v", c)
	}
	if len(got.Brokers[6].Cells) != 0 || len(got.Brokers[7].Cells) != 0 || len(in[6].Cells) != 1 {
		t.Errorf("lost: %+v, fenced: %+v, given: %+v", got.Brokers[6].Cells, got.Brokers[7].Cells, in[6].Cells)
	}
	// A value that is not read has no cell, and is not counted.
	if _, ok := got.Brokers[1].Cells["cpu"]; ok || measureOf(t, got, "cpu").Counted != 3 {
		t.Errorf("processor: %+v", measureOf(t, got, "cpu"))
	}
	if m := measureOf(t, got, "bytes_in"); m.Counted != 0 || m.Median != nil || m.Max != nil || len(got.Measures) != 8 {
		t.Errorf("nothing read: %+v", m)
	}
	if got.Worst == nil || *got.Worst != (LotWorst{1, "leaders"}) || !slices.Equal(got.Odd, []int32{1, 4, 5, 7, 8}) {
		t.Errorf("worst %+v, odd %v", got.Worst, got.Odd)
	}

	// A part that reaches its threshold is over without standing out of the lot, and comes first when it is bad.
	disks := func(v float64) []LotBroker {
		return []LotBroker{
			lotBroker(1, LotOK, map[string]float64{"leaders": 90, "disk": 0.80}),
			lotBroker(2, LotOK, map[string]float64{"leaders": 10, "disk": v}),
			lotBroker(3, LotOK, map[string]float64{"leaders": 10, "disk": 0.80}),
		}
	}
	for _, tc := range []struct {
		used     float64
		diskWarn int
		out      string
		level    string
		worst    int32
	}{
		{0.86, 0, LotOver, LevelWarn, 1},
		{0.86, 90, "", "", 1},
		{0.96, 0, LotOver, LevelBad, 2},
	} {
		r := BrokerLots(disks(tc.used), tc.diskWarn)
		if c := r.Brokers[1].Cells["disk"]; c.Out != tc.out || c.Level != tc.level || c.Uneven || r.Worst.ID != tc.worst {
			t.Errorf("disk at %v, target %d: %+v, worst %+v", tc.used, tc.diskWarn, c, r.Worst)
		}
	}

	// Two neighbours are not a lot; with a median of 0, what is over has no times and comes after what has.
	two := BrokerLots([]LotBroker{lotBroker(1, LotOK, map[string]float64{"leaders": 100}), lotBroker(2, LotOK, map[string]float64{"leaders": 1})}, 0)
	if m := measureOf(t, two, "leaders"); m.Median != nil || m.Lo != nil || two.Worst != nil || len(two.Odd) != 0 {
		t.Errorf("two: %+v, worst %+v, odd %v", m, two.Worst, two.Odd)
	}
	zero := BrokerLots([]LotBroker{
		lotBroker(1, LotOK, map[string]float64{"leaders": 0, "replicas": 30}),
		lotBroker(2, LotOK, map[string]float64{"leaders": 0, "replicas": 10}),
		lotBroker(3, LotOK, map[string]float64{"leaders": 900, "replicas": 10}),
	}, 0)
	m := measureOf(t, zero, "leaders")
	if c := zero.Brokers[2].Cells["leaders"]; m.Median == nil || m.Lo != nil || c.Times != nil || c.Out != LotOver || *zero.Worst != (LotWorst{1, "replicas"}) {
		t.Errorf("median 0: %+v %+v, worst %+v", m, c, zero.Worst)
	}
}

func TestLotByRack(t *testing.T) {
	of := func(id int32, rack, state string, values map[string]float64) LotBroker {
		b := lotBroker(id, state, values)
		b.Rack = rack
		if c, ok := b.Cells["cpu"]; ok { // the agent of its machine speaks
			v := c.Value
			c.Machine = &v
			b.Cells["cpu"] = c
		}
		return b
	}
	rack := func(b LotBroker) string { return b.Rack }
	leaders := func(n float64) map[string]float64 { return map[string]float64{"leaders": n, "cpu": 0.5} }

	// Two racks: nobody stands out.
	two := GroupLots([]LotBroker{of(1, "a", LotOK, leaders(100)), of(2, "b", LotOK, leaders(1))}, rack)
	if two.Worst != nil || len(two.Odd) != 0 || two.Groups[0].Cells["leaders"].Times != nil {
		t.Errorf("two racks: %+v", two)
	}

	// Three are judged: sum of the counts, mean of the parts; an empty broker is not missing, a lost one is.
	got := GroupLots([]LotBroker{
		of(1, "a", LotOK, leaders(30)), of(2, "a", LotOK, leaders(30)),
		of(3, "b", LotOK, leaders(10)), of(4, "b", LotEmpty, map[string]float64{"leaders": 0, "cpu": 0.1}),
		of(5, "c", LotOK, leaders(10)),
		of(6, "d", LotOK, leaders(10)),
		of(7, "e", LotOK, leaders(90)), of(8, "e", LotLost, map[string]float64{"leaders": 90}), of(9, "e", LotStale, leaders(5)),
	}, rack)
	a, b, e := got.Groups[0], got.Groups[1], got.Groups[4]
	if c := a.Cells["leaders"]; c.Value != 60 || c.Out != LotOver || !c.Uneven || c.Times == nil || *c.Times != 6 {
		t.Errorf("rack a: %+v", c)
	}
	if c := b.Cells["cpu"]; math.Abs(c.Value-0.3) > 1e-9 || b.Partial["cpu"] != 0 || b.Partial["leaders"] != 0 {
		t.Errorf("rack b: %+v %v", c, b.Partial)
	}
	if c := e.Cells["leaders"]; c.Value != 90 || e.Partial["leaders"] != 2 || c.Times != nil || c.Out != "" {
		t.Errorf("rack e: %+v %v", c, e.Partial)
	}
	for _, m := range got.Measures {
		if m.ID == "leaders" && (m.Counted != 4 || *m.Median != 10) {
			t.Errorf("leaders: %+v", m)
		}
	}
	if got.Worst == nil || *got.Worst != (GroupWorst{"a", "leaders"}) || !slices.Equal(got.Odd, []string{"a", "e"}) {
		t.Errorf("worst %v, odd %v", got.Worst, got.Odd)
	}
}

// A rack takes the mean of its machines for the processor, not of its brokers: four brokers on a machine at 90 % and one
// on a machine at 30 % are a rack at 60 %, whatever each broker takes of its own processors.
func TestLotByRackTakesTheMeanOfItsMachines(t *testing.T) {
	busy, calm := 0.9, 0.3
	var brokers []LotBroker
	for id := int32(1); id <= 5; id++ {
		b := lotBroker(id, LotOK, nil)
		b.Rack, b.Machine, b.Cells = "a", "m1", map[string]LotCell{"cpu": {Value: 0.5, Machine: &busy}}
		if id == 5 {
			b.Machine, b.Cells = "m2", map[string]LotCell{"cpu": {Value: 0.5, Machine: &calm}}
		}
		brokers = append(brokers, b)
	}
	byRack := func(b LotBroker) string { return b.Rack }
	if c := GroupLots(brokers, byRack).Groups[0].Cells["cpu"]; math.Abs(c.Value-0.6) > 1e-9 {
		t.Errorf("rack: %+v", c)
	}
	// Without the agent of its machine, what a process takes of its own processors says nothing of the machine: not measured.
	for i := range brokers {
		brokers[i].Cells = map[string]LotCell{"cpu": {Value: 0.5}}
	}
	g := GroupLots(brokers, byRack).Groups[0]
	if c, ok := g.Cells["cpu"]; ok || g.Partial["cpu"] != 5 {
		t.Errorf("rack without a machine agent: %+v, missing %d", c, g.Partial["cpu"])
	}
}
