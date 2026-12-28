package clusters

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"strings"
	"sync"
	"testing"

	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/dashboard"
	"koncierge/internal/sim"
	"koncierge/internal/source"
)

type dataAnswer struct {
	Form    string `json:"form"`
	Unit    string `json:"unit"`
	At      int64  `json:"at"`
	State   string `json:"state"`
	More    int    `json:"more"`
	Objects []struct {
		Name   string        `json:"name"`
		Value  *float64      `json:"value"`
		Trend  *float64      `json:"trend"`
		Points *[]CurvePoint `json:"points"`
		Gone   bool          `json:"gone"`
		Of     string        `json:"of"`
		LastAt int64         `json:"last_at"`
		Since  int64         `json:"since"`
	} `json:"objects"`
	Cluster *ClusterValue `json:"cluster"`
}

// data writes the block as u and reads its data on the dashboard of the cluster demo.
func (r *rig) data(u auth.User, id string, b map[string]any) (int, dataAnswer, string) {
	r.t.Helper()
	if code := r.putBlock(u, id, b); code != 200 {
		r.t.Fatalf("put %s: %d", id, code)
	}
	return r.readData(u, dashPath, id)
}

func (r *rig) readData(u auth.User, base, id string) (int, dataAnswer, string) {
	r.t.Helper()
	code, raw, err := r.server.Call(context.Background(), u, "GET", base+"/blocks/"+id+"/data", nil)
	if err != nil {
		r.t.Fatal(err)
	}
	var a dataAnswer
	if code == 200 {
		if err := json.Unmarshal(raw, &a); err != nil {
			r.t.Fatalf("%v: %s", err, raw)
		}
	}
	return code, a, string(raw)
}

// readDataRaw is the body of the data of a recorded block.
func (r *rig) readDataRaw(u auth.User, base, id string) (int, string) {
	r.t.Helper()
	code, raw, err := r.server.Call(context.Background(), u, "GET", base+"/blocks/"+id+"/data", nil)
	if err != nil {
		r.t.Fatal(err)
	}
	return code, string(raw)
}

func dataBlock(form, measure, reduce, window string, names ...string) map[string]any {
	return map[string]any{"form": form, "clusters": []string{"demo"}, "object": "topic",
		"selection": map[string]any{"mode": "names", "names": names}, "measure": measure, "reduce": reduce, "window": window}
}

func TestDashboardDataIndicatorLineBars(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)

	code, a, body := r.data(dashAlice, "i", dataBlock("indicator", "topic_size", "each", "now", "orders"))
	if code != 200 || a.Form != "indicator" || a.More != 0 || len(a.Objects) != 1 || a.Unit == "" {
		t.Fatalf("indicator: %d %s", code, body)
	}
	o := a.Objects[0]
	if o.Name != "orders" || o.Value == nil || *o.Value <= 0 || o.Points == nil || len(*o.Points) == 0 || o.Trend == nil || o.Gone {
		t.Errorf("indicator object: %s", body)
	}
	if want := *o.Value - (*o.Points)[0].V; *o.Trend != want {
		t.Errorf("trend %v, want value less the first point %v", *o.Trend, want)
	}

	code, a, body = r.data(dashAlice, "l", dataBlock("line", "topic_size", "each", "1h", "orders", "payments"))
	if code != 200 || len(a.Objects) != 2 || a.Objects[1].Points == nil || len(*a.Objects[1].Points) == 0 {
		t.Fatalf("line: %d %s", code, body)
	}

	code, a, body = r.data(dashAlice, "b", dataBlock("bars", "topic_rate", "each", "now", "orders", "payments", "clickstream"))
	if code != 200 || len(a.Objects) != 3 || a.Objects[0].Name != "clickstream" {
		t.Fatalf("bars: %d %s", code, body)
	}
	for _, o := range a.Objects { // the bars carry the points of their small curve, 24 at most
		if o.Points == nil || len(*o.Points) == 0 || len(*o.Points) > 24 {
			t.Errorf("bars without a curve of 1 to 24 points: %s", body)
		}
	}
	for i := 1; i < 3; i++ {
		if a.Objects[i].Value == nil || a.Objects[i-1].Value == nil {
			t.Fatalf("bars without a value: %s", body)
		}
		if *a.Objects[i].Value > *a.Objects[i-1].Value {
			t.Errorf("bars are not in decreasing order: %s", body)
		}
	}
	code, a, body = r.data(dashAlice, "g", dataBlock("bars", "topic_growth", "each", "24h", "orders", "payments"))
	if code != 200 || len(a.Objects) != 2 {
		t.Errorf("topic_growth: %d %s", code, body)
	}
}

