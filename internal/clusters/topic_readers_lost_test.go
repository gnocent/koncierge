package clusters

import (
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/sim"
)

// The first loss of a reader is its oldest position less the retention, back from the reading; it is not said when the
// age is a lower bound, when the size or the compaction may have deleted first, or when a partition is undated.
func TestTopicReadersLostFrom(t *testing.T) {
	const days = 24 * 3600 * 1000
	const read = int64(100 * days)
	stopped := func(mod func(*diag.GroupLag)) diag.GroupLag {
		l := diag.GroupLag{Group: "g", Topic: "t", Lag: 9, Lost: true, Retention: 7 * days, Behind: &diag.Behind{Lo: 11 * days, Est: 12 * days, Hi: 13 * days}}
		if mod != nil {
			mod(&l)
		}
		return l
	}
	if got := lostFrom(stopped(nil), 0, read); got == nil || *got != read-6*days {
		t.Errorf("stopped for 12 days: %v", got)
	}
	for name, mod := range map[string]func(*diag.GroupLag){
		"open":                       func(l *diag.GroupLag) { l.Behind.Open = true },
		"compacted":                  func(l *diag.GroupLag) { l.Compacted = true },
		"bytes_too":                  func(l *diag.GroupLag) { l.BytesToo = true },
		"no retention":               func(l *diag.GroupLag) { l.Retention = 0 },
		"no age":                     func(l *diag.GroupLag) { l.Behind = nil },
		"younger than the retention": func(l *diag.GroupLag) { l.Behind.Lo, l.Behind.Est, l.Behind.Hi = days, days, days },
	} {
		if got := lostFrom(stopped(mod), 0, read); got != nil {
			t.Errorf("%s: %d", name, *got)
		}
	}
	if got := lostFrom(stopped(nil), 1, read); got != nil {
		t.Errorf("a partition undated: %d", *got)
	}

	// Served: a reader stopped for longer than the retention of its topic.
	r := simRig(t, sim.Spec{Seed: 1,
		Topics: []sim.TopicSpec{{Name: "orders", Partitions: 2, RF: 3, RateMsgsPerSec: 20, Retention: 10 * time.Minute}},
		Groups: []sim.GroupSpec{{Name: "g", Topics: []string{"orders"}}}})
	r.run(8)
	if err := r.sim.SetGroupBehaviour("g", sim.Stopped); err != nil {
		t.Fatal(err)
	}
	stop := r.clk.Now()
	r.run(80)
	var out struct {
		Items []struct {
			Left *diag.RetentionLeftOut `json:"retention_left"`
		} `json:"items"`
	}
	r.get("/api/v1/clusters/demo/topics/orders/groups?positions=1", &out)
	if len(out.Items) != 1 || out.Items[0].Left == nil || !out.Items[0].Left.Lost || out.Items[0].Left.LostFrom == nil {
		t.Fatalf("served: %+v", out.Items)
	}
	// The first message not read is that of the stop: it goes one retention later, give or take the marks of the ends.
	want := stop.Add(10 * time.Minute).UnixMilli()
	if got := *out.Items[0].Left.LostFrom; got < want-180_000 || got > want+15_000 {
		t.Errorf("lost from %d, the stop plus the retention is %d (%s)", got, want, time.Duration(got-want)*time.Millisecond)
	}
}
