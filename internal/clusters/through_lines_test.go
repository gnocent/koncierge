package clusters

import "testing"

// The line that carries most is named even when those out of their usual fill the rows.
func TestThroughFirst(t *testing.T) {
	one := func(name string, now float64, odd bool) *ledTopic {
		return &ledTopic{name: name, size: 1, now: now, odd: odd, ratio: new(float64), written: []*float64{&now}, part: []float64{1}}
	}
	led := []*ledTopic{one("small", 5, true), one("big", 60, false)}
	out := topicRows(led, "", "", 1, 1, 0, 3_600_000)
	if len(out.Rows) != 1 || out.Rows[0].Key != "small" {
		t.Fatalf("rows %+v", out.Rows)
	}
	if out.First == nil || out.First.Key != "big" || out.First.Share < 0.9 {
		t.Fatalf("first %+v", out.First)
	}
}