func TestDashboardDataMaxOfASelection(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	code, a, body := r.data(dashAlice, "m", dataBlock("indicator", "topic_size", "max", "1h", "orders", "payments", "clickstream"))
	if code != 200 || len(a.Objects) != 1 || a.Objects[0].Name != "max" || a.Objects[0].Value == nil {
		t.Fatalf("max: %d %s", code, body)
	}
	h := &handlers{s: r.server, reg: r.reg}
	vals, _ := h.currentValues(r.ctx, r.c, measureOf(t, "topic_size"), []string{"orders", "payments", "clickstream"})
	best := 0.0
	for _, v := range vals {
		best = max(best, v)
	}
	if *a.Objects[0].Value != best {
		t.Errorf("max %v, want %v", *a.Objects[0].Value, best)
	}
	if of := a.Objects[0].Of; of == "" || vals[of] != best {
		t.Errorf("of %q does not hold the maximum %v: %v", of, best, vals)
	}
	_, a, body = r.data(dashAlice, "s", dataBlock("indicator", "topic_size", "sum", "1h", "orders", "payments"))
	if len(a.Objects) != 1 || a.Objects[0].Name != "sum" || *a.Objects[0].Value != vals["orders"]+vals["payments"] || a.Objects[0].Points == nil || a.Objects[0].Of != "" {
		t.Errorf("sum: %s", body)
	}
}

func TestDashboardDataKeepsAGoneName(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	b := dataBlock("bars", "topic_size", "each", "now", "orders", "payments")
	if code := r.putBlock(dashAlice, "b", b); code != 200 {
		t.Fatal(code)
	}
	if err := r.sim.DeleteTopic("payments"); err != nil {
		t.Fatal(err)
	}
	r.run(4)
	code, a, body := r.readData(dashAlice, dashPath, "b")
	if code != 200 || len(a.Objects) != 2 {
		t.Fatalf("%d %s", code, body)
	}
	gone := a.Objects[1]
	if gone.Name != "payments" || !gone.Gone || gone.LastAt <= 0 || gone.Value != nil || a.Objects[0].Name != "orders" || a.Objects[0].Gone {
		t.Errorf("gone name: %s", body)
	}
	if now := r.clk.Now().UnixMilli(); gone.LastAt > now {
		t.Errorf("last_at %d is after now %d", gone.LastAt, now)
	}
}

func TestDashboardDataSeriesWithoutPoint(t *testing.T) {
	r := newRig(t)
	r.c.coll.CollectTopology(r.ctx) // the topology, no offsets: the topics have no series of messages yet
	code, a, body := r.data(dashAlice, "e", dataBlock("indicator", "topic_rate", "each", "1h", "orders"))
	if code != 200 || len(a.Objects) != 1 || a.Objects[0].Value != nil || a.Objects[0].Trend != nil || a.Objects[0].Points == nil || len(*a.Objects[0].Points) != 0 || !strings.Contains(body, `"points":[]`) {
		t.Errorf("empty series: %d %s", code, body)
	}
}

