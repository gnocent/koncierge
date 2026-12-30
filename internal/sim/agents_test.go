package sim

import (
	"context"
	"math"
	"slices"
	"testing"
	"time"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/clock"
	"koncierge/internal/hostmetrics"
)

var agentStart = time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)

func brokerEndpoint(c *Cluster, id int32) brokermetrics.Endpoint {
	b := c.byID[id]
	return brokermetrics.Endpoint{Host: b.host, Port: int(b.port)}
}

// readTwice reads the agent of a broker, lets a minute pass, and reads it again.
func readTwice(t *testing.T, c *Cluster, clk *clock.Manual, id int32) (brokermetrics.Sample, brokermetrics.Sample) {
	t.Helper()
	a, err := c.BrokerAgents().Read(context.Background(), brokerEndpoint(c, id))
	if err != nil {
		t.Fatal(err)
	}
	clk.Advance(time.Minute)
	b, err := c.BrokerAgents().Read(context.Background(), brokerEndpoint(c, id))
	if err != nil {
		t.Fatal(err)
	}
	return a, b
}

func TestTheAgentsOfABrokerFollowTheTrafficItLeads(t *testing.T) {
	clk := clock.NewManual(agentStart)
	c, err := New("small", clk)
	if err != nil {
		t.Fatal(err)
	}
	// The production of the simulated cluster, all brokers together, is that of its topics:
	// 60 messages per second on clickstream, with a swell of a few percent.
	var msgs, in float64
	for _, b := range c.brokers {
		a, z := readTwice(t, c, clk, b.id)
		rs := brokermetrics.Rates(a, z)
		if len(rs.Reset) != 0 || rs.Interval != time.Minute {
			t.Fatalf("broker %d: %+v", b.id, rs)
		}
		msgs += rs.Values[brokermetrics.MessagesIn]
		in += rs.Values[brokermetrics.BytesIn]
		for _, m := range []brokermetrics.Metric{brokermetrics.BytesOut, brokermetrics.IsrShrinks, brokermetrics.BytesRejected} {
			if _, ok := rs.Values[m]; !ok {
				t.Errorf("broker %d: no rate for %s", b.id, m)
			}
		}
		idle := rs.Values[brokermetrics.RequestHandlerIdle]
		if z.AllPools != slices.Contains(c.voters, b.id) {
			t.Errorf("broker %d: AllPools %v", b.id, z.AllPools)
		}
		// A voter has the counter that adds up two pools: Kafka 3.9 in combined mode.
		if !z.AllPools && (idle < 0.9 || idle > 1) || z.AllPools && (idle < 1.8 || idle > 2) {
			t.Errorf("broker %d: idle %v", b.id, idle)
		}
		if _, ok := z.Gauges[brokermetrics.ActiveController]; ok != z.AllPools {
			t.Errorf("broker %d: the controller metrics are those of the voters", b.id)
		}
		if len(z.MissingRequired()) != 0 || !slices.Contains(z.Missing, brokermetrics.LeaderElections) {
			t.Errorf("broker %d: missing %v", b.id, z.Missing)
		}
	}
	if math.Abs(msgs-60) > 60*0.15 {
		t.Errorf("%v messages per second in all, the topics produce 60", msgs)
	}
	if want := 60.0 * 512; math.Abs(in-want) > want*0.15 { // 512 bytes a message
		t.Errorf("%v bytes per second in all, want about %v", in, want)
	}
	// Exactly one controller is active.
	active := 0.0
	for _, b := range c.brokers {
		s, _ := c.BrokerAgents().Read(context.Background(), brokerEndpoint(c, b.id))
		active += s.Gauges[brokermetrics.ActiveController]
	}
	if active != 1 {
		t.Errorf("%v active controllers", active)
	}
}

