package clusters

import (
	"encoding/json"
	"testing"
	"time"
)

func (r *rig) beforeAfter(id string, names []string) *beforeAfterData {
	r.t.Helper()
	raw := r.rawDataNull(id, map[string]any{"form": "beforeafter", "clusters": []string{"demo"}, "object": "topic",
		"selection": map[string]any{"mode": "names", "names": names}, "measure": "topic_size", "reduce": "each", "window": "24h"})
	var d blockData
	if err := json.Unmarshal([]byte(raw), &d); err != nil || d.BeforeAfter == nil {
		r.t.Fatalf("answer %s: %v", raw, err)
	}
	return d.BeforeAfter
}

func TestBeforeAfterRowsAndOthers(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.clk.Advance(48 * time.Hour) // the readings of the run are out of the window: only the seeded series are read
	now := r.clk.Now()
	day := 24 * time.Hour
	flat := func(v float64) func(time.Time) float64 { return func(time.Time) float64 { return v } }
	// the first hour of the window is [now-24h, now-23h], the last [now-1h, now]
	r.seedSeries("topic_bytes", "orders", now.Add(-day), now, flat(100))                    // steady: others
	r.seedSeries("topic_bytes", "payments", now.Add(-day), now, func(t time.Time) float64 { // 100 then 200
		if now.Sub(t) < 2*time.Hour {
			return 200
		}
		return 100
	})
	r.seedSeries("topic_bytes", "clickstream", now.Add(-day), now, func(t time.Time) float64 { // 100 then 50
		if now.Sub(t) < 2*time.Hour {
			return 50
		}
		return 100
	})
	r.seedSeries("topic_bytes", "audit-log", now.Add(-day), now.Add(-2*time.Hour), flat(100)) // nothing in the last hour
	a := r.beforeAfter("b1", []string{"orders", "payments", "clickstream", "audit-log"})
	if a.After[1]-a.After[0] != 3600 || a.Before[1]-a.Before[0] != 3600 || a.After[1] != now.Unix() {
		t.Errorf("periods %v %v", a.Before, a.After)
	}
	if len(a.Rows) != 2 || a.Rows[0].Name != "payments" || a.Rows[1].Name != "clickstream" {
		t.Fatalf("rows %+v", a.Rows)
	}
	if c := a.Rows[0].Change; c == nil || *c < 0.99 || *c > 1.01 {
		t.Errorf("payments change %v", c)
	}
	if c := a.Rows[1].Change; c == nil || *c > -0.49 || *c < -0.51 {
		t.Errorf("clickstream change %v", c)
	}
	if a.Others != 1 || a.Unread != 1 { // orders is steady; audit-log has no reading after: it is not said to be steady
		t.Errorf("others %d, unread %d", a.Others, a.Unread)
	}
}

func TestBeforeAfterNewObjectComesFirst(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.clk.Advance(48 * time.Hour) // the readings of the run are out of the window: only the seeded series are read
	now := r.clk.Now()
	r.seedSeries("topic_bytes", "payments", now.Add(-24*time.Hour), now, func(time.Time) float64 { return 300 })
	r.seedSeries("topic_bytes", "orders", now.Add(-3*time.Hour), now, func(time.Time) float64 { return 10 }) // no reading before
	a := r.beforeAfter("b2", []string{"payments", "orders"})
	if len(a.Rows) != 1 || a.Rows[0].Name != "orders" || a.Rows[0].Change != nil || a.Rows[0].Before != nil {
		t.Fatalf("rows %+v", a.Rows)
	}
	if a.Others != 1 {
		t.Errorf("others %+v", a.Others)
	}
}

func TestBeforeAfterWithoutReadingIsEmpty(t *testing.T) {
	r := newRig(t)
	a := r.beforeAfter("b3", []string{"orders"})
	if len(a.Rows) != 0 {
		t.Errorf("%+v", a)
	}
}

func TestBeforeAfterCapsTheObjectsAndCountsTheOthers(t *testing.T) {
	r := newRig(t)
	raw := r.overCap("ba", 35, map[string]any{"form": "beforeafter", "measure": "topic_size", "reduce": "each", "window": "24h"})
	var a struct {
		More        int              `json:"more"`
		BeforeAfter *beforeAfterData `json:"beforeafter"`
	}
	if err := json.Unmarshal([]byte(raw), &a); err != nil || a.BeforeAfter == nil {
		t.Fatalf("%v %s", err, raw)
	}
	if len(a.BeforeAfter.Rows) > 30 {
		t.Fatalf("rows %d", len(a.BeforeAfter.Rows))
	}
	names := []string{}
	for _, row := range a.BeforeAfter.Rows {
		names = append(names, row.Name)
	}
	noSmallest(t, names, a.More, 5)
}
