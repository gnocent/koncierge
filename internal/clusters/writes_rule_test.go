package clusters

import (
	"fmt"
	"testing"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/rules"
	"koncierge/internal/source"
)

// wrBroker is one broker of a hand-made cluster: its mean, its habit (0: unknown), its steps, and the brokers of its ISR.
type wrBroker struct {
	mean, usual, local, remote float64
	mute, idle                 bool // idle: its agent answers, nothing is written to it, so no mean
	isr                        []int32
	calls                      *float64 // Produce requests a second, when read
	p99only                    bool     // no mean, the lots and the P99 read: only commits of offsets come
}

// judgeOf judges the writes of a hand-made cluster of brokers 1..n, each leading one partition, at the limit.
func judgeOf(t *testing.T, bs []wrBroker, limit float64) map[int32]float64 {
	t.Helper()
	r := newRig(t)
	r.run(2)
	return sourcesOf(t, r, bs).slowWriteValues(limit)
}

// sourcesOf is one pass of the rules on a hand-made cluster; the passes of one rig share the memory of the cluster.
func sourcesOf(t *testing.T, r *rig, bs []wrBroker) *ruleSources {
	t.Helper()
	now := r.clk.Now().UnixMilli()
	topo := &source.Topology{}
	agents := collector.Agents{BrokersOn: true}
	var parts []source.Partition
	r.c.usual.pass = &usualPass{at: r.clk.Now(), writes: map[int32]*brokerWrite{}}
	for i, b := range bs {
		id := int32(i + 1)
		topo.Brokers = append(topo.Brokers, source.Broker{ID: id, Rack: "r"})
		isr := append([]int32{id}, b.isr...)
		parts = append(parts, source.Partition{ID: id, Leader: id, Replicas: isr, ISR: isr})
		vals := map[brokermetrics.Metric]float64{brokermetrics.ProduceMean: b.mean, brokermetrics.ProduceLocalMean: b.local,
			brokermetrics.ProduceRemoteMean: b.remote, brokermetrics.ProduceRequests: 100}
		if b.p99only {
			vals = map[brokermetrics.Metric]float64{brokermetrics.ProduceRequests: 100, brokermetrics.ProduceP99: 4}
		}
		a := collector.BrokerAgent{Values: vals, ValuesAt: now, ProduceCalls: b.calls}
		a.Name, a.OK, a.Tried = fmt.Sprint(id), true, true
		if b.mute {
			a.ValuesAt = now - 10*60*1000
		}
		if b.idle {
			a.Values = map[brokermetrics.Metric]float64{brokermetrics.ProduceRequests: 0}
		}
		agents.Brokers = append(agents.Brokers, a)
		if b.usual > 0 {
			r.c.usual.pass.writes[id] = &brokerWrite{ref: &usualRef{why: usualWhyNone, val: float32(b.usual), days: 7}}
		}
	}
	topo.Topics = []source.Topic{{Name: "t", Partitions: parts}}
	return &ruleSources{c: r.c, v: &view{Live: true, Topology: topo}, now: now, agents: &agents}
}

