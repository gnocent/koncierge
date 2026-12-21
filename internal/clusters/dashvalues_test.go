package clusters

import (
	"math"
	"strconv"
	"testing"
	"time"

	"koncierge/internal/dashboard"
	"koncierge/internal/sim"
)

func measureOf(t *testing.T, name string) dashboard.Measure {
	t.Helper()
	m, ok := dashboard.MeasureByName(name)
	if !ok {
		t.Fatalf("no measure %s", name)
	}
	return m
}

func newValuesRig(t *testing.T) (*rig, *handlers) {
	r := newRig(t)
	r.run(4 * 40)
	return r, &handlers{s: r.server, reg: r.reg}
}

func TestCurrentValuesGaugeAndCounter(t *testing.T) {
	r, h := newValuesRig(t)
	snap := r.c.coll.Latest()
	topics := snap.Topology.TopicNames()
	size, err := h.currentValues(r.ctx, r.c, measureOf(t, "topic_size"), topics)
	if err != nil {
		t.Fatal(err)
	}
	if size["orders"] <= 0 {
		t.Errorf("gauge: orders has a size, got %v", size)
	}
	rate, err := h.currentValues(r.ctx, r.c, measureOf(t, "topic_rate"), topics)
	if err != nil {
		t.Fatal(err)
	}
	if v := rate["clickstream"]; v < 54 || v > 66 { // 60 messages per second in the simulation
		t.Errorf("counter: clickstream runs at 60 msg/s, got %v", rate)
	}
	if _, ok := size["no-such-topic"]; ok {
		t.Errorf("a name with no value is absent")
	}
}

func TestCurrentValuesGroupReadSumsItsTopics(t *testing.T) {
	r := newRig(t)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "second", Partitions: 1, RF: 3, RateMsgsPerSec: 10}); err != nil {
		t.Fatal(err)
	}
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "multi", Topics: []string{"clickstream", "second"}}); err != nil {
		t.Fatal(err)
	}
	r.run(4 * 40)
	h := &handlers{s: r.server, reg: r.reg}
	m := measureOf(t, "group_read")
	got, err := h.currentValues(r.ctx, r.c, m, []string{"multi"})
	if err != nil {
		t.Fatal(err)
	}
	pairs, err := h.latestOf(r.ctx, r.c, m, []string{"multi|clickstream", "multi|second"})
	if err != nil {
		t.Fatal(err)
	}
	if len(pairs) != 2 || got["multi"] < 60 || math.Abs(got["multi"]-pairs["multi|clickstream"]-pairs["multi|second"]) > 1e-9 {
		t.Errorf("group_read multi = %v, pairs = %v", got, pairs)
	}
}

func TestCurrentValuesRackIsTheSumOfItsBrokers(t *testing.T) {
	r, h := newValuesRig(t)
	snap := r.c.coll.Latest()
	var ids []string
	for _, b := range snap.Topology.Brokers {
		ids = append(ids, strconv.Itoa(int(b.ID)))
	}
	disks, err := h.currentValues(r.ctx, r.c, measureOf(t, "broker_disk"), ids)
	if err != nil {
		t.Fatal(err)
	}
	total := 0.0
	for _, v := range disks {
		total += v
	}
	racks := existingNames(r.c, snap, dashboard.ObjRack)
	rv, err := h.currentValues(r.ctx, r.c, measureOf(t, "rack_disk"), racks)
	if err != nil {
		t.Fatal(err)
	}
	sum := 0.0
	for _, v := range rv {
		sum += v
	}
	if total <= 0 || math.Abs(sum-total) > 1e-6*total {
		t.Errorf("racks %v sum to %v, brokers to %v", rv, sum, total)
	}
}

func TestResolveTopTwoByDelay(t *testing.T) {
	r, h := newValuesRig(t)
	b := selBlock("group", dashboard.Selection{Mode: "top", N: 2, By: "group_delay"})
	names, known, err := h.resolveBlock(r.ctx, b)
	if err != nil || !known || len(names) != 2 {
		t.Fatalf("top 2: %v %v %v", names, known, err)
	}
	all := existingNames(r.c, r.c.coll.Latest(), dashboard.ObjGroup)
	vals, _ := h.currentValues(r.ctx, r.c, measureOf(t, "group_delay"), all)
	want := rankNames(all, vals)[:2]
	if names[0] != want[0] || names[1] != want[1] {
		t.Errorf("top 2 = %v, want %v", names, want)
	}
	if vals[names[0]] < vals[names[1]] {
		t.Errorf("not in decreasing order: %v", vals)
	}
}

