package clusters

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"testing"
	"time"

	"koncierge/internal/collector"
)

// brokerUsualRig is a cluster with agents and 12 days of bytes in and out for the broker 1, kept in
// thousandths: (10 + the hour) per second in, 3 per second out; broker 2 has none, broker 1 a p99 too.
func brokerUsualRig(t *testing.T) *rig {
	t.Helper()
	r := rigWith(t, agentsYAML)
	r.c.usualZone = usualTestZone
	r.runAgents(1)
	from, to := t0.AddDate(0, 0, -12), t0
	r.seedRaw(collector.KindBrokerMetric, "1|bytes_in", from, to, func(t time.Time) (int64, bool) {
		return int64(10+t.In(usualTestZone).Hour()) * collector.MetricScale, true
	})
	r.seedRaw(collector.KindBrokerMetric, "1|bytes_out", from, to, func(time.Time) (int64, bool) { return 3 * collector.MetricScale, true })
	r.seedRaw(collector.KindBrokerMetric, "1|produce_p99_ms", from, to, func(time.Time) (int64, bool) { return 5000, true })
	return r
}

func TestTheUsualOfABrokerIsInUnitsAndNotInThousandths(t *testing.T) {
	r := brokerUsualRig(t)
	// the pass: the last hour of a pass at t0 is mostly the hour 13 of the zone, so 23 per second
	p, err := r.c.readUsual(context.Background(), t0)
	if err != nil {
		t.Fatal(err)
	}
	u := p.broker(1)
	if u == nil || u.BytesIn == nil || u.BytesIn.Value == nil || !usualNear(*u.BytesIn.Value, (22+11*23)/12.0) || u.BytesIn.Days != 7 {
		t.Fatalf("bytes_in = %s", usualJSON(u.BytesIn)+usualJSON(u.BytesOut))
	}
	if u.BytesOut == nil || u.BytesOut.Value == nil || !usualNear(*u.BytesOut.Value, 3) || u.BytesOut.Now == nil || !usualNear(*u.BytesOut.Now, 3) {
		t.Fatalf("bytes_out = %s", usualJSON(u.BytesIn)+usualJSON(u.BytesOut))
	}
	if p.broker(2) != nil || p.broker(9) != nil {
		t.Error("a broker without a series has no usual")
	}
	// the band: the same unit
	q := func(key string) (int, []byte) {
		v := url.Values{"kind": {"broker_metric"}, "key": {key}, "from": {strconv.FormatInt(t0.Add(-24*time.Hour).UnixMilli(), 10)}, "to": {strconv.FormatInt(t0.UnixMilli(), 10)}}
		return r.rawGet("/api/v1/clusters/demo/usual-band?" + v.Encode())
	}
	code, body := q("1|bytes_in")
	var b struct {
		Speed  bool
		Points []CurvePoint
	}
	if err := json.Unmarshal(body, &b); err != nil || code != 200 || b.Speed || len(b.Points) != 24 || !usualNear(b.Points[0].V, 24) || !usualNear(b.Points[23].V, 23) {
		t.Fatalf("band: %d %s", code, body)
	}
	for _, key := range []string{"1|produce_p99_ms", "1|heap_used_bytes", "bytes_in"} {
		if code, body := q(key); code != 400 {
			t.Errorf("%s: %d %s, want 400", key, code, body)
		}
	}
}

func TestBrokersGivesTheUsualOfTheBytesOfTheBrokersWithAnAgent(t *testing.T) {
	r := brokerUsualRig(t)
	get := func() []brokerVolume {
		var out brokersOut
		if status := r.get("/api/v1/clusters/demo/brokers", &out); status != 200 {
			t.Fatalf("status %d", status)
		}
		return out.Volume
	}
	for _, v := range get() {
		if v.Usual != nil {
			t.Errorf("broker %d: a usual before the first pass", v.ID)
		}
	}
	// the pass runs in the background: wait for it
	deadline := time.Now().Add(20 * time.Second)
	for {
		r.c.usualPassNow()
		var found *BrokerUsual
		for _, v := range get() {
			if v.ID == 1 {
				found = v.Usual
			} else if v.Usual != nil {
				t.Errorf("broker %d has no series: %+v", v.ID, v.Usual)
			}
		}
		if found != nil {
			if found.BytesIn == nil || found.BytesIn.Value == nil || *found.BytesIn.Value > 100 {
				t.Fatalf("%s", usualJSON(found.BytesIn))
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("no pass")
		}
		time.Sleep(50 * time.Millisecond)
	}
}