func TestDashboardDataMoreOverTheCap(t *testing.T) {
	r := newRig(t)
	mk := func(names ...string) {
		for _, n := range names {
			if err := r.sim.CreateTopic(sim.TopicSpec{Name: n, Partitions: 1, RF: 3, RateMsgsPerSec: 10}); err != nil {
				t.Fatal(err)
			}
		}
	}
	mk("ev.1", "ev.2", "ev.3")
	r.run(4 * 40)
	b := dataBlock("line", "topic_rate", "each", "1h")
	b["selection"] = map[string]any{"mode": "pattern", "pattern": "ev.*"}
	if code, a, body := r.data(dashAlice, "c", b); code != 200 || a.More != 0 || len(a.Objects) != 3 {
		t.Fatalf("under the cap: %d %s", code, body)
	}
	mk("ev.4", "ev.5", "ev.6") // the pattern now matches 6, a line draws 4
	r.run(4 * 4)
	code, a, body := r.readData(dashAlice, dashPath, "c")
	if code != 200 || a.More != 2 || len(a.Objects) != 4 {
		t.Errorf("over the cap: %d %s", code, body)
	}
}

func TestDashboardDataClusterMeasure(t *testing.T) {
	r := newRig(t)
	r.run(4)
	r.c.fleet.Store(&fleetMemo{At: 1234, State: StateOK, Counts: FleetCounts{Severe: 1, Warn: 2, Info: 4, Upcoming: 2}, Totals: source.Counts{Partitions: 50}})
	// What the park counts to look at: severe, to watch and to come; the information is not one.
	b := map[string]any{"form": "indicator", "clusters": []string{"demo"}, "object": "cluster",
		"selection": map[string]any{"mode": "names", "names": []string{"demo"}}, "measure": "cluster_issues", "reduce": "each", "window": "now"}
	code, a, body := r.data(dashAlice, "k", b)
	if code != 200 || a.Cluster == nil || a.Cluster.Value != 5 || a.State != StateOK || a.At != 1234 || len(a.Objects) != 0 {
		t.Errorf("cluster measure: %d %s", code, body)
	}
}

func TestDashboardDataGlobalHidesALostCluster(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n  - id: secret\n    name: Hidden Name\n    sim: small\n")
	if code, body := r.global(dashAlice, "PUT", "/blocks/hid", dashBlock("secret")); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	if code, body := r.global(dashAlice, "PUT", "/blocks/ok", dashBlock("demo")); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	if code, _, body := r.readData(dashAlice, globalPath, "hid"); code != 200 {
		t.Fatalf("seen: %d %s", code, body)
	}
	alice := auth.User{Name: "alice", Role: auth.RoleReader, Clusters: map[string]auth.Role{"secret": auth.RoleNone}}
	code, _, body := r.readData(alice, globalPath, "hid")
	if code != 404 || !strings.Contains(body, "not accessible") || strings.Contains(body, "secret") {
		t.Errorf("lost cluster: %d %s", code, body)
	}
	if code, _, _ := r.readData(alice, globalPath, "ok"); code != 200 {
		t.Errorf("the other block: %d", code)
	}
}

func TestDashboardDataIsPersonal(t *testing.T) {
	r := newRig(t)
	r.putBlock(dashAlice, "mine", dashBlock("demo"))
	if code, _, _ := r.readData(dashBob, dashPath, "mine"); code != 404 {
		t.Errorf("another person: %d", code)
	}
	if code, _, _ := r.readData(dashAlice, dashPath, "mine"); code != 200 {
		t.Errorf("owner: %d", code)
	}
}

// deadSource fails at every call: the block must not reach for the brokers.
type deadSource struct{ source.Source }