func TestADownBrokerHasNoAgentAndItsCountersStartAgain(t *testing.T) {
	clk := clock.NewManual(agentStart)
	c, _ := New("small", clk)
	_, before := readTwice(t, c, clk, 2)
	if err := c.BrokerDown(2); err != nil {
		t.Fatal(err)
	}
	if _, err := c.BrokerAgents().Read(context.Background(), brokerEndpoint(c, 2)); err == nil {
		t.Fatal("a stopped broker answers")
	}
	clk.Advance(time.Minute)
	if err := c.BrokerUp(2); err != nil {
		t.Fatal(err)
	}
	after, err := c.BrokerAgents().Read(context.Background(), brokerEndpoint(c, 2))
	if err != nil {
		t.Fatal(err)
	}
	// The process started again: its counters are those of a new process, which are not
	// above the old ones by the traffic of the minutes that went by.
	if after.Counters[brokermetrics.RequestHandlerIdle] >= before.Counters[brokermetrics.RequestHandlerIdle] {
		t.Errorf("the counters go on across a restart: %v -> %v", before.Counters[brokermetrics.RequestHandlerIdle], after.Counters[brokermetrics.RequestHandlerIdle])
	}
	// SetAgentSilent is what a test of a silent agent turns.
	c.SetAgentSilent(2, true)
	if _, err := c.BrokerAgents().Read(context.Background(), brokerEndpoint(c, 2)); err == nil {
		t.Error("a silent agent answers")
	}
	c.SetAgentSilent(2, false)
	if _, err := c.BrokerAgents().Read(context.Background(), brokerEndpoint(c, 2)); err != nil {
		t.Error(err)
	}
}

func TestThePresetOfAgentsInTroubleHasEachTrouble(t *testing.T) {
	clk := clock.NewManual(agentStart)
	c, err := New("agents", clk)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.BrokerAgents().Read(context.Background(), brokerEndpoint(c, 3)); err == nil {
		t.Error("broker 3 has a silent agent")
	}
	_, z2 := readTwice(t, c, clk, 2)
	if _, ok := z2.Gauges[brokermetrics.ProcessCPU]; ok || !slices.Equal(z2.MissingRequired(), []brokermetrics.Metric{brokermetrics.ProcessCPU}) {
		t.Errorf("broker 2 exports no CPU: %v", z2.MissingRequired())
	}
	a4, z4 := readTwice(t, c, clk, 4)
	if idle := brokermetrics.Rates(a4, z4).Values[brokermetrics.RequestHandlerIdle]; idle > 0.1 {
		t.Errorf("broker 4 is saturated: idle %v", idle)
	}

	ep := func(machine string) hostmetrics.Endpoint { return hostmetrics.Endpoint{Host: machine} }
	if _, err := c.HostAgents().Read(context.Background(), ep("kafka-c")); err == nil {
		t.Error("the node_exporter of kafka-c is silent")
	}
	if _, err := c.HostAgents().Read(context.Background(), ep("nowhere")); err == nil {
		t.Error("an unknown machine answers")
	}
	h1, err := c.HostAgents().Read(context.Background(), ep("kafka-b"))
	if err != nil {
		t.Fatal(err)
	}
	clk.Advance(time.Minute)
	h2, _ := c.HostAgents().Read(context.Background(), ep("kafka-b"))
	vals := hostmetrics.Rates(h1, h2).Values
	if busy := vals[hostmetrics.Key{Metric: hostmetrics.CPUBusy}]; busy <= 0 || busy >= 1 {
		t.Errorf("cpu busy %v", busy)
	}
	for _, k := range []hostmetrics.Key{{Metric: hostmetrics.DiskWritten, Item: "nvme0n1"}, {Metric: hostmetrics.NetReceived, Item: "eth0"}, {Metric: hostmetrics.NetTransmitted, Item: "eth0"}} {
		if v, ok := vals[k]; !ok || v <= 0 {
			t.Errorf("%v: %v %v", k, v, ok)
		}
	}
	// A file system of kafka-b is nearly full, the others are not.
	full := 0
	for k, size := range h2.Gauges {
		if k.Metric != hostmetrics.FSSize {
			continue
		}
		free := h2.Gauges[hostmetrics.Key{Metric: hostmetrics.FSFree, Item: k.Item}]
		if used := 1 - free/size; used > 0.85 {
			full++
			if k.Item != "/data/broker-5" {
				t.Errorf("%s is full", k.Item)
			}
		}
	}
	if full != 1 {
		t.Errorf("%d file systems are full", full)
	}
}

