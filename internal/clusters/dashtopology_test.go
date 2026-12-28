package clusters

import (
	"encoding/json"
	"math"
	"strconv"
	"testing"
	"time"

	"koncierge/internal/dashboard"
	"koncierge/internal/diag"
)

// twelve is a map of 12 brokers on 3 racks (a, b and the brokers with no rack), 4 a rack.
func twelve() diag.Map {
	var mp diag.Map
	id := int32(0)
	for _, rack := range []string{"", "b", "a"} { // out of the order of the drawing
		r := diag.MapRack{Name: rack}
		for mc := 0; mc < 2; mc++ {
			m := diag.MapMachine{Name: "m" + rack + strconv.Itoa(mc)}
			for k := 0; k < 2; k++ {
				id++
				m.Brokers = append(m.Brokers, diag.MapBroker{ID: id, DiskTotal: 100, DiskUsable: 100 - 10*int64(id)})
			}
			r.Machines = append(r.Machines, m)
		}
		mp.Racks = append(mp.Racks, r)
	}
	return mp
}

func allIDs(n int) []string {
	var out []string
	for i := 1; i <= n; i++ {
		out = append(out, strconv.Itoa(i))
	}
	return out
}

func TestTopologyObjectsOrderAndShares(t *testing.T) {
	mp := twelve()
	objs, racks := topologyObjects(mp, unmeasuredLevels(""), allIDs(12), map[string]float64{"1": 10, "2": 20, "3": 40}, dashboard.Measure{Name: "broker_in", Additive: true})
	if len(objs) != 12 || len(racks) != 3 {
		t.Fatalf("%d objects, %d racks", len(objs), len(racks))
	}
	if racks[0].Name != "a" || racks[1].Name != "b" || racks[2].Name != "" {
		t.Errorf("racks %+v: named ones by name, the rack with no name last", racks)
	}
	// rack a holds the brokers 9..12, then b 5..8, then the rack with no name 1..4
	for i, want := range []string{"9", "10", "11", "12", "5", "6", "7", "8", "1", "2", "3", "4"} {
		if objs[i].Name != want {
			t.Fatalf("order %d: %s, want %s", i, objs[i].Name, want)
		}
	}
	if racks[0].Brokers != 4 || len(racks[0].Machines) != 2 || racks[0].Value != nil {
		t.Errorf("rack a: %+v, no broker has a value", racks[0])
	}
	r := racks[2]
	if r.Value == nil || *r.Value != 70 {
		t.Errorf("a rack with no name sums the values: %+v", r)
	}
	byName := map[string]dataObject{}
	for _, o := range objs {
		byName[o.Name] = o
	}
	if s := byName["3"].Share; s == nil || *s != 1 {
		t.Errorf("the strongest value fills its share: %+v", byName["3"])
	}
	if s := byName["1"].Share; s == nil || *s != 0.25 {
		t.Errorf("share = value / strongest: %+v", byName["1"])
	}
	if o := byName["4"]; o.Value != nil || o.Share != nil {
		t.Errorf("a broker with no value has neither value nor share: %+v", o)
	}
	if o := byName["1"]; o.Group != "" || o.Level != diag.LevelMute {
		t.Errorf("no rack, and mute when nothing was measured: %+v", o)
	}
}

func TestTopologyObjectsDiskShareAndLost(t *testing.T) {
	mp := twelve()
	mp.Racks[0].Machines[0].Brokers[0].DiskTotal = -1 // broker 1: the disk is unknown
	mp.Racks[0].Machines[0].Brokers[1].Lost = true    // broker 2 stopped
	lv := diag.Levels{Topics: map[string]diag.Level{}}
	objs, racks := topologyObjects(mp, lv, allIDs(12), map[string]float64{"1": 5, "2": 20, "3": 30}, dashboard.Measure{Name: "broker_disk", Additive: true})
	byName := map[string]dataObject{}
	for _, o := range objs {
		byName[o.Name] = o
	}
	if o := byName["1"]; o.Share != nil || o.Value == nil || *o.Value != 5 {
		t.Errorf("unknown disk: no share, the value stays: %+v", o)
	}
	if s := byName["3"].Share; s == nil || math.Abs(*s-0.3) > 1e-9 {
		t.Errorf("share of the disk is 1 - usable / total: %+v", byName["3"])
	}
	if o := byName["2"]; !o.Lost || o.Level != diag.LevelBad {
		t.Errorf("a stopped broker is lost and bad: %+v", o)
	}
	if o := byName["3"]; o.Lost || o.Level != diag.LevelOK {
		t.Errorf("measured and fine: %+v", o)
	}
	// the rack with no name: shares 0.3 (id 3) and 0.4 (id 4); broker 1 unknown, broker 2 has 0.2 -> mean of 0.2, 0.3, 0.4
	r := racks[2]
	if r.Value == nil || *r.Value < 0.2999 || *r.Value > 0.3001 {
		t.Errorf("a rack is the mean of the shares of its disks: %+v", r)
	}
}

