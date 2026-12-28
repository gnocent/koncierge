package clusters

import (
	"strconv"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
)

func (r *rig) neighbours(broker int, query string) brokerNeighboursOut {
	r.t.Helper()
	var out brokerNeighboursOut
	path := "/api/v1/clusters/demo/brokers/" + strconv.Itoa(broker) + "/neighbours" + query
	if status := r.get(path, &out); status != 200 {
		r.t.Fatalf("GET %s: status %d", path, status)
	}
	return out
}

func TestBrokerNeighboursRoute(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(30)
	out := r.neighbours(1, "")
	if out.Cols != 96 || len(out.Written) != 96 || len(out.WrittenBy) == 0 || out.To-out.From != (24*time.Hour).Milliseconds() || !out.Estimated {
		t.Fatalf("answer: cols %d, written %d, by %d, estimated %v", out.Cols, len(out.Written), len(out.WrittenBy), out.Estimated)
	}
	last := out.Written[95]
	if last.Own == nil || last.ClusterMedian == nil || last.ClusterSum == nil || last.Rack == nil || *last.ClusterSum < *last.Own {
		t.Errorf("last column: %+v", last)
	}
	if out.Written[0].Own != nil {
		t.Errorf("a day ago nothing was read: %v", *out.Written[0].Own)
	}
	if v := out.WrittenBy[0].Values[95]; out.WrittenBy[0].ID != 1 || v == nil || *v != *last.Own {
		t.Errorf("written_by of broker 1: %v, own %v", v, *last.Own)
	}
	if err := r.sim.BrokerDown(2); err != nil {
		t.Fatal(err)
	}
	r.runAgents(3)
	if by := r.neighbours(1, "?cols=10").WrittenBy[1]; by.ID != 2 || by.Values != nil {
		t.Errorf("a lost broker: %+v", by)
	}
	for path, want := range map[string]int{"99/neighbours": 404, "x/neighbours": 404, "1/neighbours?cols=1001": 400, "1/neighbours?from=2&to=1": 400} {
		if status := r.get("/api/v1/clusters/demo/brokers/"+path, nil); status != want {
			t.Errorf("%s: %d, want %d", path, status, want)
		}
	}
}

// A broker that writes ten times what the others write is dated from the column where it began.
func TestBrokerNeighboursDatesTheUnevenness(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.clk.Advance(24 * time.Hour)
	now := r.clk.Now()
	from, begins := now.Add(-6*time.Hour), now.Add(-3*time.Hour)
	ids := r.c.coll.Latest().Topology.Brokers
	for _, b := range ids {
		b := b
		r.seedSeries(collector.KindBrokerEst, strconv.Itoa(int(b.ID))+"|bytes_in", from.Add(-time.Hour), now, func(at time.Time) float64 {
			// seedSeries scales by MetricScale: a counter of 100 kB/s, ten times that for broker 1 after `begins`.
			total := at.Sub(from.Add(-time.Hour)).Seconds() * 1e5
			if b.ID == 1 && at.After(begins) {
				total += at.Sub(begins).Seconds() * 9e5
			}
			return total / collector.MetricScale
		})
	}
	out := r.neighbours(1, "?from="+strconv.FormatInt(from.UnixMilli(), 10)+"&to="+strconv.FormatInt(now.UnixMilli(), 10)+"&cols=12")
	if d := out.UnevenSince - begins.UnixMilli(); d < -1800_000 || d > 1800_000 || out.UnevenBefore {
		t.Errorf("uneven since %d, began %d, before %v", out.UnevenSince, begins.UnixMilli(), out.UnevenBefore)
	}
	if c := out.Written[1]; c.Own == nil || *c.Own != 1e5 || c.ClusterMedian == nil || *c.ClusterMedian != 1e5 || out.Scope == diag.ScopeRack && c.Rack == nil {
		t.Errorf("column 1: %+v", c)
	}
}

// A flat byte counter while messages of unknown size are counted is not measured, as /grid says it: never 0.
func TestBrokerNeighboursLeavesUnsizedMessagesUnmeasured(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.clk.Advance(24 * time.Hour)
	now := r.clk.Now()
	from := now.Add(-6 * time.Hour)
	rising := func(at time.Time) float64 { return at.Sub(from).Seconds() * 10 / collector.MetricScale }
	r.seedSeries(collector.KindBrokerEst, "1|bytes_in", from, now, func(time.Time) float64 { return 1 })
	r.seedSeries(collector.KindBrokerEst, "1|unsized_in", from, now, rising)
	out := r.neighbours(1, "?from="+strconv.FormatInt(from.UnixMilli(), 10)+"&to="+strconv.FormatInt(now.UnixMilli(), 10)+"&cols=12")
	if v := out.Written[6].Own; v != nil {
		t.Errorf("unsized messages read as %v bytes per second", *v)
	}
}

// The estimate of a broker that was out of the cluster stays flat: its columns are a hole, not a rate of 0.
func TestBrokerNeighboursSkipsTheTimeABrokerWasAway(t *testing.T) {
	r := newRig(t)
	r.run(40)
	from := r.clk.Now().Add(-5 * time.Minute)
	if err := r.sim.BrokerDown(2); err != nil {
		t.Fatal(err)
	}
	down := r.clk.Now()
	r.run(240)
	up := r.clk.Now()
	if err := r.sim.BrokerUp(2); err != nil {
		t.Fatal(err)
	}
	r.run(80)
	now := r.clk.Now()
	out := r.neighbours(1, "?from="+strconv.FormatInt(from.UnixMilli(), 10)+"&to="+strconv.FormatInt(now.UnixMilli(), 10)+"&cols=17")
	if out.WrittenBy[1].ID != 2 || out.WrittenBy[1].Values == nil {
		t.Fatalf("broker 2: %+v", out.WrittenBy[1])
	}
	seen := 0
	for i, col := range out.Written {
		at := time.UnixMilli(out.From + (out.To-out.From)*int64(i)/int64(out.Cols))
		if at.Before(down.Add(5*time.Minute)) || at.After(up.Add(-10*time.Minute)) {
			continue
		}
		seen++
		if v := out.WrittenBy[1].Values[i]; v != nil || col.ClusterMissing != 0 {
			t.Errorf("column %d: broker 2 %v, missing %d", i, v, col.ClusterMissing)
		}
	}
	if seen == 0 {
		t.Fatal("no column inside the stop")
	}
}
