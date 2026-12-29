package clusters

import (
	"context"
	"fmt"
	"math"
	"slices"
	"testing"
	"time"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/collector"
	"koncierge/internal/config"
	"koncierge/internal/diag"
	"koncierge/internal/hostmetrics"
	"koncierge/internal/series"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// seedBrokerMinutes writes a series of a minute of a broker metric, in the unit of the metric; f says false for a hole.
func (r *rig) seedBrokerMinutes(id int32, m brokermetrics.Metric, from, to time.Time, f func(t time.Time) (float64, bool)) {
	r.t.Helper()
	const step = int64(collector.StepCoarse)
	var blocks []store.SeriesBlock
	for hour := from.Unix() / 3600 * 3600; hour <= to.Unix(); hour += 3600 {
		vals := make([]int64, 3600/step)
		for i := range vals {
			t := hour + int64(i)*step
			vals[i] = series.Missing
			if t < from.Unix() || t > to.Unix() {
				continue
			}
			if v, ok := f(time.Unix(t, 0).UTC()); ok {
				vals[i] = int64(math.Round(v * collector.MetricScale))
			}
		}
		blocks = append(blocks, store.SeriesBlock{Key: collector.BrokerSeriesKey(id, m), Start: hour, Step: int32(step), Data: series.Encode(hour, int32(step), vals)})
	}
	if err := r.c.hist.PutSeries(context.Background(), collector.KindBrokerMetric, blocks); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) writes(query string) writesOut {
	r.t.Helper()
	var out writesOut
	if status := r.get("/api/v1/clusters/demo/writes"+query, &out); status != 200 {
		r.t.Fatalf("writes%s: status %d", query, status)
	}
	return out
}

// writesPastRig is a cluster with agents read once, the clock `later` after t0, and for every broker the means of 5 minutes of the 12 days before
// t0+1h (a habit of 5 ms, unless days is lower) and the minutes of the 3 hours before it; the mean of a minute of broker `slow` is 60 ms from the
// minute `from` to the date, but for the minutes that hole says.
type writesCase struct {
	days   int
	slow   int32
	from   time.Time
	hole   func(t time.Time) bool
	silent int32
	later  time.Duration
}

func writesPastRig(t *testing.T, c writesCase) (*rig, time.Time) {
	t.Helper()
	r := rigWith(t, agentsYAML)
	r.c.usualZone = usualTestZone
	r.runAgents(1)
	at := t0.Add(time.Hour)
	r.clk.Advance(c.later)
	for _, b := range r.c.coll.Latest().Topology.Brokers {
		id := b.ID
		r.seedSeries(collector.KindBrokerMetric, collector.BrokerSeriesKey(id, brokermetrics.ProduceMean), t0.AddDate(0, 0, -c.days), at, func(time.Time) float64 { return 5 })
		if c.later > 72*time.Hour {
			// beyond the minutes: the slices of 5 minutes hold the worst minute of each metric
			for _, m := range []brokermetrics.Metric{brokermetrics.ProduceQueueMean, brokermetrics.ProduceLocalMean, brokermetrics.ProduceRemoteMean, brokermetrics.ProduceResponseQueueMean, brokermetrics.ProduceSendMean} {
				r.seedSeries(collector.KindBrokerMetric, collector.BrokerSeriesKey(id, m), at.Add(-time.Hour), at, func(time.Time) float64 { return 1 })
			}
			if id == c.slow {
				r.seedSeries(collector.KindBrokerMetric, collector.BrokerSeriesKey(id, brokermetrics.ProduceMean), at.Add(-time.Hour), at, func(time.Time) float64 { return 60 })
				r.seedSeries(collector.KindBrokerMetric, collector.BrokerSeriesKey(id, brokermetrics.ProduceLocalMean), at.Add(-time.Hour), at, func(time.Time) float64 { return 58 })
			}
			continue
		}
		end := at
		if id == c.silent {
			end = at.Add(-time.Hour)
		}
		start := at.Add(-3 * time.Hour)
		steps := map[brokermetrics.Metric]float64{brokermetrics.ProduceQueueMean: 0.2, brokermetrics.ProduceLocalMean: 1, brokermetrics.ProduceRemoteMean: 3, brokermetrics.ProduceResponseQueueMean: 0.2, brokermetrics.ProduceSendMean: 0.3,
			brokermetrics.ProduceRequests: 100, brokermetrics.MessagesIn: 2000, brokermetrics.BytesIn: 2e6}
		for m, v := range steps {
			if id == c.slow && m == brokermetrics.ProduceLocalMean {
				v = 55
			}
			r.seedBrokerMinutes(id, m, start, end, func(time.Time) (float64, bool) { return v, true })
		}
		r.seedBrokerMinutes(id, brokermetrics.ProduceMean, start, end, func(ts time.Time) (float64, bool) {
			if id == c.slow && !ts.Before(c.from) {
				return 60, c.hole == nil || !c.hole(ts)
			}
			return 5, true
		})
	}
	return r, at
}

// writesDirect is the route called without the network, to see how many times the series were read.
func (r *rig) writesDirect(at time.Time) writesOut {
	r.t.Helper()
	topo, _, err := r.c.hist.StateAt(r.ctx, at.UnixMilli())
	if err != nil || topo == nil {
		r.t.Fatal("no state", err)
	}
	h := &handlers{s: r.server, reg: r.reg}
	out, err := h.writesOf(r.ctx, r.c, &view{At: at.UnixMilli(), Topology: topo}, r.c.coll.Agents())
	if err != nil {
		r.t.Fatal(err)
	}
	return out
}

func writeBrokerOf(t *testing.T, out writesOut, id int32) writeBrokerOut {
	t.Helper()
	for _, b := range out.Brokers {
		if b.ID == id {
			return b
		}
	}
	t.Fatalf("no broker %d in %d", id, len(out.Brokers))
	return writeBrokerOut{}
}

// A broker slow for 37 minutes, a hole of 3 minutes in them: the answer dates its start in the series of a minute, names the leader's
// disk, and the series are read together.
func TestWritesRouteDatesTheStartOfASlowBroker(t *testing.T) {
	at0 := t0.Add(time.Hour)
	from := at0.Add(-37 * time.Minute).Truncate(time.Minute)
	r, at := writesPastRig(t, writesCase{days: 12, slow: 2, from: from, later: 2 * time.Hour,
		hole: func(ts time.Time) bool {
			return ts.After(at0.Add(-20*time.Minute)) && ts.Before(at0.Add(-17*time.Minute))
		}})
	// the minute before the start is under the limit: it ends the period
	out := r.writes(fmt.Sprintf("?at=%d", at.UnixMilli()))
	if out.Live || out.At != at.UnixMilli() || out.State != diag.WriteSlow {
		t.Fatalf("answer: live %v at %d state %s", out.Live, out.At, out.State)
	}
	b := writeBrokerOf(t, out, 2)
	if b.State != diag.WriteSlow || b.Since == nil || *b.Since != from.UnixMilli() {
		t.Fatalf("broker 2: %+v since %v, want %d", b.State, b.Since, from.UnixMilli())
	}
	if b.Step != diag.StepLeader || b.Advice == nil || b.Advice.Code != "leader_disk" || b.UsualMs == nil || math.Abs(*b.UsualMs-5) > 1e-6 {
		t.Errorf("broker 2: step %q advice %+v usual %v", b.Step, b.Advice, b.UsualMs)
	}
	if out.Since == nil || *out.Since != from.UnixMilli() || out.Cause == nil || out.Cause.Step != diag.StepLeader {
		t.Errorf("cluster: since %v cause %+v", out.Since, out.Cause)
	}
	if b.Led == nil || b.Lots == nil || *b.Lots != 100 {
		t.Errorf("led %v lots %v", b.Led, b.Lots)
	}
	for _, o := range out.Brokers {
		if o.ID != 2 && (o.State != diag.WriteOK || o.Since != nil) {
			t.Errorf("broker %d: %s since %v", o.ID, o.State, o.Since)
		}
	}
	// the usual read, the series of the window, the series of the start: three reads for every broker
	if got := r.writesDirect(at).reads; got != 3 {
		t.Errorf("%d reads of series, want 3", got)
	}
}

// A hole of more than 5 minutes ends the slow period.
func TestWritesRouteStopsAtALongHole(t *testing.T) {
	at0 := t0.Add(time.Hour)
	r, at := writesPastRig(t, writesCase{days: 12, slow: 2, from: at0.Add(-60 * time.Minute), later: 2 * time.Hour,
		hole: func(ts time.Time) bool {
			return ts.After(at0.Add(-30*time.Minute)) && ts.Before(at0.Add(-20*time.Minute))
		}})
	b := writeBrokerOf(t, r.writes(fmt.Sprintf("?at=%d", at.UnixMilli())), 2)
	want := at0.Add(-20 * time.Minute).Truncate(time.Minute).UnixMilli()
	if b.Since == nil || *b.Since != want {
		t.Errorf("since %v, want %d", b.Since != nil && true, want)
		if b.Since != nil {
			t.Errorf("got %d", *b.Since)
		}
	}
}

// An agent that stopped before the date is mute; the others speak.
func TestWritesRouteSaysAMuteAgent(t *testing.T) {
	r, at := writesPastRig(t, writesCase{days: 12, silent: 3, later: 2 * time.Hour})
	out := r.writes(fmt.Sprintf("?at=%d", at.UnixMilli()))
	b := writeBrokerOf(t, out, 3)
	if b.State != diag.WriteSilent || b.MeanMs != nil || b.Advice != nil {
		t.Errorf("broker 3: %+v", b)
	}
	if o := writeBrokerOf(t, out, 1); o.State != diag.WriteOK || o.MeanMs == nil {
		t.Errorf("broker 1: %+v", o)
	}
}

// Nobody has a series at that date, and a cluster without agents: nothing is measured, no field is 0.
func TestWritesRouteWithoutAnyAgent(t *testing.T) {
	r, at := writesPastRig(t, writesCase{days: 0, later: 2 * time.Hour})
	_ = r
	r2 := rigWith(t, agentsYAML)
	r2.runAgents(1)
	r2.clk.Advance(2 * time.Hour)
	for name, rr := range map[string]*rig{"series missing": r2, "no agents": newRigRun(t)} {
		out := rr.writes(fmt.Sprintf("?at=%d", at.UnixMilli()))
		if out.State != diag.WriteUnknown || out.MeanMs != nil || out.Since != nil || out.Cause != nil || len(out.Brokers) == 0 {
			t.Errorf("%s: %s %v", name, out.State, out.Brokers)
		}
		for _, b := range out.Brokers {
			if b.State != diag.WriteUnknown || b.MeanMs != nil || b.Lots != nil {
				t.Errorf("%s broker %d: %+v", name, b.ID, b)
			}
		}
	}
}

func newRigRun(t *testing.T) *rig {
	r := newRig(t)
	r.run(2)
	r.clk.Advance(2 * time.Hour)
	return r
}

// With less than 7 days of history the habit is unknown: no verdict, but the figure and the advice of the longest step.
func TestWritesRouteWithAnUnknownHabit(t *testing.T) {
	at0 := t0.Add(time.Hour)
	r, at := writesPastRig(t, writesCase{days: 3, slow: 2, from: at0.Add(-30 * time.Minute), later: 2 * time.Hour})
	out := r.writes(fmt.Sprintf("?at=%d", at.UnixMilli()))
	b := writeBrokerOf(t, out, 2)
	if b.State != diag.WriteHigh || b.UsualMs != nil || b.Since != nil || b.Advice == nil || b.Advice.Code != "leader_disk" || out.Since != nil {
		t.Errorf("broker 2: %s usual %v since %v advice %+v", b.State, b.UsualMs, b.Since, b.Advice)
	}
}

// Beyond the 72 hours of the minutes, the last slice stands, the steps are brought back to the total, and no start is dated.
func TestWritesRouteBeyondTheMinutes(t *testing.T) {
	r, at := writesPastRig(t, writesCase{days: 12, slow: 2, later: 80 * time.Hour})
	out := r.writes(fmt.Sprintf("?at=%d", at.UnixMilli()))
	b := writeBrokerOf(t, out, 2)
	if b.State != diag.WriteSlow || b.Since != nil || out.Since != nil || b.MeanMs == nil || math.Abs(*b.MeanMs-60) > 1e-6 {
		t.Fatalf("broker 2: %s since %v mean %v", b.State, b.Since, b.MeanMs)
	}
	if b.Steps == nil || b.Step != diag.StepLeader {
		t.Fatalf("steps %+v", b.Steps)
	}
	sum := 0.0
	for _, v := range []*float64{b.Steps.Queue, b.Steps.Leader, b.Steps.Copies, b.Steps.Response} {
		if v != nil {
			sum += *v
		}
	}
	if sum > 60+1e-6 {
		t.Errorf("the steps add up to %v over the 60 ms of the total", sum)
	}
	if got := r.writesDirect(at).reads; got != 2 {
		t.Errorf("%d reads, want 2 (the usual and the window)", got)
	}
}

// A past date reads the processor of the machines too, beside the one of the brokers: without it, the advice would send to a machine that
// Koncierge measures.
func TestWritesRouteReadsTheMachinesOfThePast(t *testing.T) {
	r, at := writesPastRig(t, writesCase{days: 12, slow: 2, from: t0.Add(30 * time.Minute), later: 2 * time.Hour})
	hour := func(id int32, m brokermetrics.Metric, v float64) {
		r.seedBrokerMinutes(id, m, at.Add(-time.Hour), at, func(time.Time) (float64, bool) { return v, true })
	}
	hour(2, brokermetrics.ProcessCPU, 0.05)
	var busy []string
	for _, a := range r.c.coll.Agents().Hosts {
		if slices.Contains(a.Brokers, 2) {
			busy = append(busy, a.Name)
		}
	}
	if len(busy) != 1 {
		t.Fatalf("machines of broker 2: %v", busy)
	}
	vals := make([]int64, 60)
	for i := range vals {
		vals[i] = int64(math.Round(0.97 * collector.MetricScale))
	}
	key := collector.HostSeriesKey(busy[0], hostmetrics.Key{Metric: hostmetrics.CPUBusy})
	var blocks []store.SeriesBlock
	for hour := at.Add(-time.Hour).Unix() / 3600 * 3600; hour <= at.Unix(); hour += 3600 {
		blocks = append(blocks, store.SeriesBlock{Key: key, Start: hour, Step: 60, Data: series.Encode(hour, 60, vals)})
	}
	if err := r.c.hist.PutSeries(context.Background(), collector.KindHostMetric, blocks); err != nil {
		t.Fatal(err)
	}
	b := writeBrokerOf(t, r.writes(fmt.Sprintf("?at=%d", at.UnixMilli())), 2)
	if b.CPU == nil || math.Abs(*b.CPU-0.05) > 1e-6 || b.MachineCPU == nil || math.Abs(*b.MachineCPU-0.97) > 1e-6 {
		t.Errorf("processors of broker 2: its own %v, its machine %v", b.CPU, b.MachineCPU)
	}
}

// Live: the latest values of the agents, the smallest mean of the last 5 minutes, a start in the series; a mute agent says nothing.
func TestWritesLive(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(1)
	r.clk.Advance(time.Hour)
	now := r.clk.Now()
	c := r.c
	h := &handlers{s: r.server, reg: r.reg}
	topo := c.coll.Latest().Topology
	ms := now.UnixMilli()
	agents := collector.Agents{BrokersOn: true}
	for _, b := range topo.Brokers {
		vals := map[brokermetrics.Metric]float64{brokermetrics.ProduceMean: 5, brokermetrics.ProduceLocalMean: 1, brokermetrics.ProduceRemoteMean: 3, brokermetrics.ProduceRequests: 100}
		a := collector.BrokerAgent{Values: vals, ValuesAt: ms}
		a.Name, a.OK, a.Tried = fmt.Sprint(b.ID), true, true
		if b.ID == 2 {
			vals[brokermetrics.ProduceMean], vals[brokermetrics.ProduceLocalMean] = 60, 55
			r.seedBrokerMinutes(b.ID, brokermetrics.ProduceMean, now.Add(-40*time.Minute), now, func(ts time.Time) (float64, bool) {
				if ts.Before(now.Add(-10*time.Minute)) && !ts.Before(now.Add(-12*time.Minute)) {
					return 5, true // two quiet minutes end the slow period
				}
				return 60, true
			})
		} else {
			r.seedBrokerMinutes(b.ID, brokermetrics.ProduceMean, now.Add(-40*time.Minute), now, func(time.Time) (float64, bool) { return 5, true })
		}
		if b.ID == 3 {
			a.ValuesAt = ms - 10*60*1000 // mute: its last reading is 10 minutes old
		}
		agents.Brokers = append(agents.Brokers, a)
	}
	c.usual.pass = &usualPass{at: now, writes: map[int32]*brokerWrite{}}
	for _, b := range topo.Brokers {
		c.usual.pass.writes[b.ID] = &brokerWrite{ref: &usualRef{why: usualWhyNone, val: 5, days: 7}}
	}
	v := &view{Live: true, At: ms, Topology: topo, Snapshot: c.coll.Latest()}
	out, err := h.writesOf(context.Background(), c, v, agents)
	if err != nil {
		t.Fatal(err)
	}
	b := writeBrokerOf(t, out, 2)
	if !out.Live || b.State != diag.WriteSlow || b.Since == nil {
		t.Fatalf("broker 2: %s since %v", b.State, b.Since)
	}
	// the slow period began with the minute that follows the two quiet ones
	want := now.Add(-10 * time.Minute).Truncate(time.Minute).UnixMilli()
	if *b.Since > want+60_000 || *b.Since < want-60_000 {
		t.Errorf("since %d, want about %d", *b.Since, want)
	}
	if s := writeBrokerOf(t, out, 3); s.State != diag.WriteSilent || s.MeanMs != nil {
		t.Errorf("broker 3: %+v", s)
	}
	if out.reads != 2 {
		t.Errorf("%d reads, want 2", out.reads)
	}
}

// A hand-made cluster of 12 brokers: the 8 brokers that wait for their copies all have broker 5 in the ISR, and broker 5 alone is slow
// as a leader and as a follower: it is named.
func TestWritesNamesTheFollowerForEightBrokersInWait(t *testing.T) {
	topo := &source.Topology{}
	var part []source.Partition
	reads := map[int32]*writeRead{}
	usual := map[int32]*float64{}
	for id := int32(1); id <= 12; id++ {
		topo.Brokers = append(topo.Brokers, source.Broker{ID: id, Rack: "r" + fmt.Sprint(id%3)})
		part = append(part, source.Partition{ID: id, Leader: id, Replicas: []int32{id, 5, 6}, ISR: []int32{id, 5, 6}})
		r := &writeRead{agent: true, seen: true, step: 60, mean5: ptrOf(2.0), vals: map[brokermetrics.Metric]float64{
			brokermetrics.ProduceMean: 2, brokermetrics.ProduceLocalMean: 0.5, brokermetrics.ProduceRemoteMean: 1, brokermetrics.ProduceRequests: 100}}
		usual[id] = ptrOf(2.0)
		switch {
		case id == 5:
			r.vals[brokermetrics.ProduceLocalMean] = 30
			r.vals[brokermetrics.ProduceMean], r.mean5 = 3, ptrOf(3.0)
		case id <= 9: // eight brokers wait for their copies
			r.mean5, r.vals[brokermetrics.ProduceMean], r.vals[brokermetrics.ProduceRemoteMean] = ptrOf(40.0), 40, 38
		}
		reads[id] = r
	}
	topo.Topics = []source.Topic{{Name: "t", Partitions: part}}
	res := diag.Writes(writeInputOf(topo, reads, usual, false, config.Hosts{}))
	if res.Cause == nil || res.Cause.Broker == nil || *res.Cause.Broker != 5 || res.Cause.Step != diag.StepCopies || len(res.Cause.Waiting) != 8 {
		t.Fatalf("cause: %+v", res.Cause)
	}
	waiting := 0
	for _, b := range res.Brokers {
		if b.WaitsFor != nil && *b.WaitsFor == 5 {
			waiting++
		}
		if b.ID == 1 && (b.Led == nil || *b.Led != 1 || !slices.Equal(b.Followers, []diag.WriteFollower{{Broker: 5, Partitions: 1}, {Broker: 6, Partitions: 1}})) {
			t.Errorf("broker 1: led %v followers %+v", b.Led, b.Followers)
		}
	}
	if waiting != 8 {
		t.Errorf("%d brokers wait for 5", waiting)
	}
}
