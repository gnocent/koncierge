package clusters

import (
	"fmt"
	"testing"
	"time"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/collector"
	"koncierge/internal/diag"
)

func (r *rig) lot(query string) brokerLotOut {
	r.t.Helper()
	var out brokerLotOut
	if status := r.get("/api/v1/clusters/demo/brokers/lot"+query, &out); status != 200 {
		r.t.Fatalf("lot%s: status %d", query, status)
	}
	return out
}

func lotMeasureOf(out brokerLotOut, id string) diag.LotMeasure {
	for _, m := range out.Measures {
		if m.ID == id {
			return m
		}
	}
	return diag.LotMeasure{}
}

func TestBrokerLotRoute(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(30)
	out := r.lot("")
	if out.By != "broker" || !out.Live || len(out.Brokers) == 0 || len(out.Measures) != 8 {
		t.Fatalf("answer: %+v", out)
	}
	one, three := out.Brokers[0], out.Brokers[2]
	if one.ID != 1 || one.State != diag.LotOK || one.Rack == "" || one.Machine == "" || one.Agent == nil || one.Agent.State != lotAgentOK {
		t.Fatalf("broker 1: %+v", one)
	}
	if in := one.Cells["bytes_in"]; in.Estimated || in.Value != r.agentValue("1", brokermetrics.BytesIn) {
		t.Errorf("broker 1 takes in: %+v", in)
	}
	if cpu, ok := one.Cells["cpu"]; !ok || cpu.Value != r.agentValue("1", brokermetrics.ProcessCPU) {
		t.Errorf("broker 1 processor: %+v", cpu)
	}
	// Broker 3 has an agent that never answers: the processor of its machine, said so, and estimated rates.
	if cpu, ok := three.Cells["cpu"]; !ok || !cpu.OfMachine || cpu.Machine == nil || cpu.Value != *cpu.Machine || three.Agent.State != lotAgentDown || three.Agent.Since == 0 || !three.Cells["bytes_in"].Estimated {
		t.Errorf("broker 3: %+v, agent %+v", three.Cells, three.Agent)
	}

	// A broker that left has its date and no cell.
	if err := r.sim.BrokerDown(2); err != nil {
		t.Fatal(err)
	}
	r.runAgents(3)
	two := r.lot("?by=broker").Brokers[1]
	if two.State != diag.LotLost || two.LostSince == 0 || len(two.Cells) != 0 {
		t.Errorf("lost broker: %+v", two)
	}
	if status := r.get("/api/v1/clusters/demo/brokers/lot?by=topic", nil); status != 400 {
		t.Errorf("by=topic: status %d", status)
	}
}

// Without an agent, and where the consumers read from the closest copy, the answer says why cells are missing.
func TestBrokerLotRouteSaysWhy(t *testing.T) {
	r := newRig(t)
	r.c.coll.CollectTopology(r.ctx)
	for _, b := range r.c.coll.Latest().Topology.Brokers {
		if err := r.sim.SetBrokerConfig(b.ID, "replica.selector.class", "org.apache.kafka.common.replica.RackAwareReplicaSelector"); err != nil {
			t.Fatal(err)
		}
	}
	r.run(4 * 30)
	out := r.lot("")
	for id, want := range map[string]string{"bytes_out": whyRackAware, "cpu": whyNoAgent, "ram": whyNoAgent, "bytes_in": ""} {
		if got := lotMeasureOf(out, id).Why; got != want {
			t.Errorf("%s: why %q, want %q", id, got, want)
		}
	}
	for _, b := range out.Brokers {
		if _, ok := b.Cells["bytes_out"]; ok {
			t.Errorf("broker %d gives out: %+v", b.ID, b.Cells["bytes_out"])
		}
	}
}

func TestLotByRack(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(30)
	for by, name := range map[string]func(diag.LotBroker) string{
		lotByRack:    func(b diag.LotBroker) string { return b.Rack },
		lotByMachine: func(b diag.LotBroker) string { return b.Machine },
	} {
		brokers, out := r.lot(""), r.lot("?by="+by)
		if out.By != by || len(out.Brokers) != 0 || len(out.Groups) == 0 || len(out.Measures) != 8 {
			t.Fatalf("%s: %+v", by, out)
		}
		g := out.Groups[0]
		var leaders float64
		for _, b := range brokers.Brokers {
			if name(b.LotBroker) == g.Name {
				leaders += b.Cells["leaders"].Value
			}
		}
		if got := g.Cells["leaders"].Value; got != leaders || len(g.Brokers) == 0 {
			t.Errorf("%s %s: leaders %v, want %v", by, g.Name, got, leaders)
		}
		if m := lotMeasureOf(out, "disk"); m.Warn != 0 || m.Bad != 0 {
			t.Errorf("%s: thresholds %+v", by, m)
		}
	}
}