func TestResolveTopThreeByGrowth(t *testing.T) {
	r, h := newValuesRig(t)
	b := selBlock("topic", dashboard.Selection{Mode: "top", N: 3, By: dashboard.TopicGrowth})
	b.Window = "24h"
	names, known, err := h.resolveBlock(r.ctx, b)
	if err != nil || !known || len(names) != 3 {
		t.Fatalf("top 3 by growth: %v %v %v", names, known, err)
	}
	all := existingNames(r.c, r.c.coll.Latest(), dashboard.ObjTopic)
	now := r.clk.Now().Unix()
	vals, err := h.growthOf(r.ctx, r.c, all, now-24*3600, now)
	if err != nil || len(vals) == 0 {
		t.Fatalf("growth: %v %v", vals, err)
	}
	for i, want := range rankNames(all, vals)[:3] {
		if names[i] != want {
			t.Errorf("top 3 = %v, want %v first", names, want)
		}
	}
	if vals[names[0]] < vals[names[1]] || vals[names[1]] < vals[names[2]] {
		t.Errorf("not in decreasing order: %v", vals)
	}
}

func TestRankGrowthNamesFallAndMissing(t *testing.T) {
	vals := map[string]float64{"up": 500, "flat": 0, "down": -300}
	got := rankNames([]string{"nodata", "down", "up", "flat"}, vals)
	want := []string{"up", "flat", "down", "nodata"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("rank = %v, want %v", got, want)
		}
	}
}

func TestCapNamesSetsAsideTheLastOnes(t *testing.T) {
	r, h := newValuesRig(t)
	topics := r.c.coll.Latest().Topology.TopicNames() // 8 topics: more than the 4 of a line
	b := dashboard.Block{Form: "line", Object: "topic", Measure: "topic_rate", Reduce: "each"}
	kept, more, err := h.capNames(r.ctx, r.c, b, topics)
	if err != nil {
		t.Fatal(err)
	}
	if len(kept) != 4 || more != len(topics)-4 || kept[0] != "clickstream" {
		t.Errorf("kept %v more %d of %d", kept, more, len(topics))
	}
	b.Form = "heat"
	if k, m, _ := h.capNames(r.ctx, r.c, b, topics); m != 0 || len(k) != len(topics) {
		t.Errorf("under the cap: %d %d", len(k), m)
	}
	b.Form, b.Reduce = "line", "sum"
	if k, m, _ := h.capNames(r.ctx, r.c, b, topics); m != 0 || len(k) != len(topics) {
		t.Errorf("a sum folds all: %d %d", len(k), m)
	}
}

func TestCurrentValuesKeptWhenTheClusterHasBeenOutOfReachForLong(t *testing.T) {
	r, h := newValuesRig(t)
	b := selBlock("topic", dashboard.Selection{Mode: "top", N: 2, By: "topic_rate"})
	before, known, err := h.resolveBlock(r.ctx, b)
	if err != nil || !known || len(before) != 2 {
		t.Fatalf("top 2: %v %v %v", before, known, err)
	}
	m := measureOf(t, "topic_rate")
	vals, err := h.currentValues(r.ctx, r.c, m, before)
	if err != nil || len(vals) != 2 {
		t.Fatalf("values: %v %v", vals, err)
	}
	r.clk.Advance(3 * time.Hour) // no new collection: the last reading is now far behind the clock
	after, _, err := h.resolveBlock(r.ctx, b)
	if err != nil || len(after) != 2 || after[0] != before[0] || after[1] != before[1] {
		t.Errorf("top 2 after the outage: %v %v, was %v", after, err, before)
	}
	late, err := h.currentValues(r.ctx, r.c, m, before)
	if err != nil || len(late) != 2 {
		t.Errorf("values after the outage: %v %v", late, err)
	}
}

func TestTopIsCheckedAgainstWhatTheClusterHas(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: manual\n")
	r.run(4)
	top := func() map[string]any {
		return map[string]any{"form": "bars", "clusters": []string{"demo"}, "object": "group",
			"selection": map[string]any{"mode": "top", "n": 3, "by": "group_lag"}, "measure": "group_lag", "reduce": "each", "window": "now"}
	}
	if code := r.putBlock(dashAlice, "t0", top()); code != 200 {
		t.Fatalf("top 3 of the groups there are: %d", code)
	}
	var keep string
	for _, g := range r.c.coll.Latest().Topology.Groups {
		if keep == "" {
			keep = g.Name
			continue
		}
		if err := r.sim.SetGroupBehaviour(g.Name, sim.Stopped); err != nil {
			t.Fatal(err)
		}
		if err := r.sim.GroupDelete(r.ctx, g.Name); err != nil {
			t.Fatal(err)
		}
	}
	r.run(4 * 40)
	if code := r.putBlock(dashAlice, "t1", top()); code != 400 {
		t.Errorf("bars of a top 3 over one group: %d", code)
	}
	if err := r.sim.SetGroupBehaviour(keep, sim.Stopped); err != nil {
		t.Fatal(err)
	}
	if err := r.sim.GroupDelete(r.ctx, keep); err != nil {
		t.Fatal(err)
	}
	r.run(4 * 40)
	if code := r.putBlock(dashAlice, "t2", top()); code != 400 {
		t.Errorf("a top over no group at all: %d", code)
	}
}

