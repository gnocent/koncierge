package collector

import (
	"math"
	"testing"
)

// A topic deleted and created again has its end offsets back at 0: the rate of production starts again from
// that sample, as the speed of a group does after a rewind of its positions. What came before does not count:
// kept in the window, it gave a rate of 0, then too low until the window had slid past it (T6.12).
func TestTheRateOfATopicStartsAgainWhenItsEndGoesBack(t *testing.T) {
	c := &Cluster{topics: map[string]*topicTrack{}}
	rate := func() float64 { return counterPace(c.topics["orders"].ends, 0).rate }
	// 60 msg/s for ten samples, 15 s apart.
	for i := int64(0); i < 10; i++ {
		c.trackTopic("orders", 1_000_000+i*900, i*15_000)
	}
	if got := rate(); math.Abs(got-60) > 0.001 {
		t.Fatalf("before: %v, want 60", got)
	}
	// Created again: the end is back near 0, then 30 msg/s.
	for i := int64(0); i < 5; i++ {
		c.trackTopic("orders", i*450, 150_000+i*15_000)
	}
	if got := rate(); math.Abs(got-30) > 0.001 {
		t.Errorf("after the recreation: %v msg/s, want 30", got)
	}
	// Nothing of the old window is kept.
	if n := len(c.topics["orders"].ends); n != 5 {
		t.Errorf("the window holds %d samples, want the 5 since the recreation", n)
	}
}