func TestDashboardDataFlowOfTwoTopicsWithoutTheSource(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	live := r.c.src
	r.c.src = deadSource{} // from the first call: the block reaches neither the source nor a cache of the producers
	defer func() { r.c.src = live }()
	b := dataBlock("flow", "", "each", "now", "orders", "clickstream")
	code, a, body := r.data(dashAlice, "f", b)
	if code != 200 || len(a.Objects) != 0 {
		t.Fatalf("flow: %d %s", code, body)
	}
	var f struct {
		Flow *struct {
			Topics []struct{ Name string } `json:"topics"`
			Groups []struct{ Name string } `json:"groups"`
		} `json:"flow"`
	}
	if err := json.Unmarshal([]byte(body), &f); err != nil || f.Flow == nil {
		t.Fatalf("flow field: %v %s", err, body)
	}
	names := func(l []struct{ Name string }) string {
		var out []string
		for _, n := range l {
			out = append(out, n.Name)
		}
		return strings.Join(out, ",")
	}
	if got := names(f.Flow.Topics); got != "clickstream,orders" && got != "orders,clickstream" {
		t.Errorf("topics of the flow: %s", got)
	}
	// Only the readers of the two topics.
	if got := names(f.Flow.Groups); !strings.Contains(got, "analytics") || !strings.Contains(got, "clickstream-agg") || strings.Contains(got, "payments-svc") {
		t.Errorf("groups of the flow: %s", got)
	}
	code, _, again := r.readData(dashAlice, dashPath, "f")
	if code != 200 || again != body {
		t.Errorf("flow with the source down: %d\n%s\nwant\n%s", code, again, body)
	}
}

func TestDashboardDataGrowthBarsOver24h(t *testing.T) {
	r := newRig(t)
	r.run(4 * 60 * 25) // more than a day of readings
	code, a, body := r.data(dashAlice, "g", dataBlock("bars", "topic_growth", "each", "24h", "orders", "payments", "clickstream"))
	if code != 200 || len(a.Objects) != 3 || a.Unit == "" {
		t.Fatalf("growth: %d %s", code, body)
	}
	for i, o := range a.Objects {
		if o.Value == nil || o.Points != nil {
			t.Errorf("object %d: %s", i, body)
		}
		if i > 0 && o.Value != nil && a.Objects[i-1].Value != nil && *o.Value > *a.Objects[i-1].Value {
			t.Errorf("not in decreasing order: %s", body)
		}
	}
	want, err := (&handlers{s: r.server, reg: r.reg}).growthOf(r.ctx, r.c, []string{a.Objects[0].Name}, r.clk.Now().Unix()-24*3600, r.clk.Now().Unix())
	if err != nil || a.Objects[0].Value == nil || *a.Objects[0].Value != want[a.Objects[0].Name] {
		t.Errorf("growth of %s: %v, want %v (%v)", a.Objects[0].Name, a.Objects[0].Value, want, err)
	}
}

func sumByT(t *testing.T, a dataAnswer) map[int64]float64 {
	t.Helper()
	got := map[int64]float64{}
	for _, o := range a.Objects {
		if o.Points == nil {
			t.Fatalf("no points for %s", o.Name)
		}
		for _, p := range *o.Points {
			got[p.T] += p.V
		}
	}
	return got
}

func TestDashboardDataRackCurveIsTheSumOfItsBrokers(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	_, rack, body := r.data(dashAlice, "r", map[string]any{"form": "line", "clusters": []string{"demo"}, "object": "rack",
		"selection": map[string]any{"mode": "names", "names": []string{"dc-a"}}, "measure": "rack_disk", "reduce": "each", "window": "1h"})
	if len(rack.Objects) != 1 || rack.Objects[0].Points == nil || len(*rack.Objects[0].Points) == 0 || rack.Objects[0].Value == nil {
		t.Fatalf("rack: %s", body)
	}
	_, brokers, body2 := r.data(dashAlice, "b", map[string]any{"form": "line", "clusters": []string{"demo"}, "object": "broker",
		"selection": map[string]any{"mode": "names", "names": []string{"1", "2", "3", "4"}}, "measure": "broker_disk", "reduce": "each", "window": "1h"})
	want := sumByT(t, brokers)
	got := sumByT(t, rack)
	if len(got) != len(want) {
		t.Fatalf("rack %v, brokers %v\n%s\n%s", got, want, body, body2)
	}
	for ts, v := range want {
		if g, ok := got[ts]; !ok || g != v {
			t.Errorf("at %d: rack %v, brokers %v", ts, g, v)
		}
	}
}

