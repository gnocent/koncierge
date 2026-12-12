package diag

import "testing"

// The objects of the problems of the lag carry the slope, the net speed, the time to empty and since when, as the catch-up of the
// group says them; the corridor of retention_risk (Overrun, Next) is untouched.
func TestTheProblemsOfTheLagCarryTheSlope(t *testing.T) {
	c, _, kn := small(t)
	const hour = int64(3_600_000)
	lags := []GroupLag{
		// It rises: 30 of the 100 produced into clickstream.
		{Group: "clickstream-agg", Topic: "clickstream", Lag: 6000, Rate: 30, Growing: true, Since: 1000},
		// Stopped with a production.
		{Group: "analytics", Topic: "orders", Lag: 1998},
		// Behind the retention by 5 hours: it reads 150 of the 100 produced, it empties in 5 h (900000 / 50 s is 5 h).
		{Group: "payments-svc", Topic: "payments", Lag: 900_000, Rate: 150, Retention: 6 * hour, Behind: &Behind{Lo: 5*hour + hour/2, Hi: 5*hour + hour/2}},
	}
	in := Input{Topology: read(t, c), Known: kn, Lags: lags, Rates: map[string]float64{"clickstream": 100, "orders": 40, "payments": 100}}
	in.Topology.Group("analytics").Members = nil
	issues := Issues(in)
	item := func(kind, name string) Item {
		t.Helper()
		iss := byKind(issues, kind)
		if iss == nil {
			t.Fatalf("no %s in %+v", kind, issues)
		}
		for _, it := range iss.Items {
			if it.Name == name {
				return it
			}
		}
		t.Fatalf("%s: no %s in %+v", kind, name, iss.Items)
		return Item{}
	}
	g := item(KindGrowingLag, "clickstream-agg")
	if g.Trend != TrendRising || g.NetPct == nil || *g.NetPct != 70 || g.Since != 1000 || g.DrainMs != 0 {
		t.Errorf("growing_lag: %+v", g)
	}
	s := item(KindStoppedWithLag, "analytics")
	if s.Trend != TrendRising || s.NetPct == nil || *s.NetPct != 100 {
		t.Errorf("stopped_with_lag: %+v", s)
	}
	r := item(KindRetentionRisk, "payments-svc")
	if r.Trend != TrendFalling || r.DrainMs != 18_000_000 || r.NetPct == nil || *r.NetPct != -50 || r.Next != nil || r.Overrun != 0 {
		t.Errorf("retention_risk: %+v", r)
	}
}