func TestAMachineIsReadByTheHostOfItsFirstBroker(t *testing.T) {
	clk := clock.NewManual(agentStart)
	c, _ := New("small", clk)
	s, err := c.HostAgents().Read(context.Background(), hostmetrics.Endpoint{Host: c.machines[0].name})
	if err != nil {
		t.Fatal(err)
	}
	// One mount per broker, the root, /var and /var/log.
	mounts := 0
	for k := range s.Gauges {
		if k.Metric == hostmetrics.FSSize {
			mounts++
		}
	}
	if mounts != 3+len(c.machines[0].brokers) {
		t.Errorf("%d mount points", mounts)
	}
	if s.Gauges[hostmetrics.Key{Metric: hostmetrics.CPUCores}] != hostCores {
		t.Errorf("%v", s.Gauges)
	}
}

func TestThePresetOfThresholdsHasTheTotalsTheFailuresAndTheDescriptors(t *testing.T) {
	clk := clock.NewManual(agentStart)
	c, err := New("thresholds", clk)
	if err != nil {
		t.Fatal(err)
	}
	val := func(id int32) map[brokermetrics.Metric]float64 {
		a, z := readTwice(t, c, clk, id)
		v := brokermetrics.Rates(a, z).Values
		for m, g := range z.Gauges {
			v[m] = g
		}
		return v
	}
	v := val(2)
	d := brokermetrics.Derived(v)
	if math.Abs(d[brokermetrics.ProduceFailedRatio]-0.25) > 0.01 || math.Abs(d[brokermetrics.FetchFailedRatio]-0.12) > 0.01 {
		t.Errorf("failing broker: %v", d)
	}
	if d := brokermetrics.Derived(val(1)); d[brokermetrics.ProduceFailedRatio] != 0 || d[brokermetrics.FDUsedRatio] > 0.01 {
		t.Errorf("a healthy broker: %v", d)
	}
	if d := brokermetrics.Derived(val(5)); math.Abs(d[brokermetrics.FDUsedRatio]-0.93) > 0.001 {
		t.Errorf("full descriptors: %v", d)
	}
	// No totals: no share, and the metrics are missing but not required.
	a, z := readTwice(t, c, clk, 7)
	if d := brokermetrics.Derived(brokermetrics.Rates(a, z).Values); len(d) != 0 {
		t.Errorf("no totals: %v", d)
	}
	if len(z.MissingRequired()) != 0 {
		t.Errorf("required missing: %v", z.MissingRequired())
	}
}

// The machine carries its brokers: its processor is at least the sum of the shares of their processes, and a little more.
func TestTheProcessorOfAMachineIsThatOfItsBrokersAndTheSystem(t *testing.T) {
	clk := clock.NewManual(agentStart)
	c, err := New("small", clk)
	if err != nil {
		t.Fatal(err)
	}
	m := c.machines[0]
	h1, err := c.HostAgents().Read(context.Background(), hostmetrics.Endpoint{Host: m.name})
	if err != nil {
		t.Fatal(err)
	}
	clk.Advance(time.Minute)
	h2, _ := c.HostAgents().Read(context.Background(), hostmetrics.Endpoint{Host: m.name})
	busy := hostmetrics.Rates(h1, h2).Values[hostmetrics.Key{Metric: hostmetrics.CPUBusy}]
	var sum float64
	for _, b := range m.brokers {
		z, err := c.BrokerAgents().Read(context.Background(), brokerEndpoint(c, b.id))
		if err != nil {
			t.Fatal(err)
		}
		sum += z.Gauges[brokermetrics.ProcessCPU]
	}
	if busy < sum || busy > sum+0.1 {
		t.Errorf("machine %s: processor %v, its %d brokers %v", m.name, busy, len(m.brokers), sum)
	}
}
