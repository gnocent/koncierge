package clusters

import (
	"fmt"
	"koncierge/internal/collector"
	"math"
	"testing"
	"time"
)

type rateGrid struct {
	Rows []struct {
		Key        string     `json:"key"`
		Cells      []*float64 `json:"cells"`
		Now        *float64   `json:"now"`
		Estimated  []int      `json:"estimated"`
		Partial    []int      `json:"partial"`
		NowPartial bool       `json:"now_partial"`
	} `json:"rows"`
}

func (r *rig) rateGridOf(key string, from, to time.Time, cols int) rateGrid {
	r.t.Helper()
	var g rateGrid
	path := fmt.Sprintf("/api/v1/clusters/demo/grid?kind=broker_rate&key=%s&cols=%d&from=%d&to=%d", key, cols, from.UnixMilli(), to.UnixMilli())
	if status := r.get(path, &g); status != 200 || len(g.Rows) != 1 {
		r.t.Fatalf("grid %s: %d %+v", key, status, g)
	}
	return g
}

// An agent that goes silent in the middle of the window leaves a continuous curve: its columns are taken from the estimate and
// named, and the grid, the curve and the value of now say the same total.
func TestABrokerRateOfASilentAgentIsContinuousAndSaysWhichColumnsAreEstimated(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(30)
	r.sim.SetAgentSilent(1, true)
	r.runAgents(30)
	from, to := t0.Add(10*time.Minute), r.clk.Now()
	g := r.rateGridOf("1%7Cbytes_in", from, to, 10)
	row := g.Rows[0]
	for i, c := range row.Cells {
		if c == nil {
			t.Fatalf("column %d has no value: the curve is cut", i)
		}
	}
	if len(row.Estimated) == 0 || row.Estimated[0] != 4 || row.Estimated[len(row.Estimated)-1] != 9 {
		t.Errorf("the silent half is estimated, the first half is not: %v", row.Estimated)
	}
	// The same columns through the curve.
	var curve struct {
		Points    []CurvePoint `json:"points"`
		Estimated []int64      `json:"estimated"`
	}
	path := fmt.Sprintf("/api/v1/clusters/demo/curve?kind=broker_rate&key=1%%7Cbytes_in&from=%d&to=%d", from.UnixMilli(), to.UnixMilli())
	if status := r.get(path, &curve); status != 200 {
		t.Fatalf("curve: %d", status)
	}
	var sumGrid, sumCurve float64
	for _, c := range row.Cells {
		sumGrid += *c
	}
	for _, p := range curve.Points {
		sumCurve += p.V
	}
	if len(curve.Points) != len(row.Cells) || math.Abs(sumGrid-sumCurve) > 1e-6*math.Max(1, sumGrid) || len(curve.Estimated) != len(row.Estimated) {
		t.Errorf("grid %d columns %v, curve %d points %v, estimated %d and %d", len(row.Cells), sumGrid, len(curve.Points), sumCurve, len(row.Estimated), len(curve.Estimated))
	}
}

// The value of now of an agent that has been silent for three minutes is the estimate, not its last measure.
func TestTheNowOfASilentAgentIsTheEstimate(t *testing.T) {
	r := rigWith(t, agentsYAML)
	h := &handlers{s: r.server, reg: r.reg}
	r.runAgents(30)
	key := "1|bytes_in"
	before, err := h.rateValues(r.ctx, r.c, []string{key})
	if err != nil || before[key] <= 0 {
		t.Fatalf("with the agent: %v %v", before, err)
	}
	r.sim.SetAgentSilent(1, true)
	r.runAgents(3)
	got, err := h.rateValues(r.ctx, r.c, []string{key})
	if err != nil {
		t.Fatal(err)
	}
	muted, err := h.brokerRatesMuting(r.ctx, r.c, brokersAway{}, []string{key}, h.valueClock(r.c)-3*speedWindow, h.valueClock(r.c), 3, false, nil, map[string]bool{key: true})
	if err != nil {
		t.Fatal(err)
	}
	cells := muted[key].Cells
	var want *float64
	for _, c := range cells {
		if c != nil {
			want = c
		}
	}
	if want == nil || got[key] != *want || muted[key].Measured {
		t.Errorf("now is %v, the estimate says %v (agent read: %v)", got[key], want, muted[key].Measured)
	}
	if got[key] == before[key] {
		t.Errorf("now is still the last measure of the agent: %v", got[key])
	}
}

// Messages of unknown size leave the estimate a floor: its columns are partial, the value of now says so.
func TestABrokerRateWithMessagesOfUnknownSizeIsAFloor(t *testing.T) {
	r := newRig(t) // no agents: the estimate says everything
	r.run(2)
	r.clk.Advance(24 * time.Hour)
	now := r.clk.Now()
	from := now.Add(-time.Hour)
	r.seedSeries(collector.KindBrokerEst, "1|bytes_in", from, now, func(at time.Time) float64 { return at.Sub(from).Seconds() * 10 / collector.MetricScale })
	r.seedSeries(collector.KindBrokerEst, "1|unsized_in", from, now, func(at time.Time) float64 { return at.Sub(from).Seconds() / collector.MetricScale })
	row := r.rateGridOf("1%7Cbytes_in", now.Add(-30*time.Minute), now, 6).Rows[0]
	if len(row.Partial) == 0 || len(row.Estimated) == 0 {
		t.Fatalf("partial %v, estimated %v", row.Partial, row.Estimated)
	}
}
