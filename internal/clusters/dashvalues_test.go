package clusters

import (
	"math"
	"slices"
	"strconv"
	"testing"
	"time"

	"koncierge/internal/collector"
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

// The slice of 5 min in progress is not divided by the length of a whole one: the speed holds at every cycle of a slice.
func TestCurrentValuesOfACounterHoldInTheSliceInProgress(t *testing.T) {
	r, h := newValuesRig(t)
	m := measureOf(t, "topic_rate")
	for i := range 24 {
		r.run(1)
		rate, err := h.currentValues(r.ctx, r.c, m, []string{"clickstream"})
		if err != nil {
			t.Fatal(err)
		}
		if v := rate["clickstream"]; v < 54 || v > 66 { // 60 messages per second in the simulation
			t.Errorf("cycle %d: clickstream runs at 60 msg/s, got %v", i, rate)
		}
	}
}

// A cluster that stops answering just after a slice has begun leaves that slice with a cycle or two of measures: the
// speed is still that of the slices before it, once the 5 min are over too.
func TestCurrentValuesOfACounterHoldWhenTheCollectionStops(t *testing.T) {
	r, h := newValuesRig(t)
	m := measureOf(t, "topic_rate")
	for r.clk.Now().Unix()%int64(collector.StepAgg) != 0 {
		r.run(1)
	}
	r.run(2)
	for i := range 8 {
		rate, err := h.currentValues(r.ctx, r.c, m, []string{"clickstream"})
		if err != nil {
			t.Fatal(err)
		}
		if v := rate["clickstream"]; v < 54 || v > 66 {
			t.Errorf("%d min after the last cycle: clickstream ran at 60 msg/s, got %v", i, rate)
		}
		r.clk.Advance(time.Minute)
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
	// the fullest of the mount points: /data/broker-5 of kafka-b at 92 %, /var/log at 71 % on kafka-a
	if math.Abs(fs["kafka-b"]-92) > 0.01 || math.Abs(fs["kafka-a"]-71) > 0.01 {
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

func TestCurrentValuesGroupTopicDelayIsTheMaxOfItsPairs(t *testing.T) {
	r := newRig(t)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "second", Partitions: 1, RF: 3, RateMsgsPerSec: 10}); err != nil {
		t.Fatal(err)
	}
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "multi", Topics: []string{"clickstream", "second"}}); err != nil {
		t.Fatal(err)
	}
	r.run(4 * 40)
	h := &handlers{s: r.server, reg: r.reg}
	m := measureOf(t, "group_topic_delay")
	got, err := h.currentValues(r.ctx, r.c, m, []string{"multi"})
	if err != nil {
		t.Fatal(err)
	}
	pairs, err := h.latestOf(r.ctx, r.c, m, []string{"multi|clickstream", "multi|second"})
	if err != nil {
		t.Fatal(err)
	}
	if len(pairs) != 2 {
		t.Fatalf("two pairs expected, got %v", pairs)
	}
	want := math.Max(pairs["multi|clickstream"], pairs["multi|second"])
	if math.Abs(got["multi"]-want) > 1e-9 {
		t.Errorf("group_topic_delay multi = %v, want the max %v of %v", got, want, pairs)
	}
}

func TestMemberKeysOfGroupTopicDelayArePairsAndAPairIsItsOwnKey(t *testing.T) {
	r := newRig(t)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "second", Partitions: 1, RF: 3, RateMsgsPerSec: 10}); err != nil {
		t.Fatal(err)
	}
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "multi", Topics: []string{"clickstream", "second"}}); err != nil {
		t.Fatal(err)
	}
	r.run(4 * 40)
	m := measureOf(t, "group_topic_delay")
	if !grouped(m) || objectReduce(m) != "max" {
		t.Errorf("a group in delay is the max of its pairs: grouped %v, reduce %q", grouped(m), objectReduce(m))
	}
	kind, keysOf := memberKeys(r.c, m, []string{"multi", "multi|second"})
	if kind != m.Kind {
		t.Errorf("kind %q", kind)
	}
	got := slices.Clone(keysOf["multi"])
	slices.Sort(got)
	if !slices.Equal(got, []string{"multi|clickstream", "multi|second"}) {
		t.Errorf("keys of the group: %v", got)
	}
	if !slices.Equal(keysOf["multi|second"], []string{"multi|second"}) {
		t.Errorf("a pair is its own key: %v", keysOf)
	}
}

// The drawing of the delay in time names pairs "group|topic": a pair name rends the value of its pair, an ordinary group
// still rends the worst of its pairs.
func TestPairValuesOfPairNames(t *testing.T) {
	r := newRig(t)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "second", Partitions: 1, RF: 3, RateMsgsPerSec: 10}); err != nil {
		t.Fatal(err)
	}
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "multi", Topics: []string{"clickstream", "second"}}); err != nil {
		t.Fatal(err)
	}
	r.run(4 * 40)
	h := &handlers{s: r.server, reg: r.reg}
	m := measureOf(t, "group_topic_delay")
	pairs, err := h.latestOf(r.ctx, r.c, m, []string{"multi|clickstream", "multi|second"})
	if err != nil || len(pairs) != 2 {
		t.Fatalf("%v %v", pairs, err)
	}
	got, err := h.pairValues(r.ctx, r.c, m, []string{"multi|clickstream", "multi|second", "nobody|x"})
	if err != nil {
		t.Fatal(err)
	}
	grp, err := h.pairValues(r.ctx, r.c, m, []string{"multi"})
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"multi|clickstream", "multi|second"} {
		if v, ok := got[k]; !ok || math.Abs(v-pairs[k]) > 1e-9 {
			t.Errorf("%s = %v (%v), want %v", k, v, ok, pairs[k])
		}
	}
	want := math.Max(pairs["multi|clickstream"], pairs["multi|second"])
	if math.Abs(grp["multi"]-want) > 1e-9 {
		t.Errorf("multi = %v, want the worst %v", grp["multi"], want)
	}
	if _, ok := got["nobody|x"]; ok {
		t.Errorf("an unknown pair has no value: %v", got)
	}
}