func TestDashboardDataGroupReadCurveOfAGroupOfTwoTopics(t *testing.T) {
	r := newRig(t)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "second", Partitions: 3, RateMsgsPerSec: 30}); err != nil {
		t.Fatal(err)
	}
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "duo", Topics: []string{"clickstream", "second"}, Members: 1}); err != nil {
		t.Fatal(err)
	}
	r.run(4 * 40)
	grp := func(name string) map[string]any {
		return map[string]any{"form": "line", "clusters": []string{"demo"}, "object": "group",
			"selection": map[string]any{"mode": "names", "names": []string{name}}, "measure": "group_read", "reduce": "each", "window": "1h"}
	}
	_, duo, body := r.data(dashAlice, "d", grp("duo"))
	if len(duo.Objects) != 1 || duo.Objects[0].Points == nil || len(*duo.Objects[0].Points) == 0 || duo.Objects[0].Value == nil {
		t.Fatalf("duo: %s", body)
	}
	// The same pairs read by the blocks of the commits of the group: the sum of the series of its two pairs.
	pairs := []string{"duo|clickstream", "duo|second"}
	to := r.clk.Now().Unix()
	byPair, err := (&handlers{s: r.server, reg: r.reg}).blockSeries(r.ctx, r.c, "group_commit", pairs, "sum", to-3600, to, false)
	if err != nil {
		t.Fatal(err)
	}
	got := *duo.Objects[0].Points
	want := byPair["sum"]
	if len(got) != len(want) {
		t.Fatalf("points %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("point %d: %v, want %v", i, got[i], want[i])
		}
	}
	// Two topics read: the sum is above the one of either alone.
	one, err := (&handlers{s: r.server, reg: r.reg}).blockSeries(r.ctx, r.c, "group_commit", pairs[:1], "sum", to-3600, to, false)
	if err != nil || len(one["sum"]) != len(want) {
		t.Fatalf("one pair: %v %v", one, err)
	}
	more := false
	for i := range want {
		more = more || want[i].V > one["sum"][i].V
	}
	if !more {
		t.Errorf("the sum of two topics never exceeds one of them: %v vs %v", want, one["sum"])
	}
}

func TestDashHeatGridBinsMeansAndMedian(t *testing.T) {
	pts := map[string][]CurvePoint{
		"a": {{T: 1000, V: 2}, {T: 1005, V: 4}, {T: 1030, V: 10}}, // column 0: mean 3; column 3: 10
		"b": {{T: 1010, V: 6}},                                    // column 1
	}
	objs := []dataObject{{Name: "a"}, {Name: "b", Gone: true}}
	h := dashHeatGrid(1000, 10, 24, objs, func(n string) []CurvePoint { return pts[n] })
	if h.From != 1000 || h.Step != 10 || h.Hours != 24 || len(h.Rows) != 2 || len(h.Rows[0].Cells) != 24 {
		t.Fatalf("shape: %+v", h)
	}
	a, b := h.Rows[0].Cells, h.Rows[1].Cells
	if a[0] == nil || *a[0] != 3 || a[1] != nil || a[2] != nil || a[3] == nil || *a[3] != 10 || b[1] == nil || *b[1] != 6 || b[0] != nil {
		t.Errorf("cells: %v %v", a, b)
	}
	if !h.Rows[1].Gone || h.Rows[0].Gone {
		t.Errorf("gone: %+v", h.Rows)
	}
	if h.Median != 6 { // 3, 6, 10
		t.Errorf("median %v", h.Median)
	}
	if e := dashHeatGrid(1000, 10, 24, nil, nil); e.Median != 0 || len(e.Rows) != 0 {
		t.Errorf("empty: %+v", e)
	}
}