// A share stored from 0 to 1 comes out in percent (Scale 100); a rack reads its brokers as they are.
func TestCurrentValuesScale(t *testing.T) {
	r, h := newValuesRig(t)
	var ids []string
	for _, b := range r.c.coll.Latest().Topology.Brokers {
		ids = append(ids, strconv.Itoa(int(b.ID)))
	}
	m := measureOf(t, "broker_disk_ratio")
	shown, err := h.currentValues(r.ctx, r.c, m, ids)
	if err != nil {
		t.Fatal(err)
	}
	m.Scale = 0
	raw, err := h.currentValues(r.ctx, r.c, m, ids)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) == 0 {
		t.Fatal("the simulation has no disk share")
	}
	for id, v := range raw {
		if math.Abs(shown[id]-100*v) > 1e-9 || v > 1 {
			t.Errorf("broker %s: raw %v, shown %v", id, v, shown[id])
		}
	}
}

// the measures of the agent of a broker are read from the series of the agent, ready to show: a share kept from 0 to 1
// comes out as a percentage, a duration as it is.
func TestCurrentValuesBrokerAgentMeasures(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(8)
	h := &handlers{s: r.server, reg: r.reg}
	var ids []string
	for _, b := range r.c.coll.Latest().Topology.Brokers {
		ids = append(ids, strconv.Itoa(int(b.ID)))
	}
	for _, m := range dashboard.Measures {
		if m.Agent != dashboard.AgentBroker {
			continue
		}
		got, err := h.currentValues(r.ctx, r.c, m, ids)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) == 0 && m.Name != "broker_offline_partitions" {
			t.Errorf("%s: no value", m.Name)
		}
		if m.Scale == 100 {
			for id, v := range got {
				if v < 0 || v > 100 {
					t.Errorf("%s of %s is %v: a percentage is expected", m.Name, id, v)
				}
			}
		}
	}
	idle, _ := h.currentValues(r.ctx, r.c, measureOf(t, "broker_request_handler_idle"), []string{"1"})
	if v := idle["1"]; v < 90 || v > 100 { // the simulation keeps a calm broker at about 98 % idle
		t.Errorf("handler idle of a calm broker: %v, want about 98", v)
	}
	if m := measureOf(t, "broker_process_cpu"); !m.Usual {
		t.Error("process_cpu draws the usual range")
	}
}

// a machine folds its items (the mount points, the disks, the interfaces) of its last reading by the fold of the measure.
func TestCurrentValuesHostFoldsItsItems(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(8)
	h := &handlers{s: r.server, reg: r.reg}
	hosts := []string{"kafka-a", "kafka-b", "no-such-host"}

	fs, err := h.currentValues(r.ctx, r.c, measureOf(t, "host_fs_used_ratio"), hosts)
	if err != nil {
		t.Fatal(err)
	}
	// the fullest of the mount points: /data/broker-5 of kafka-b at 92 %, "/" at 31 % on kafka-a
	if math.Abs(fs["kafka-b"]-92) > 0.01 || math.Abs(fs["kafka-a"]-31) > 0.01 {
		t.Errorf("fullest file system: %v", fs)
	}
	if _, ok := fs["no-such-host"]; ok {
		t.Errorf("a machine with no reading is absent: %v", fs)
	}
	sum := measureOf(t, "host_fs_used_ratio")
	sum.Fold = dashboard.FoldSum
	total, err := h.currentValues(r.ctx, r.c, sum, hosts[:2])
	if err != nil {
		t.Fatal(err)
	}
	if total["kafka-b"] <= fs["kafka-b"]+30 { // the sum of the five mount points is over the fullest one
		t.Errorf("the sum folds the mount points: %v against %v", total, fs)
	}
	cpu, _ := h.currentValues(r.ctx, r.c, measureOf(t, "host_cpu_busy"), hosts[:2])
	if v := cpu["kafka-a"]; v <= 0 || v > 100 {
		t.Errorf("cpu in percent: %v", cpu)
	}
	net, _ := h.currentValues(r.ctx, r.c, measureOf(t, "host_net_receive_bytes"), hosts[:2])
	if v := net["kafka-a"]; v < 1000 || v > 1e6 {
		t.Errorf("network in bytes per second: %v", net)
	}
}
