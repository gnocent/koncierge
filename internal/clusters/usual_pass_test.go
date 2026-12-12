package clusters

import (
	"context"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"koncierge/internal/collector"
)

// The pass that reads the usual values of the topics and the groups: one reading of 7 days of the series
// of 5 minutes, kept for half an hour. The zone of the server is UTC+2 here: 12:00 UTC is 14 h.

var usualTestZone = time.FixedZone("test", 2*3600)

// seedRate writes the total of a counter as one that rises at rate(t) per second in the slot at t.
func (r *rig) seedRate(kind, key string, from, to time.Time, rate func(t time.Time) float64) {
	r.t.Helper()
	totals := map[int64]int64{}
	var total int64 = 10_000
	for t := from; !t.After(to); t = t.Add(5 * time.Minute) {
		total += int64(rate(t) * 300)
		totals[t.Unix()] = total
	}
	r.seedRaw(kind, key, from, to, func(t time.Time) (int64, bool) { return totals[t.Unix()], true })
}

// usualRig is a cluster with 12 days of history before t0 (12:00 UTC, 14 h in the zone of the test):
//   - orders: 10 + the hour produced per second, 500 today; fresh: 7 for 3 days and a few hours only;
//   - billing reads orders at 20 and payments at 5 per second, with 4 hours at 200 on orders;
//     its lag is 1000 + 10 times the hour, 5000 today.
//
// The last hour of a pass at t0 has its slots from 12:55 to 13:50 in the zone of the test: one of the hour 12, eleven of
// the hour 13. So the usual of orders is usualOrders, the lag of billing usualBillingLag.
const (
	usualOrders     = (22 + 11*23) / 12.0
	usualBillingLag = (1120 + 11*1130) / 12.0
)

// usualClose compares a figure that a pass kept in a float32.
func usualClose(a, b float64) bool { return math.Abs(a-b) < 1e-3 }

func usualRig(t *testing.T) *rig {
	t.Helper()
	r := newRig(t)
	r.c.usualZone = usualTestZone
	from, to := t0.AddDate(0, 0, -12), t0
	hourly := func(t time.Time) float64 { return float64(t.In(usualTestZone).Hour()) }
	today := func(t time.Time) bool { return !t.Before(time.Date(2026, 10, 26, 0, 0, 0, 0, time.UTC)) }
	r.seedRate(collector.KindTopicEnd, "orders", from, to, func(t time.Time) float64 {
		if today(t) {
			return 500
		}
		return 10 + hourly(t)
	})
	r.seedRate(collector.KindTopicEnd, "fresh", t0.AddDate(0, 0, -3).Add(-2*time.Hour), to, func(time.Time) float64 { return 7 })
	r.seedRate(collector.KindGroupCommit, "billing|orders", from, to, func(t time.Time) float64 {
		if d := t.AddDate(0, 0, 0); d.Day() == 22 && d.In(usualTestZone).Hour() >= 3 && d.In(usualTestZone).Hour() < 7 {
			return 200
		}
		return 20
	})
	r.seedRate(collector.KindGroupCommit, "billing|payments", from, to, func(time.Time) float64 { return 5 })
	r.seedRaw(collector.KindGroupTotal, "billing", from, to, func(t time.Time) (int64, bool) {
		if today(t) {
			return 5000, true
		}
		return 1000 + 10*int64(hourly(t)), true
	})
	return r
}