func TestTopologyObjectsOnlyTheNames(t *testing.T) {
	objs, racks := topologyObjects(twelve(), unmeasuredLevels(""), []string{"1", "5", "99"}, nil, dashboard.Measure{Name: "broker_in", Additive: true})
	if len(objs) != 2 || len(racks) != 2 || racks[0].Name != "b" || racks[1].Name != "" {
		t.Errorf("%+v %+v", objs, racks)
	}
}

func topologyBlock(measure, window string, w int) map[string]any {
	return map[string]any{"form": "topology", "clusters": []string{"demo"}, "object": "broker", "w": w,
		"selection": map[string]any{"mode": "all"}, "measure": measure, "reduce": "each", "window": window}
}

type topologyAnswer struct {
	Objects []struct {
		Name   string        `json:"name"`
		Value  *float64      `json:"value"`
		Points *[]CurvePoint `json:"points"`
		Group  string        `json:"group"`
		Share  *float64      `json:"share"`
		Level  string        `json:"level"`
		Lost   bool          `json:"lost"`
	} `json:"objects"`
	Racks []dataRack `json:"racks"`
}

func (r *rig) topologyOf(id, measure, window string, w int) (topologyAnswer, string) {
	r.t.Helper()
	code, _, body := r.data(dashAlice, id, topologyBlock(measure, window, w))
	if code != 200 {
		r.t.Fatalf("%s: %d %s", id, code, body)
	}
	var a topologyAnswer
	if err := json.Unmarshal([]byte(body), &a); err != nil {
		r.t.Fatal(err)
	}
	return a, body
}

func TestTopologyCurvesConditions(t *testing.T) {
	for _, c := range []struct {
		window string
		w, n   int
		want   bool
	}{{"1h", 10, 30, true}, {"now", 12, 5, false}, {"1h", 9, 5, false}, {"24h", 12, 31, false}} {
		if got := topologyCurves(dashboard.Block{Window: c.window, W: c.w}, c.n); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

func TestTopologyDataRouteAndCurves(t *testing.T) {
	r := newRig(t)
	r.run(8)
	if err := r.sim.BrokerDown(2); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(time.Minute)
	r.run(4 * 4)
	a, body := r.topologyOf("t1", "broker_leaders", "now", 12)
	if len(a.Objects) < 3 || len(a.Racks) == 0 {
		t.Fatalf("%s", body)
	}
	lost, shared := 0, 0
	for _, o := range a.Objects {
		if o.Points != nil {
			t.Errorf("window now: no curve: %s", body)
		}
		if o.Lost {
			lost++
		}
		if o.Share != nil {
			shared++
		}
		if o.Level == "" || o.Group == "" {
			t.Errorf("a level and a rack for every broker: %s", body)
		}
	}
	if lost != 1 || shared == 0 {
		t.Errorf("one broker stopped, shares of the leaders: %d %d %s", lost, shared, body)
	}
	curves := func(id, window string, w int) bool {
		a, _ := r.topologyOf(id, "broker_leaders", window, w)
		for _, o := range a.Objects {
			if o.Points == nil {
				return false
			}
		}
		return len(a.Objects) > 0
	}
	if !curves("t2", "1h", 12) {
		t.Errorf("window 1h, 12 columns: every broker has its curve")
	}
	if curves("t3", "1h", 9) || curves("t4", "now", 12) {
		t.Errorf("9 columns or now: no curve")
	}
	if d, _ := r.topologyOf("t5", "broker_disk", "now", 12); len(d.Objects) == 0 || d.Objects[0].Share == nil {
		t.Errorf("disk: the share of the disk of the map")
	}
}

func TestTopologyRackOfAShareIsItsWorstBroker(t *testing.T) {
	vals := map[string]float64{"1": 9.6, "2": 19.2, "3": 32.2, "4": 11}
	_, racks := topologyObjects(twelve(), unmeasuredLevels(""), allIDs(12), vals, dashboard.Measure{Name: "broker_disk_ratio"})
	if len(racks) != 3 || racks[2].Name != "" || racks[2].Value == nil || *racks[2].Value != 32.2 {
		t.Fatalf("racks = %+v, want the rack with no name last, at its worst broker, 32.2", racks)
	}
	_, racks = topologyObjects(twelve(), unmeasuredLevels(""), allIDs(12), map[string]float64{"1": 90, "2": 5}, dashboard.Measure{Name: "broker_request_handler_idle"})
	if racks[2].Value == nil || *racks[2].Value != 5 {
		t.Errorf("idle rack value = %v, want the lowest, 5", racks[2].Value)
	}
}
