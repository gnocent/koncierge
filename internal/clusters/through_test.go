package clusters

import (
	"strconv"
	"testing"
	"time"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/collector"
)

func (r *rig) through(query string) throughOut {
	r.t.Helper()
	var out throughOut
	path := "/api/v1/clusters/demo/through?" + query
	if status := r.get(path, &out); status != 200 {
		r.t.Fatalf("GET %s: status %d", path, status)
	}
	return out
}

func TestThroughRoute(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(30)
	out := r.through("scope=broker&name=1")
	f := out.Flow
	if out.Cols != 96 || len(f.Written) != 96 || len(f.Read) != 96 || len(f.Copied) != 96 || out.To-out.From != (24*time.Hour).Milliseconds() || f.Estimated || f.ReadUnknown != "" || out.Brokers != nil {
		t.Fatalf("answer: cols %d, %d %d %d, %+v", out.Cols, len(f.Written), len(f.Read), len(f.Copied), f)
	}
	if f.Written[0] != nil || f.Written[95] == nil || f.Read[95] == nil || f.Copied[95] == nil || f.Partial {
		t.Errorf("last column: %v %v %v, partial %v", f.Written[95], f.Read[95], f.Copied[95], f.Partial)
	}
	topo := r.c.coll.Latest().Topology
	rack := topo.Broker(1).Rack
	members := 0
	for _, b := range topo.Brokers {
		if b.Rack == rack {
			members++
		}
	}
	all := r.through("scope=rack&name=" + rack)
	if len(all.Brokers) != members || all.Flow.Written[95] == nil {
		t.Fatalf("rack %s: %d brokers, want %d", rack, len(all.Brokers), members)
	}
	total := 0.0
	for _, b := range all.Brokers {
		if b.Machine == "" || b.Leaders == 0 || b.Written[95] == nil || b.MuteSince != 0 {
			t.Fatalf("broker of the rack: %+v", b)
		}
		total += *b.Written[95]
	}
	if d := total - *all.Flow.Written[95]; d > total/100 || d < -total/100 {
		t.Errorf("sum %v, brokers %v", *all.Flow.Written[95], total)
	}
	if m := r.through("scope=machine&name=" + all.Brokers[0].Machine); len(m.Brokers) == 0 {
		t.Error("machine without brokers")
	}
	for query, want := range map[string]int{"scope=broker&name=99": 404, "scope=rack&name=nope": 404, "scope=cluster": 400, "scope=rack": 400,
		"scope=broker&name=1&cols=1001": 400, "scope=broker&name=1&from=2&to=1": 400} {
		if status := r.get("/api/v1/clusters/demo/through?"+query, nil); status != want {
			t.Errorf("%s: %d, want %d", query, status, want)
		}
	}
}

// A silent broker whose counters stay flat has no rate, never 0, and leaves the sum of its rack a minimum.
func TestThroughMuteBroker(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.clk.Advance(24 * time.Hour)
	if err := r.sim.Mute(1); err != nil {
		t.Fatal(err)
	}
	r.run(2)
	rack := r.c.coll.Latest().Topology.Broker(1).Rack
	since := time.UnixMilli(r.c.coll.Latest().Stale[1].Since)
	r.clk.Advance(3 * time.Hour)
	r.run(45) // eleven minutes: the speed of the others is measured after the hole, not over it
	from, now := since.Add(-time.Hour), r.clk.Now()
	// The counters of broker 1 stay flat once it is silent.
	for _, key := range []string{"1|bytes_in", "1|bytes_out"} {
		r.seedSeries(collector.KindBrokerEst, key, from.Add(-time.Hour), now, func(at time.Time) float64 {
			if at.After(since) {
				at = since
			}
			return at.Sub(from.Add(-time.Hour)).Seconds() * 1e5 / collector.MetricScale
		})
	}
	out := r.through("scope=rack&cols=8&name=" + rack + "&from=" + strconv.FormatInt(from.UnixMilli(), 10) + "&to=" + strconv.FormatInt(now.UnixMilli(), 10))
	mute := out.Brokers[0]
	if mute.ID != 1 || mute.MuteSince != since.UnixMilli() || mute.Written[0] == nil || mute.Written[5] != nil || mute.Read[5] != nil {
		t.Fatalf("mute broker: since %d, %v %v", mute.MuteSince, mute.Written[0], mute.Written[5])
	}
	if len(out.Brokers) < 2 || !out.Flow.Partial || out.Brokers[1].Written[7] == nil || out.Flow.Written[7] == nil {
		t.Errorf("sum: partial %v, %v", out.Flow.Partial, out.Flow.Written[7])
	}
	// No rack has a part while a broker of the cluster says nothing, and what the rack sends is a minimum.
	for _, row := range out.Racks.Rows {
		if row.Share[7] != nil {
			t.Errorf("share of rack %s: %v", row.Name, *row.Share[7])
		}
	}
	if x := out.Crossing; x == nil || x.Sent[7] == nil || !x.SentPartial {
		t.Errorf("crossing: %+v", x)
	}
}