func TestUsualPassReadsTheTopicsTheGroupsAndTheirLastHour(t *testing.T) {
	r := usualRig(t)
	p, err := r.c.readUsual(context.Background(), t0)
	if err != nil {
		t.Fatal(err)
	}
	// The topic: the usual of the last hour is 22.9, the last hour reads 500.
	o := p.topic("orders").Rate
	if o == nil || o.Value == nil || !usualClose(*o.Value, usualOrders) || o.Now == nil || !usualNear(*o.Now, 500) || o.Days != 7 {
		t.Fatalf("orders = %s, want the usual of the last hour over 7 days and 500 now", usualJSON(o))
	}
	// A topic of 3 days: no reference, and how many days there are.
	f := p.topic("fresh").Rate
	if f == nil || f.Value != nil || f.Days != 3 || f.Now == nil || !usualNear(*f.Now, 7) {
		t.Fatalf("fresh = %s, want no value, 3 days, 7 now", usualJSON(f))
	}
	if p.topic("unknown") != nil {
		t.Fatal("a topic without series has no usual")
	}
	// The group: it reads 25 (20 + 5), the lag is 1129 and 5000 now.
	g := p.group("billing")
	if g == nil || g.Read == nil || g.Read.Value == nil || !usualNear(*g.Read.Value, 25) || g.Read.Now == nil || !usualNear(*g.Read.Now, 25) {
		t.Fatalf("billing read = %+v, want 25 and 25 now", g)
	}
	if g.Lag == nil || g.Lag.Value == nil || !usualClose(*g.Lag.Value, usualBillingLag) || g.Lag.Now == nil || !usualNear(*g.Lag.Now, 5000) {
		t.Fatalf("billing lag = %+v, want the usual of the last hour and 5000 now", g.Lag)
	}
	// The p95 of the reading speed ignores the 4 hours at 200 of one day: 25.
	if g.ReadP95 == nil || g.ReadP95.Value == nil || !usualNear(*g.ReadP95.Value, 25) || g.ReadP95.Days != 7 {
		t.Fatalf("billing p95 = %+v, want 25 over 7 days", g.ReadP95)
	}
	if p.group("payments") != nil {
		t.Fatal("a group that is not there has no usual")
	}
}

func TestUsualPassIsReadInTheBackgroundAndKeptHalfAnHour(t *testing.T) {
	r := usualRig(t)
	c := r.c
	if p := c.usualPassNow(); p != nil {
		t.Fatal("the first call answers without a pass: it starts one")
	}
	c.bgWG.Wait()
	p := c.usualPassNow()
	if p == nil || p.topic("orders") == nil {
		t.Fatal("the pass is there once it is read")
	}
	// Within half an hour the memo is given as it is, nothing is read again.
	r.clk.Advance(29 * time.Minute)
	if q := c.usualPassNow(); q != p {
		t.Fatal("the memo is kept for half an hour")
	}
	c.bgWG.Wait()
	if c.usual.reads != 1 {
		t.Fatalf("%d passes in half an hour, want 1", c.usual.reads)
	}
	// Past it the old pass is still given while a new one is read.
	r.clk.Advance(2 * time.Minute)
	if q := c.usualPassNow(); q != p {
		t.Fatal("the old pass is given while the new one is read")
	}
	c.bgWG.Wait()
	if q := c.usualPassNow(); q == p || c.usual.reads != 2 {
		t.Fatalf("the new pass is there (%d passes)", c.usual.reads)
	}
}

func TestUsualPassOfAClusterWithoutSeriesIsEmptyNotAnError(t *testing.T) {
	r := newRig(t)
	r.c.usualZone = usualTestZone
	p, err := r.c.readUsual(context.Background(), t0)
	if err != nil || p.topic("orders") != nil || p.group("billing") != nil {
		t.Fatalf("pass %v, err %v", p, err)
	}
}

func TestUsualPassFollowsTheWallClockOfTheZoneAcrossAChangeOfTheClocks(t *testing.T) {
	r := newRig(t)
	paris := usualParis(t)
	r.c.usualZone = paris
	// 100 msg/s from 8 h to 10 h Paris time every day, 10 otherwise. The clocks went forward on the 29th of March
	// 2026: the days before the 30th have that pulse one hour later in UTC.
	pulse := func(t time.Time) float64 {
		if h := t.In(paris).Hour(); h >= 8 && h < 10 {
			return 100
		}
		return 10
	}
	r.seedRate(collector.KindTopicEnd, "pulse", time.Date(2026, 3, 10, 0, 0, 0, 0, paris), time.Date(2026, 3, 30, 12, 0, 0, 0, paris), pulse)
	at := time.Date(2026, 3, 30, 9, 50, 0, 0, paris)
	p, err := r.c.readUsual(context.Background(), at)
	if err != nil {
		t.Fatal(err)
	}
	// The last hour is from 8:45 to 9:40 Paris time: the days of the winter time are read at the same time of the
	// wall clock, not 24 hours of UTC before.
	if o := p.topic("pulse").Rate; o == nil || o.Value == nil || !usualNear(*o.Value, 100) || o.Now == nil || !usualNear(*o.Now, 100) || o.Days != 7 {
		t.Fatalf("pulse = %s, want 100 for the usual and the last hour", usualJSON(o))
	}
}

