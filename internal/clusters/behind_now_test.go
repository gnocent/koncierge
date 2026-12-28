package clusters

import (
	"fmt"
	"testing"
	"time"

	"koncierge/internal/sim"
)

// Live, "now" of a delay is its last measure: a consumer group that caught up is not late any more, though its
// slice of 5 minutes keeps the highest, which is what its curve and a past date say.
func TestPairBehindNowIsTheLastMeasure(t *testing.T) {
	r := simRig(t, sim.Spec{Seed: 1,
		Topics: []sim.TopicSpec{{Name: "orders", Partitions: 1, RF: 3, RateMsgsPerSec: 20}},
		Groups: []sim.GroupSpec{{Name: "g", Topics: []string{"orders"}, Behaviour: sim.CaughtUp}}})
	r.run(20)
	if err := r.sim.SetGroupBehaviour("g", sim.Stopped); err != nil {
		t.Fatal(err)
	}
	r.run(16)
	if err := r.sim.SetGroupBehaviour("g", sim.CaughtUp); err != nil {
		t.Fatal(err)
	}
	r.run(2)
	h := &handlers{s: r.server, reg: r.reg}
	to := r.clk.Now()
	for _, c := range []struct{ kind, measure, key string }{{"group_behind", "group_delay", "g"}, {"group_pair_behind", "group_topic_delay", "g|orders"}} {
		var g gridOut
		path := fmt.Sprintf("/api/v1/clusters/demo/grid?kind=%s&key=%s&cols=1&from=%d&to=%d", c.kind, "g", to.Add(-10*time.Minute).UnixMilli(), to.UnixMilli())
		if c.key != "g" {
			path = fmt.Sprintf("/api/v1/clusters/demo/grid?kind=%s&key=%s&cols=1&from=%d&to=%d", c.kind, "g%7Corders", to.Add(-10*time.Minute).UnixMilli(), to.UnixMilli())
		}
		if status := r.get(path, &g); status != 200 || len(g.Rows) != 1 {
			t.Fatalf("%s: %d %+v", c.kind, status, g)
		}
		row := g.Rows[0]
		if row.Cells[0] == nil || *row.Cells[0] < 180 {
			t.Errorf("%s: the column keeps the highest, not %v", c.kind, deref(row.Cells[0]))
		}
		if row.Now == nil || *row.Now > 5 {
			t.Errorf("%s: now is a few seconds at most, not %v", c.kind, deref(row.Now))
		}
		got, err := h.latestOf(r.ctx, r.c, measureOf(t, c.measure), []string{c.key})
		if err != nil {
			t.Fatal(err)
		}
		if v, ok := got[c.key]; !ok || v > 5 {
			t.Errorf("%s: the current value is a few seconds at most, not %v (%v)", c.measure, v, ok)
		}
	}
	// Once the slice is over, a date in it still says its highest.
	r.run(20)
	var past gridOut
	at := t0.Add(10 * time.Minute)
	r.get(fmt.Sprintf("/api/v1/clusters/demo/grid?kind=group_pair_behind&key=g%%7Corders&cols=1&from=%d&at=%d", at.Add(-10*time.Minute).UnixMilli(), at.UnixMilli()), &past)
	if len(past.Rows) != 1 || past.Rows[0].Now == nil || *past.Rows[0].Now < 180 {
		t.Errorf("at a date, the highest of its slice: %v", past.Rows)
	}
}
