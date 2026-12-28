package clusters

import (
	"fmt"
	"math"
	"net/http/httptest"
	"testing"
	"time"

	"koncierge/internal/brokermetrics"
	"koncierge/internal/sim"
)

func (r *rig) traffic(at int64) map[int32]brokerTraffic {
	r.t.Helper()
	h := &handlers{reg: r.reg}
	url := "/"
	if at != 0 {
		url = fmt.Sprintf("/?at=%d", at)
	}
	v, ok := h.resolve(httptest.NewRecorder(), httptest.NewRequest("GET", url, nil), r.c)
	if !ok {
		r.t.Fatal("no view")
	}
	out, err := h.trafficOf(r.ctx, r.c, v)
	if err != nil {
		r.t.Fatal(err)
	}
	return out
}

// agentValue is what the agent of a broker said at its last reading.
func (r *rig) agentValue(broker string, m brokermetrics.Metric) float64 {
	r.t.Helper()
	for _, a := range r.c.coll.Agents().Brokers {
		if a.Name == broker {
			return a.Values[m]
		}
	}
	r.t.Fatalf("no agent %s", broker)
	return 0
}

func TestTrafficOf(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(30)
	got := r.traffic(0)

	// The agent while it answers.
	one := got[1]
	if one.In == nil || one.In.Estimated || one.In.Value != r.agentValue("1", brokermetrics.BytesIn) || one.Out == nil || one.Out.Estimated {
		t.Errorf("broker 1: %+v %+v", one.In, one.Out)
	}
	// What is copied is always an estimate.
	if one.CopiedIn == nil || !one.CopiedIn.Estimated || one.CopiedIn.Value <= 0 {
		t.Errorf("broker 1 copies: %+v", one.CopiedIn)
	}
	// Broker 3 has an agent that never answers: the estimate.
	if three := got[3]; three.In == nil || !three.In.Estimated || three.In.Value <= 0 || three.Out == nil || !three.Out.Estimated {
		t.Errorf("broker 3: %+v %+v", three.In, three.Out)
	}
	// An agent that falls silent keeps its old values, which are not taken.
	r.sim.SetAgentSilent(1, true)
	r.runAgents(2)
	old := r.agentValue("1", brokermetrics.BytesIn)
	if in := r.traffic(0)[1].In; old <= 0 || in == nil || !in.Estimated || in.Value == old {
		t.Errorf("silent agent: %+v, last read %v", in, old)
	}
}

// Without an agent nothing is said of what is given out where the consumers may read another copy than the leader's.
func TestTrafficOfReadingFromTheClosest(t *testing.T) {
	r := newRig(t)
	// Set before the first reading of the offsets: a configuration once read as aware is what is kept.
	r.c.coll.CollectTopology(r.ctx)
	for _, b := range r.c.coll.Latest().Topology.Brokers {
		if err := r.sim.SetBrokerConfig(b.ID, "replica.selector.class", "org.apache.kafka.common.replica.RackAwareReplicaSelector"); err != nil {
			t.Fatal(err)
		}
	}
	r.run(4 * 30)
	got := r.traffic(0)
	if len(got) == 0 {
		t.Fatal("no broker")
	}
	for id, b := range got {
		if b.In == nil || !b.In.Estimated || b.Out != nil {
			t.Errorf("broker %d: %+v %+v", id, b.In, b.Out)
		}
	}
}