func TestUsualBandRouteGivesTheMedianOfEachHourOfTheWindow(t *testing.T) {
	r := usualRig(t)
	get := func(q string) (int, []byte) {
		return r.rawGet("/api/v1/clusters/demo/usual-band?" + q)
	}
	type band struct {
		Speed  bool         `json:"speed"`
		Points []CurvePoint `json:"points"`
	}
	from, to := t0.Add(-24*time.Hour), t0
	code, body := get("kind=topic_end&key=orders&from=" + strconv.FormatInt(from.UnixMilli(), 10) + "&to=" + strconv.FormatInt(to.UnixMilli(), 10))
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	var b band
	if err := json.Unmarshal(body, &b); err != nil {
		t.Fatal(err)
	}
	// 24 hours, the first at 12:00 UTC the day before (14 h in the zone of the series, 24 messages a second).
	if !b.Speed || len(b.Points) != 24 || b.Points[0].T != from.Unix() || !usualNear(b.Points[0].V, 24) || b.Points[23].T != to.Unix()-3600 || !usualNear(b.Points[23].V, 23) {
		t.Fatalf("band = %+v", b)
	}
	// A gauge is not a speed.
	code, body = get("kind=group_total&key=billing&from=" + strconv.FormatInt(from.UnixMilli(), 10) + "&to=" + strconv.FormatInt(to.UnixMilli(), 10))
	var g band
	if err := json.Unmarshal(body, &g); err != nil || code != 200 || g.Speed || len(g.Points) != 24 || !usualNear(g.Points[0].V, 1140) {
		t.Fatalf("group_total: %d %s", code, body)
	}
	// A series under 7 days old has no known hour: no point, and no error.
	code, body = get("kind=topic_end&key=fresh&from=" + strconv.FormatInt(from.UnixMilli(), 10) + "&to=" + strconv.FormatInt(to.UnixMilli(), 10))
	if code != 200 || strings.Contains(string(body), `"t"`) {
		t.Fatalf("fresh: %d %s", code, body)
	}
	for _, q := range []string{"kind=topic_bytes&key=orders", "kind=topic_end", "key=orders", "kind=topic_end&key=orders&from=0&to=" + strconv.FormatInt(to.UnixMilli(), 10)} {
		if code, body := get(q); code != 400 {
			t.Errorf("%s: %d %s, want 400", q, code, body)
		}
	}
	if code, _ := r.rawGet("/api/v1/clusters/nope/usual-band?kind=topic_end&key=orders"); code != 404 {
		t.Errorf("unknown cluster: %d, want 404", code)
	}
}

func TestUsualPassStartsWithTheFirstWarming(t *testing.T) {
	r := usualRig(t)
	r.run(3)
	snap := r.c.coll.Latest()
	r.c.warm(context.Background(), &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap})
	r.c.bgWG.Wait()
	if r.c.usual.pass == nil {
		t.Fatal("the first warming starts the pass")
	}
}

// usualRamp is a strong morning ramp that repeats every local day: 10 msg/s until 06:00, 1,010 at 09:00, and the
// slope of a third of the level every hour in between.
func usualRamp(t time.Time) float64 {
	l := t.In(usualTestZone)
	m := float64(l.Hour()*60 + l.Minute())
	return 10 + 1000*min(max((m-360)/180, 0), 1)
}