func TestRankPutsTheWorstFirstForAMeasureBadWhenItFalls(t *testing.T) {
	vals := map[string]float64{"1": 97, "2": 5, "3": 60, "4": 90}
	names := []string{"1", "2", "3", "4"}
	idle := dashboard.Measure{Name: "broker_request_handler_idle"}
	if got := rankNamesBy(names, vals, dashboard.Peak(idle.Name) == "down"); got[0] != "2" || got[3] != "1" {
		t.Errorf("idle share: %v, the broker at 5 must come first", got)
	}
	if got := rankNames(names, vals); got[0] != "1" {
		t.Errorf("plain rank: %v", got)
	}
	var v *float64
	for _, x := range []float64{97, 5, 60} {
		f := foldValue(foldDir("max", idle), v, x)
		v = &f
	}
	if *v != 5 {
		t.Errorf("the worst of the idle shares = %v, want 5", *v)
	}
	if foldDir("max", dashboard.Measure{Name: "group_lag"}) != "max" || !worseThan(idle, 5, 97) || worseThan(idle, 97, 5) {
		t.Error("direction of the fold")
	}
}

// A pair asked for by its name and the group it belongs to, together: each has its value.
func TestPairValuesOfAGroupBesideItsPair(t *testing.T) {
	r := newRig(t)
	if err := r.sim.CreateTopic(sim.TopicSpec{Name: "second", Partitions: 1, RF: 3, RateMsgsPerSec: 10}); err != nil {
		t.Fatal(err)
	}
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "multi", Topics: []string{"clickstream", "second"}}); err != nil {
		t.Fatal(err)
	}
	r.run(4 * 40)
	h := &handlers{s: r.server, reg: r.reg}
	m := measureOf(t, "group_topic_delay")
	pairs, err := h.latestOf(r.ctx, r.c, m, []string{"multi|clickstream", "multi|second"})
	if err != nil || len(pairs) != 2 {
		t.Fatalf("%v %v", pairs, err)
	}
	worst := math.Max(pairs["multi|clickstream"], pairs["multi|second"])
	for _, names := range [][]string{{"multi|second", "multi"}, {"multi", "multi|second"}} {
		got, err := h.pairValues(r.ctx, r.c, m, names)
		if err != nil {
			t.Fatal(err)
		}
		if v, ok := got["multi|second"]; !ok || math.Abs(v-pairs["multi|second"]) > 1e-9 {
			t.Errorf("%v: the pair = %v (%v), want %v", names, v, ok, pairs["multi|second"])
		}
		if v, ok := got["multi"]; !ok || math.Abs(v-worst) > 1e-9 {
			t.Errorf("%v: the group = %v (%v), want the worst %v", names, v, ok, worst)
		}
	}
}

// A consumer group whose name holds a "|" is a group, not a pair: it has its value, and its key is group|topic.
func TestAGroupWhoseNameHoldsABar(t *testing.T) {
	r := newRig(t)
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "a|b", Topics: []string{"clickstream"}}); err != nil {
		t.Fatal(err)
	}
	r.run(4 * 40)
	h := &handlers{s: r.server, reg: r.reg}
	m := measureOf(t, "group_topic_delay")
	if isPairName(r.c, "a|b") || !isPairName(r.c, "x|y") {
		t.Errorf("a known group is not a pair, an unknown name with a bar is: %v %v", isPairName(r.c, "a|b"), isPairName(r.c, "x|y"))
	}
	_, keys := memberKeys(r.c, m, []string{"a|b"})
	if !slices.Equal(keys["a|b"], []string{"a|b|clickstream"}) {
		t.Errorf("keys: %v", keys)
	}
	got, err := h.pairValues(r.ctx, r.c, m, []string{"a|b"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got["a|b"]; !ok {
		t.Errorf("the group has no value: %v", got)
	}
}

// A group named twice in a selection counts once: its value is the same as when it is named once.
func TestPairValuesCountAGroupNamedTwiceOnce(t *testing.T) {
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
	once, err := h.pairValues(r.ctx, r.c, m, []string{"multi"})
	if err != nil || once["multi"] == 0 {
		t.Fatalf("once: %v %v", once, err)
	}
	twice, err := h.pairValues(r.ctx, r.c, m, []string{"multi", "multi"})
	if err != nil {
		t.Fatal(err)
	}
	if twice["multi"] != once["multi"] {
		t.Errorf("named twice = %v, once = %v", twice["multi"], once["multi"])
	}
}