func TestDashboardDataHeat(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	code, _, body := r.data(dashAlice, "h", dataBlock("heat", "topic_size", "each", "24h", "orders", "payments"))
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	var a struct {
		Objects []map[string]any `json:"objects"`
		Heat    struct {
			From, Step int64
			Hours      int
			Rows       []struct {
				Name  string
				Cells []*float64
			}
		} `json:"heat"`
	}
	if err := json.Unmarshal([]byte(body), &a); err != nil {
		t.Fatal(err)
	}
	now := r.clk.Now().Unix()
	if a.Heat.Hours != 24 || a.Heat.Step != 3600 || a.Heat.From != now-24*3600 || len(a.Heat.Rows) != 2 || len(a.Heat.Rows[0].Cells) != 24 || a.Heat.Rows[0].Name != "orders" {
		t.Errorf("heat: %s", body)
	}
	empty := 0
	for _, c := range a.Heat.Rows[0].Cells {
		if c == nil {
			empty++
		}
	}
	if empty == 0 || empty == 24 || !strings.Contains(body, "null") || len(a.Objects) != 2 || a.Objects[0]["points"] != nil {
		t.Errorf("cells or objects: %s", body)
	}
}

func TestDashHeatGridLastColumnTakesItsEnd(t *testing.T) {
	pts := []CurvePoint{{T: 1000, V: 1}, {T: 1000 + 3*10, V: 5}} // the second is dated at the end of the 3 columns
	h := dashHeatGrid(1000, 10, 3, []dataObject{{Name: "a"}}, func(string) []CurvePoint { return pts })
	c := h.Rows[0].Cells
	if h.Hours != 3 || len(c) != 3 || c[0] == nil || *c[0] != 1 || c[2] == nil || *c[2] != 5 {
		t.Errorf("end point: %+v %v", h, c)
	}
}

func TestDashboardDataHeatFollowsSeriesStep(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	read := func(measure, window string) (int, int64, int64) {
		code, _, body := r.data(dashAlice, "h", dataBlock("heat", measure, "each", window, "orders", "payments"))
		if code != 200 {
			t.Fatalf("%s %s: %d %s", measure, window, code, body)
		}
		var a struct {
			Heat struct {
				From, Step int64
				Hours      int
				Rows       []struct{ Cells []*float64 }
			}
		}
		if err := json.Unmarshal([]byte(body), &a); err != nil {
			t.Fatal(err)
		}
		if len(a.Heat.Rows[0].Cells) != a.Heat.Hours || a.Heat.From != r.clk.Now().Unix()-int64(a.Heat.Hours)*a.Heat.Step {
			t.Errorf("%s %s: from or cells: %s", measure, window, body)
		}
		return a.Heat.Hours, a.Heat.Step, 0
	}
	if cols, step, _ := read("topic_bytes_in", "1h"); cols != 12 || step != 300 {
		t.Errorf("1 h on 300 s series: %d columns of %d s", cols, step)
	}
	if cols, step, _ := read("topic_size", "24h"); cols != 24 || step != 3600 {
		t.Errorf("24 h on hourly series: %d columns of %d s", cols, step)
	}
	if cols, step, _ := read("topic_size", "1h"); cols != 12 || step != 300 { // topic_size is the series topic_bytes, read by gridStep at the 5 min step
		t.Errorf("1 h on topic_size: %d columns of %d s", cols, step)
	}
	if cols, step, _ := read("topic_bytes_in", "24h"); cols != 24 || step != 3600 {
		t.Errorf("24 h on 300 s series: %d columns of %d s", cols, step)
	}
	if cols, step, _ := read("topic_bytes_in", "7d"); cols != 24 || step != 25200 {
		t.Errorf("7 d: %d columns of %d s", cols, step)
	}
}