func TestUsualPassOfARampThatRepeatsEveryDayHasNoGapAtAnyMinuteOfTheHour(t *testing.T) {
	r := newRig(t)
	r.c.usualZone = usualTestZone
	from, to := t0.AddDate(0, 0, -12), t0
	r.seedRate(collector.KindTopicEnd, "ramp", from, to, usualRamp)
	// Today is the same ramp three times as high: a real peak.
	today := time.Date(2026, 10, 25, 22, 0, 0, 0, time.UTC) // 00:00 local on the 26th
	r.seedRate(collector.KindTopicEnd, "peak", from, to, func(t time.Time) float64 {
		if !t.Before(today) {
			return 3 * usualRamp(t)
		}
		return usualRamp(t)
	})
	for m := 0; m < 60; m += 5 {
		at := time.Date(2026, 10, 26, 7, m, 0, 0, usualTestZone)
		p, err := r.c.readUsual(context.Background(), at)
		if err != nil {
			t.Fatal(err)
		}
		// The usual and the last hour are those of the same window: the same ramp gives no gap, whatever the minute.
		o := p.topic("ramp").Rate
		if o == nil || o.Value == nil || o.Now == nil || math.Abs(*o.Now / *o.Value - 1) > 1e-3 {
			t.Errorf("7:%02d: ramp = %s, want the same figure for the usual and the last hour", m, usualJSON(o))
		}
		// With a peak today the last hour is three times the usual.
		o = p.topic("peak").Rate
		if o == nil || o.Value == nil || o.Now == nil || math.Abs(*o.Now / *o.Value - 3) > 1e-3 {
			t.Errorf("7:%02d: peak = %s, want 3 times the usual", m, usualJSON(o))
		}
	}
}

func usualJSON(o *UsualOut) string {
	b, _ := json.Marshal(o)
	return string(b)
}

func TestUsualPassKnowsTheUsualInTheSevenDaysAfterAChangeOfTheClocks(t *testing.T) {
	paris := usualParis(t)
	for _, tc := range []struct {
		name   string
		change time.Time // the local day of the change
	}{
		// The week that holds the change is 167 hours long, or 169.
		{"clocks forward", time.Date(2026, 3, 29, 0, 0, 0, 0, paris)},
		{"clocks back", time.Date(2026, 10, 25, 0, 0, 0, 0, paris)},
	} {
		r := newRig(t)
		r.c.usualZone = paris
		r.seedRate(collector.KindTopicEnd, "flat", tc.change.AddDate(0, 0, -20), tc.change.AddDate(0, 0, 9), func(time.Time) float64 { return 7 })
		for k := 1; k <= 7; k++ {
			for _, hm := range [][2]int{{0, 0}, {0, 30}, {0, 55}, {1, 30}} {
				at := time.Date(tc.change.Year(), tc.change.Month(), tc.change.Day()+k, hm[0], hm[1], 0, 0, paris)
				p, err := r.c.readUsual(context.Background(), at)
				if err != nil {
					t.Fatal(err)
				}
				if o := p.topic("flat").Rate; o == nil || o.Value == nil || !usualNear(*o.Value, 7) || o.Now == nil || o.Days != 7 {
					t.Errorf("%s, %s: flat = %s, want the usual 7 over 7 days", tc.name, at.Format("Mon 02 Jan 15:04"), usualJSON(o))
				}
			}
		}
	}
}

func TestUsualPassSaysWhyThereIsNoUsual(t *testing.T) {
	r := usualRig(t)
	// A topic that has 7 days of history and no measure on 3 of the days of the last hour's window: 4 days out of 7.
	r.seedProduction("gappy", t0.AddDate(0, 0, -12), t0, func(time.Time) float64 { return 7 }, func(t time.Time) bool {
		d := t.In(usualTestZone).Day()
		return d >= 20 && d <= 22
	})
	p, err := r.c.readUsual(context.Background(), t0)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, want string }{
		{"fresh", `{"now":7,"days":3,"reason":"short_history","age_days":3}`},
		{"gappy", `{"now":7,"days":4,"reason":"few_days"}`},
	} {
		if got := usualJSON(p.topic(tc.name).Rate); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
	// A usual that is known says no reason.
	if got := usualJSON(p.topic("orders").Rate); strings.Contains(got, "reason") || strings.Contains(got, "age_days") || !strings.Contains(got, `"value"`) {
		t.Errorf("orders: %s, want a value and no reason", got)
	}
}