// At a date, the same figures as the column "now" of /grid.
func TestTrafficOfAtADate(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(90)
	at := t0.Add(60 * time.Minute).UnixMilli()
	got := r.traffic(at)
	now := func(kind, key string) *float64 {
		var out struct {
			Rows []GridRow `json:"rows"`
		}
		url := fmt.Sprintf("/api/v1/clusters/demo/grid?kind=%s&key=%s&cols=4&at=%d&from=%d&to=%d", kind, key, at, at-3600_000, at)
		if status := r.get(url, &out); status != 200 || len(out.Rows) != 1 {
			t.Fatalf("%s: status %d", url, status)
		}
		return out.Rows[0].Now
	}
	// The estimate is read as broker_rate says it: the last column of the quarter of an hour that has a value.
	lastColumn := func(key string) *float64 {
		var out struct {
			Rows []GridRow `json:"rows"`
		}
		url := fmt.Sprintf("/api/v1/clusters/demo/grid?kind=broker_rate&key=%s&cols=3&at=%d&from=%d&to=%d", key, at, at-900_000, at)
		if status := r.get(url, &out); status != 200 || len(out.Rows) != 1 {
			t.Fatalf("%s: status %d", url, status)
		}
		cells := out.Rows[0].Cells
		for i := len(cells) - 1; i >= 0; i-- {
			if cells[i] != nil {
				return cells[i]
			}
		}
		return nil
	}
	for _, tc := range []struct {
		name      string
		got       *byteRate
		kind, key string
		estimated bool
	}{
		{"agent", got[1].In, "broker_metric", "1%7Cbytes_in", false},
		{"estimate", got[3].In, "broker_est", "3%7Cbytes_in", true},
		{"copied", got[1].CopiedIn, "broker_est", "1%7Cbytes_replicated", true},
	} {
		var want *float64
		if tc.estimated {
			want = lastColumn(tc.key)
		} else {
			want = now(tc.kind, tc.key)
		}
		if want == nil || tc.got == nil || tc.got.Estimated != tc.estimated || math.Abs(tc.got.Value-*want) > 1e-6 {
			t.Errorf("%s: %+v, grid %v", tc.name, tc.got, deref(want))
		}
	}
}

// A broker whose messages have no known size (a compacted topic) has no byte rate, not 0 B/s; one that mixes them with
// sized topics says that its rate is partial.
func TestTrafficOfMessagesWithoutSize(t *testing.T) {
	r := newRig(t)
	r.c.coll.CollectTopology(r.ctx)
	for _, tp := range r.c.coll.Latest().Topology.Topics {
		if err := r.sim.DeleteTopic(tp.Name); err != nil {
			t.Fatal(err)
		}
	}
	for _, ts := range []sim.TopicSpec{
		{Name: "state", Compact: true, RateMsgsPerSec: 100, Assignment: [][]int32{{1, 2, 3}}},
		{Name: "events", RateMsgsPerSec: 100, Assignment: [][]int32{{2, 1, 3}}},
	} {
		if err := r.sim.CreateTopic(ts); err != nil {
			t.Fatal(err)
		}
	}
	r.run(4 * 30)
	got := r.traffic(0)
	if got[1].In != nil {
		t.Errorf("broker 1 takes in: %+v, want not measured", got[1].In)
	}
	if in := got[2].In; in == nil || in.Value <= 0 || in.Partial {
		t.Errorf("broker 2 takes in: %+v, want whole", in)
	}
	if got[2].CopiedIn != nil {
		t.Errorf("broker 2 copies: %+v, want not measured", got[2].CopiedIn)
	}
	if c := got[3].CopiedIn; c == nil || !c.Partial {
		t.Errorf("broker 3 copies: %+v, want partial", c)
	}
	to := r.clk.Now().UnixMilli()
	var grid struct {
		Rows []GridRow `json:"rows"`
	}
	r.get(fmt.Sprintf("/api/v1/clusters/demo/grid?kind=broker_est&key=1%%7Cbytes_in&key=3%%7Cbytes_replicated&cols=4&from=%d&to=%d", to-1200_000, to), &grid)
	if len(grid.Rows) != 2 {
		t.Fatalf("grid: %+v", grid.Rows)
	}
	for i, c := range grid.Rows[0].Cells {
		if c != nil {
			t.Errorf("grid of broker 1, column %d: %v, want none", i, *c)
		}
	}
	if grid.Rows[0].Now != nil || len(grid.Rows[1].Partial) == 0 || !grid.Rows[1].NowPartial {
		t.Errorf("grid: now %v; partial %v %v", deref(grid.Rows[0].Now), grid.Rows[1].Partial, grid.Rows[1].NowPartial)
	}
	for key, partial := range map[string]bool{"1%7Cbytes_in": false, "3%7Cbytes_replicated": true} {
		var curve struct {
			Points  []CurvePoint `json:"points"`
			Partial []int64      `json:"partial"`
		}
		r.get(fmt.Sprintf("/api/v1/clusters/demo/curve?kind=broker_est&key=%s&from=%d&to=%d", key, to-1200_000, to), &curve)
		if partial != (len(curve.Points) > 0) || partial && (len(curve.Partial) == 0 || curve.Partial[len(curve.Partial)-1] != curve.Points[len(curve.Points)-1].T) {
			t.Errorf("curve %s: %+v", key, curve.Points)
		}
	}
}