func TestThinPointsKeepsTheLastAndAtMost24(t *testing.T) {
	p := make([]CurvePoint, 100)
	for i := range p {
		p[i] = CurvePoint{int64(i), float64(i)}
	}
	got := thinPoints(true, p)
	if len(got) > 24 || got[len(got)-1].T != 99 {
		t.Errorf("thinned to %d points, last %v", len(got), got[len(got)-1])
	}
	if len(thinPoints(false, p)) != 100 || len(thinPoints(true, p[:10])) != 10 {
		t.Errorf("a curve that is short or not thinned must stay whole")
	}
}

// probeDataOf serves dataOf on a test route: the block is the body, nothing is recorded.
var probed sync.Map // the servers that have the probe route

func (r *rig) probeDataOf(u auth.User, scope string, b map[string]any) (int, string) {
	r.t.Helper()
	h := &handlers{s: r.server, reg: r.reg}
	if _, done := probed.LoadOrStore(r.server, true); !done {
		r.t.Cleanup(func() { probed.Delete(r.server) })
		r.server.Handle("POST /test/dataof/{scope}", api.Reader, func(w http.ResponseWriter, req *http.Request) {
			var blk dashboard.Block
			if err := json.NewDecoder(req.Body).Decode(&blk); err != nil {
				h.s.Fail(w, req, api.BadRequest(err.Error()))
				return
			}
			sc := req.PathValue("scope")
			if sc == "global" {
				sc = ""
			}
			out, err := h.dataOf(req, sc, blk)
			if err != nil {
				h.s.Fail(w, req, err)
				return
			}
			api.WriteJSON(w, http.StatusOK, out)
		})
	}
	if scope == "" {
		scope = "global"
	}
	code, raw, err := r.server.Call(context.Background(), u, "POST", "/test/dataof/"+scope, b)
	if err != nil {
		r.t.Fatal(err)
	}
	return code, string(raw)
}

func TestDataOfAnUnrecordedBlockIsTheDataOfTheRecordedOne(t *testing.T) {
	r := newRig(t)
	r.run(6)
	b := dataBlock("bars", "topic_size", "each", "now", "orders", "payments")
	if code, _, raw := r.data(dashAlice, "b1", b); code != 200 {
		t.Fatalf("data: %d %s", code, raw)
	}
	_, recorded, _ := r.readData(dashAlice, dashPath, "b1")
	code, raw := r.readDataRaw(dashAlice, dashPath, "b1")
	if code != 200 || len(recorded.Objects) != 2 {
		t.Fatalf("recorded: %d %s", code, raw)
	}
	pcode, praw := r.probeDataOf(dashAlice, "demo", b)
	if pcode != 200 || strings.TrimSpace(praw) != strings.TrimSpace(raw) {
		t.Errorf("dataOf: %d\n%s\nwant\n%s", pcode, praw, raw)
	}
}

func TestDataOfClusterState(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n  - id: secret\n    name: Hidden Name\n    sim: small\n")
	b := map[string]any{"form": "cluster_state", "clusters": []string{"demo", "secret"}, "object": "cluster",
		"selection": map[string]any{"mode": "names", "names": []string{}}, "reduce": "each", "window": "now"}
	alice := auth.User{Name: "alice", Role: auth.RoleReader, Clusters: map[string]auth.Role{"secret": auth.RoleNone}}
	code, raw := r.probeDataOf(alice, "", b)
	var d struct {
		Clusters []json.RawMessage `json:"clusters"`
	}
	if err := json.Unmarshal([]byte(raw), &d); err != nil || code != 200 || len(d.Clusters) != 2 || string(d.Clusters[1]) != `{"inaccessible":true}` {
		t.Fatalf("cluster_state: %d %s", code, raw)
	}
	blind := auth.User{Name: "alice", Role: auth.RoleReader, Clusters: map[string]auth.Role{"demo": auth.RoleNone, "secret": auth.RoleNone}}
	if code, _ := r.probeDataOf(blind, "", b); code != 404 {
		t.Errorf("all hidden: %d", code)
	}
}