// A lost broker has no value from its departure on; its rack, the others' sum, is whole.
func TestThroughLostBroker(t *testing.T) {
	r := newRig(t)
	r.run(40)
	from := r.clk.Now().Add(-5 * time.Minute)
	rack := r.c.coll.Latest().Topology.Broker(2).Rack
	if err := r.sim.BrokerDown(2); err != nil {
		t.Fatal(err)
	}
	r.run(120)
	out := r.through("scope=rack&cols=7&name=" + rack + "&from=" + strconv.FormatInt(from.UnixMilli(), 10) + "&to=" + strconv.FormatInt(r.clk.Now().UnixMilli(), 10))
	for _, b := range out.Brokers {
		if b.ID == 2 {
			if b.Written[6] != nil || b.Leaders != 0 {
				t.Errorf("lost broker: %v, %d leaders", b.Written[6], b.Leaders)
			}
			if len(out.Brokers) > 1 && (out.Flow.Partial || out.Flow.Written[6] == nil) {
				t.Errorf("rack: partial %v, %v", out.Flow.Partial, out.Flow.Written[6])
			}
			return
		}
	}
	t.Fatalf("broker 2 is not listed: %+v", out.Brokers)
}

// Partial speaks of what is written and read in the last column measured; what is copied has a mark of its own.
func TestThroughPartial(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.clk.Advance(24 * time.Hour)
	now := r.clk.Now()
	from := now.Add(-6 * time.Hour)
	for _, name := range []string{"bytes_in", "bytes_out", "bytes_replicated", "unsized_replicated"} {
		r.seedSeries(collector.KindBrokerEst, "1|"+name, from, now, func(at time.Time) float64 { return at.Sub(from).Seconds() * 10 / collector.MetricScale })
	}
	r.seedSeries(collector.KindBrokerEst, "1|unsized_in", from, now, func(at time.Time) float64 { return at.Sub(from).Seconds() / collector.MetricScale })
	query := "scope=broker&name=1&cols=12&from=" + strconv.FormatInt(from.UnixMilli(), 10) + "&to=" + strconv.FormatInt(now.UnixMilli(), 10)
	if f := r.through(query).Flow; !f.Partial || !f.CopiedPartial {
		t.Errorf("estimated: partial %v, copied %v", f.Partial, f.CopiedPartial)
	}
	r.c.Cfg.Retention.Coarse = time.Second // the metrics are read in the slices of 5 minutes that were seeded
	for _, m := range []brokermetrics.Metric{brokermetrics.BytesIn, brokermetrics.BytesOut} {
		r.seedSeries(collector.KindBrokerMetric, collector.BrokerSeriesKey(1, m), from, now, func(time.Time) float64 { return 10 })
	}
	r.reg.orgMemo.entries = nil // the answer kept for a minute
	if f := r.through(query).Flow; f.Partial || !f.CopiedPartial {
		t.Errorf("measured: partial %v, copied %v", f.Partial, f.CopiedPartial)
	}
}
