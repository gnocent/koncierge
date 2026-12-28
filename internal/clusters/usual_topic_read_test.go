package clusters

import (
	"encoding/json"
	"net/url"
	"strconv"
	"testing"
	"time"

	"koncierge/internal/collector"
)

// What the readers of a topic read together is the sum of their speeds: a group that rewinds takes away its own slice
// and not what the other reads, and there is no band with a share group among them or under 5 days.
func TestUsualBandTopicRead(t *testing.T) {
	band := func(r *rig) []CurvePoint {
		t.Helper()
		v := url.Values{"kind": {"topic_read"}, "key": {"orders"}, "from": {strconv.FormatInt(t0.Add(-24*time.Hour).UnixMilli(), 10)}, "to": {strconv.FormatInt(t0.UnixMilli(), 10)}}
		code, body := r.rawGet("/api/v1/clusters/demo/usual-band?" + v.Encode())
		var b struct {
			Speed  bool
			Points []CurvePoint
		}
		if err := json.Unmarshal(body, &b); err != nil || code != 200 || !b.Speed {
			t.Fatalf("band: %d %s", code, body)
		}
		return b.Points
	}
	seeded := func(days int) *rig {
		r := newRig(t)
		r.c.usualZone = usualTestZone
		from := t0.AddDate(0, 0, -days)
		// g1 reads 10 msg/s and goes back every day at 9:30, g2 reads 5 msg/s; "other" is not read for this topic
		r.seedRaw(collector.KindGroupCommit, "g1|orders", from, t0, func(t time.Time) (int64, bool) {
			rewinds := int64(t.Sub(from.Add(-150*time.Minute)) / (24 * time.Hour))
			return 10*int64(t.Sub(from)/time.Second) - 1_000_000*rewinds + 100_000_000, true
		})
		r.seedRaw(collector.KindGroupCommit, "g|2|orders", from, t0, func(t time.Time) (int64, bool) { return 5 * int64(t.Sub(from)/time.Second), true })
		r.seedRaw(collector.KindGroupCommit, "g1|other", from, t0, func(t time.Time) (int64, bool) { return 100 * int64(t.Sub(from)/time.Second), true })
		return r
	}

	r := seeded(12)
	points := band(r)
	if len(points) != 24 {
		t.Fatalf("%d points: %v", len(points), points)
	}
	low := 0
	for _, p := range points {
		switch {
		case usualNear(p.V, 15):
		case usualNear(p.V, (11*15+5)/12.0):
			low++
		default:
			t.Errorf("hour %d: %v", p.T, p.V)
		}
	}
	if low != 1 {
		t.Errorf("%d hours with the slice of the rewind without g1: %v", low, points)
	}

	r.c.coll.SetSource(&shareSim{Source: r.sim, lag: 5}) // its topic is orders
	r.run(2)
	if got := band(r); len(got) != 0 {
		t.Errorf("a share group reads the topic: %v", got)
	}

	if got := band(seeded(4)); len(got) != 0 {
		t.Errorf("4 days: %v", got)
	}
}