func hostBlock(form, measure, reduce, window string, sel map[string]any) map[string]any {
	return map[string]any{"form": form, "clusters": []string{"demo"}, "object": "host", "selection": sel, "measure": measure,
		"reduce": reduce, "window": window}
}

// the machines are drawn by the forms with a measure: all of them, the top, the maximum and the sum of the selection; the
// curve of a machine is the fold of its mount points slice by slice.
func TestDashboardDataMachines(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(8)
	names2 := map[string]any{"mode": "names", "names": []string{"kafka-a", "kafka-b"}}

	code, a, body := r.data(dashAlice, "all", hostBlock("multiples", "host_fs_used_ratio", "each", "1h", map[string]any{"mode": "all"}))
	if code != 200 || len(a.Objects) != 3 || a.Objects[1].Name != "kafka-b" || len(*a.Objects[1].Points) == 0 || len(*a.Objects[2].Points) != 0 { // kafka-c never answered
		t.Fatalf("all: %d %s", code, body)
	}
	code, a, body = r.data(dashAlice, "top", hostBlock("bars", "host_fs_used_ratio", "each", "now", map[string]any{"mode": "top", "by": "host_fs_used_ratio", "n": 2}))
	if code != 200 || len(a.Objects) != 2 || a.Objects[0].Name != "kafka-b" {
		t.Fatalf("top: %d %s", code, body)
	}
	code, a, body = r.data(dashAlice, "max", hostBlock("indicator", "host_fs_used_ratio", "max", "1h", names2))
	if code != 200 || len(a.Objects) != 1 || a.Objects[0].Of != "kafka-b" || a.Objects[0].Value == nil || math.Abs(*a.Objects[0].Value-92) > 0.01 {
		t.Fatalf("max: %d %s", code, body)
	}
	code, a, body = r.data(dashAlice, "sum", hostBlock("indicator", "host_net_receive_bytes", "sum", "1h", names2))
	if code != 200 || len(a.Objects) != 1 || a.Objects[0].Value == nil {
		t.Fatalf("sum: %d %s", code, body)
	}
	_, each, _ := r.data(dashAlice, "each", hostBlock("bars", "host_net_receive_bytes", "each", "now", names2))
	if len(each.Objects) != 2 || *a.Objects[0].Value < *each.Objects[0].Value+*each.Objects[1].Value-1 ||
		*a.Objects[0].Value > *each.Objects[0].Value+*each.Objects[1].Value+1 {
		t.Errorf("the sum of the machines is the sum of each: %v against %+v", *a.Objects[0].Value, each.Objects)
	}
	// two mount points on a machine: the curve is their maximum, not the first one met
	code, a, body = r.data(dashAlice, "line", hostBlock("line", "host_fs_used_ratio", "each", "1h", map[string]any{"mode": "names", "names": []string{"kafka-b"}}))
	if code != 200 || len(a.Objects) != 1 || a.Objects[0].Points == nil || len(*a.Objects[0].Points) == 0 {
		t.Fatalf("line: %d %s", code, body)
	}
	pts := *a.Objects[0].Points
	if v := pts[len(pts)-1].V; math.Abs(v-92) > 0.01 {
		t.Errorf("curve of the fullest mount point: last %v", v)
	}
}

// A history shorter than the window is dated where it starts, not named after the window.
func TestDashboardDataSaysWhereTheCurveStarts(t *testing.T) {
	r := newRig(t)
	r.run(4 * 40)
	code, a, body := r.data(dashAlice, "s", dataBlock("indicator", "topic_size", "each", "7d", "orders"))
	if code != 200 || len(a.Objects) != 1 || a.Objects[0].Since == 0 {
		t.Fatalf("a curve of 40 min over 7 d starts late: %d %s", code, body)
	}
}