func TestBrokerLotAtADate(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(90)
	at := t0.Add(60 * time.Minute).UnixMilli()
	out := r.lot(fmt.Sprintf("?at=%d", at))
	one := out.Brokers[0]
	if out.Live || out.At != at || one.Agent != nil || one.HostAgent != nil {
		t.Fatalf("answer: %+v", one)
	}
	for _, measure := range []string{"cpu", "ram", "bytes_in"} {
		if c, ok := one.Cells[measure]; !ok || c.Value <= 0 || c.Habit != nil {
			t.Errorf("broker 1 %s: %+v", measure, c)
		}
	}
	if got, want := one.Cells["bytes_in"].Value, r.traffic(at)[1].In.Value; got != want {
		t.Errorf("takes in %v, want %v", got, want)
	}
	// Broker 3 has an agent that never answered, but its machine was read: its cell is the machine's, said so.
	if c, ok := out.Brokers[2].Cells["cpu"]; !ok || !c.OfMachine || c.Value <= 0 {
		t.Errorf("broker 3: %+v", out.Brokers[2].Cells)
	}
	if g := r.lot(fmt.Sprintf("?by=machine&at=%d", at)).Groups[0]; g.Cells["cpu"].Value <= 0 {
		t.Errorf("machine %+v", g)
	}
}

func TestBrokerLotFollowsTheReadings(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(30)
	r.c.usual.pass = &usualPass{at: r.clk.Now(), bytesIn: map[int32]*usualRef{1: {why: usualWhyNone, val: 1234, days: 7}}}
	if h := r.lot("").Brokers[0].Cells["bytes_in"].Habit; h == nil || h.Value != 1234 || h.Days != 7 {
		t.Errorf("habit: %+v", h)
	}
	r.sim.SetAgentSilent(1, true)
	r.runAgents(2)
	one := r.lot("").Brokers[0]
	if cpu, ok := one.Cells["cpu"]; !ok || !cpu.OfMachine || one.Agent.State != lotAgentDown || !one.Cells["bytes_in"].Estimated || one.Cells["bytes_in"].Habit != nil {
		t.Errorf("silent agent: %+v", one.Cells)
	}
}

// A rate that leaves messages of unknown size out is said partial, on the broker and on its rack.
func TestLotSaysAPartialRate(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.clk.Advance(2 * time.Hour)
	now := r.clk.Now()
	from := now.Add(-time.Hour)
	for _, name := range []string{"1|bytes_in", "1|unsized_in"} {
		r.seedSeries(collector.KindBrokerEst, name, from, now, func(at time.Time) float64 { return at.Sub(from).Seconds() * 1000 / collector.MetricScale })
	}
	one := r.lot("").Brokers[0]
	if c := one.Cells["bytes_in"]; one.ID != 1 || c.Value == 0 || !c.Partial {
		t.Errorf("broker 1: %+v", c)
	}
	for _, g := range r.lot("?by=rack").Groups {
		if g.Name == one.Rack && !g.Cells["bytes_in"].Partial {
			t.Errorf("rack %s: %+v", g.Name, g.Cells["bytes_in"])
		}
	}
}

// A broker that says nothing has no rate once its last one is older than 15 minutes, not a rate of 0; what it copies is
// still told by the other leaders.
func TestLotHasNoRateForASilentBroker(t *testing.T) {
	r := newMuteRig(t)
	cycles := func(n int, mute ...[]int32) {
		for range n {
			r.topology(mute...)
			r.offsets(mute...)
		}
	}
	cycles(80)
	if c, ok := r.lot("").Brokers[6].Cells["bytes_in"]; !ok || c.Value == 0 {
		t.Fatalf("broker 7 before its silence: %+v", c)
	}
	cycles(100, []int32{7})
	seven := r.lot("").Brokers[6]
	for _, measure := range []string{"bytes_in", "bytes_out"} {
		if c, ok := seven.Cells[measure]; ok {
			t.Errorf("broker 7 %s: %+v", measure, c)
		}
	}
	if _, ok := seven.Cells["copied_in"]; !ok {
		t.Error("broker 7: what it copies is lost")
	}
}

// How many times its peers a broker writes is one number: the lower integer, taken from the comparison its level was
// judged on while the reading lasts.
func TestLotSaysOneWholeNumberOfTimes(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.clk.Advance(2 * time.Hour)
	now := r.clk.Now()
	from := now.Add(-time.Hour)
	for id := 1; id <= 12; id++ {
		rate := 1e6
		if id == 1 {
			rate = 9.5e6
		}
		r.seedSeries(collector.KindBrokerEst, fmt.Sprintf("%d|bytes_in", id), from, now, func(at time.Time) float64 { return at.Sub(from).Seconds() * rate / collector.MetricScale })
	}
	if c := r.lot("").Brokers[0].Cells["bytes_in"]; c.Times == nil || *c.Times != 9 || !c.Uneven {
		t.Fatalf("broker 1: %+v", c)
	}
	// Another number kept by the comparison of the levels is the one the lot writes.
	slot := r.clk.Now().Unix() / int64(collector.StepAgg)
	kept, ok := r.c.unevenMemo.get("", r.c.coll.Latest().Topology, slot)
	if !ok {
		t.Fatal("no comparison kept")
	}
	other := 5.7
	cell := kept.(unevenObjects).brokerCells["1"]["bytes_in"]
	cell.Times = &other
	kept.(unevenObjects).brokerCells["1"]["bytes_in"] = cell
	if c := r.lot("").Brokers[0].Cells["bytes_in"]; c.Times == nil || *c.Times != 5 {
		t.Errorf("broker 1 from the comparison kept: %+v", c)
	}
}
