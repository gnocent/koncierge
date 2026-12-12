package clusters

import (
	"fmt"
	"net/url"
	"testing"
)

func TestSpreadOfAColumnNeedsThreeMeasures(t *testing.T) {
	// the window 0..960 s in 96 columns of 10 s: three measures in the first, two in the second
	vals := []CurvePoint{{1, 5}, {3, 1}, {5, 9}, {11, 4}, {13, 4}}
	got := spreadOf(vals, 0, 960, 96, 1)
	if len(got) != 1 || got[0] != (SpreadCol{0, 1, 5, 9}) {
		t.Fatalf("%+v", got)
	}
	// four measures: the median is the mean of the two in the middle; the scale applies
	got = spreadOf([]CurvePoint{{0, 2000}, {1, 4000}, {2, 6000}, {3, 10000}}, 0, 960, 96, 1000)
	if len(got) != 1 || got[0] != (SpreadCol{0, 2, 5, 10}) {
		t.Fatalf("%+v", got)
	}
	if spreadOf(vals, 10, 10, 96, 1) != nil {
		t.Error("an empty window has no band")
	}
}

func TestTheSpreadOfACurveIsAskedForAndRefusedElsewhere(t *testing.T) {
	r := rigWith(t, agentsYAML)
	r.runAgents(60)
	to := r.clk.Now().UnixMilli()
	type body struct {
		Points []struct{ T int64 }
		Spread []SpreadCol
	}
	q := url.Values{"kind": {"broker_metric"}, "key": {"1|network_idle"}, "from": {fmt.Sprint(to - 6*3_600_000)}, "to": {fmt.Sprint(to)}}
	var plain, with body
	if status := r.get("/api/v1/clusters/demo/curve?"+q.Encode(), &plain); status != 200 || plain.Spread != nil {
		t.Fatalf("without spread: %d %+v", status, plain.Spread)
	}
	q.Set("spread", "1")
	if status := r.get("/api/v1/clusters/demo/curve?"+q.Encode(), &with); status != 200 {
		t.Fatalf("spread: %d", status)
	}
	if len(with.Points) != len(plain.Points) {
		t.Errorf("the points change with spread: %d, %d", len(with.Points), len(plain.Points))
	}
	if len(with.Spread) == 0 || len(with.Spread) > 96 {
		t.Fatalf("%d columns", len(with.Spread))
	}
	for _, c := range with.Spread {
		if c.Lo > c.Mid || c.Mid > c.Hi || c.Lo < 0.9 || c.Hi > 1 {
			t.Errorf("%+v", c)
		}
	}
	// refused outside the metrics of the brokers and of the hosts
	for _, kind := range []string{"topic_bytes", "broker_disk"} {
		q := url.Values{"kind": {kind}, "key": {"1"}, "spread": {"1"}}
		var e struct{ Error struct{ Message string } }
		if status, _ := httpGetJSON(r, "/api/v1/clusters/demo/curve?"+q.Encode(), &e); status != 400 {
			t.Errorf("%s: %d", kind, status)
		}
	}
}
