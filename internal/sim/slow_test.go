package sim

import (
	"context"
	"math"
	"testing"
	"time"

	"koncierge/internal/clock"
)

func lagByPartition(t *testing.T, c *Cluster, group string) map[int]int64 {
	t.Helper()
	s, err := c.Offsets(context.Background(), nil, []string{group})
	if err != nil {
		t.Fatal(err)
	}
	out := map[int]int64{}
	for topic, parts := range s.Commits[group] {
		for p, commit := range parts {
			out[int(p)] = s.End[topic][p] - commit
		}
	}
	return out
}

func TestASlowMachineReadsAFractionOfTheProduction(t *testing.T) {
	clk := clock.NewManual(t0)
	c := NewSpec(Spec{
		Topics: []TopicSpec{{Name: "orders", Partitions: 4, RateMsgsPerSec: 400, Messages: 400_000}},
		Groups: []GroupSpec{{Name: "g", Topics: []string{"orders"}, Behaviour: CaughtUp, Members: 4, Hosts: 2}},
	}, clk)
	clk.Advance(time.Minute)
	before := lagByPartition(t, c, "g")
	if err := c.SetGroupSlowHost("nope", 0, 0.5); err == nil {
		t.Error("unknown group accepted")
	}
	if err := c.SetGroupSlowHost("g", 2, 0.5); err == nil {
		t.Error("machine out of bounds accepted")
	}
	if err := c.SetGroupSlowHost("g", 0, 0.5); err != nil {
		t.Fatal(err)
	}
	clk.Advance(10 * time.Minute)
	lag := lagByPartition(t, c, "g")
	// 100 msgs/s by partition over 600 s: half of 60 000 is not read by the slow machine (ranks 0 and 2).
	for _, p := range []int{0, 2} {
		if d := float64(lag[p]-before[p]) - 30_000; math.Abs(d) > 3_000 {
			t.Errorf("partition %d: lag %d (was %d), want about 30000 more", p, lag[p], before[p])
		}
	}
	for _, p := range []int{1, 3} {
		if lag[p] > 1_000 {
			t.Errorf("partition %d, on the other machine: lag %d", p, lag[p])
		}
	}
	if err := c.SetGroupSlowHost("g", 0, 1); err != nil {
		t.Fatal(err)
	}
	clk.Advance(time.Minute)
	if got := lagByPartition(t, c, "g")[0]; got > 1_000 {
		t.Errorf("slowness lifted: lag %d", got)
	}
}

func TestSlownessDoesNotChangeThePast(t *testing.T) {
	clk := clock.NewManual(t0)
	c := NewSpec(Spec{
		Topics: []TopicSpec{{Name: "orders", Partitions: 2, RateMsgsPerSec: 200, Messages: 400_000}},
		Groups: []GroupSpec{{Name: "g", Topics: []string{"orders"}, Behaviour: CaughtUp, Members: 2, Hosts: 2}},
	}, clk)
	clk.Advance(time.Minute)
	g := c.byGroup["g"]
	tp := c.byName["orders"]
	at := clk.Now().Add(-30 * time.Second)
	read := func() int64 {
		c.mu.Lock()
		defer c.mu.Unlock()
		return g.commitAt("orders", &tp.parts[0], anchor{}, c.groupRate(g), at)
	}
	was := read()
	if err := c.SetGroupSlowHost("g", 0, 0.5); err != nil {
		t.Fatal(err)
	}
	clk.Advance(time.Minute)
	if got := read(); got != was {
		t.Errorf("commit before the slowness: %d, was %d", got, was)
	}
}