func TestSlowWriteValueIsOnTheBrokerInCause(t *testing.T) {
	waits := func(isr ...int32) wrBroker { return wrBroker{mean: 40, usual: 2, local: 0.5, remote: 38, isr: isr} }
	fine := wrBroker{mean: 2, usual: 2, local: 0.5, remote: 1}
	cases := []struct {
		name string
		bs   []wrBroker
		want map[int32]float64
	}{
		{"all is well", []wrBroker{fine, fine, fine}, map[int32]float64{1: 0, 2: 0, 3: 0}},
		{"the leader's own step: its own cause", []wrBroker{{mean: 60, usual: 5, local: 58, remote: 1}, fine, fine}, map[int32]float64{1: 60, 2: 0, 3: 0}},
		{"a named follower: the value is on it, 0 on those that wait", []wrBroker{waits(5), waits(5), waits(5), waits(5), {mean: 3, usual: 2, local: 30, remote: 1}, fine},
			map[int32]float64{1: 0, 2: 0, 3: 0, 4: 0, 5: 40, 6: 0}},
		{"copies without a name: each slow broker is its own cause", []wrBroker{waits(), waits(), fine}, map[int32]float64{1: 40, 2: 40, 3: 0}},
		{"nothing is written to a broker that answers: 0", []wrBroker{fine, {idle: true}, fine}, map[int32]float64{1: 0, 2: 0, 3: 0}},
		{"a broker that leads nothing, named for its copies", []wrBroker{waits(3), waits(3), {idle: true}, fine}, map[int32]float64{1: 0, 2: 0, 3: 40, 4: 0}},
		{"a mute agent has no value", []wrBroker{fine, {mute: true, mean: 2}, fine}, map[int32]float64{1: 0, 3: 0}},
		{"over the limit, habit unknown: no value", []wrBroker{{mean: 40, local: 38}, fine, fine}, map[int32]float64{2: 0, 3: 0}},
		{"under the limit, habit unknown: 0", []wrBroker{{mean: 4}, fine}, map[int32]float64{1: 0, 2: 0}},
		{"slow since always: 0", []wrBroker{{mean: 40, usual: 30, local: 38}, fine}, map[int32]float64{1: 0, 2: 0}},
		{"back to normal: 0", []wrBroker{{mean: 6, usual: 5, local: 4}, fine}, map[int32]float64{1: 0, 2: 0}},
	}
	for _, c := range cases {
		got := judgeOf(t, c.bs, 20)
		if len(got) != len(c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
			continue
		}
		for id, w := range c.want {
			if g, ok := got[id]; !ok || g < w-1e-9 || g > w+1e-9 {
				t.Errorf("%s: broker %d = %v (%v), want %v", c.name, id, g, ok, w)
			}
		}
	}
}

// A limit set to 50 ms: a write of 40 ms is under it.
func TestSlowWriteValueFollowsTheLimit(t *testing.T) {
	bs := []wrBroker{{mean: 40, usual: 2, local: 38}, {mean: 2, usual: 2}}
	if v := judgeOf(t, bs, 50); v[1] != 0 {
		t.Errorf("at 50 ms: %v", v)
	}
	if v := judgeOf(t, bs, 20); v[1] != 40 {
		t.Errorf("at 20 ms: %v", v)
	}
}

func TestShippedWritesThresholds(t *testing.T) {
	for _, n := range []string{rules.SlowWrites, rules.WritesThrottled} {
		def, ok := rules.LookupShippedThreshold(n)
		if !ok || def.Severity != "warn" || def.Family != rules.FamilyBrokers || def.For.Minutes() != 5 {
			t.Errorf("%s: %+v", n, def)
		}
	}
	m, ok := rules.Lookup(rules.BrokerSlowWriteMs)
	if !ok || rules.AllowsVs(m.Name) || rules.AllowsPeers(m) || rules.NoSeriesReason(m.Name) != "usual" || m.Unit != "ms" {
		t.Fatalf("%+v", m)
	}
	if rules.NoSeriesReason("broker.produce_throttle_ms") != "" {
		t.Error("the throttling has a series")
	}
	if _, ok := replaySpec(&rules.Rule{Def: m}); ok {
		t.Error("a replay for slow_write_ms")
	}
	if unreplayableReason(&rules.Rule{Def: m}) != "usual" {
		t.Error("reason")
	}
}

// The route takes the limits of the settings, a cut threshold keeping its value.
func TestWritesRouteTakesTheSetLimits(t *testing.T) {
	yaml := "clusters:\n  - id: demo\n    name: Demo\n    sim: thresholds\nalerts:\n  shipped:\n    - {name: slow_writes, value: 50, off_in: [production]}\n    - {name: writes_throttled, value: 70}\n"
	r, _ := rigShipped(t, yaml)
	h := &handlers{s: r.server, reg: r.reg}
	if slow, thr := h.writeLimits(); slow != 50 || thr != 70 {
		t.Errorf("%v %v", slow, thr)
	}
	if slow, thr := (&handlers{}).writeLimits(); slow != diag.WriteLimitMs || thr != rules.DefaultThrottleMs {
		t.Errorf("defaults: %v %v", slow, thr)
	}
}
