package sim

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/clock"
)

func lagOfGroup(t *testing.T, c *Cluster, group string) int64 {
	t.Helper()
	s, err := c.Offsets(context.Background(), nil, []string{group})
	if err != nil {
		t.Fatal(err)
	}
	var lag int64
	for topic, parts := range s.Commits[group] {
		for p, commit := range parts {
			lag += s.End[topic][p] - commit
		}
	}
	return lag
}

// A draining group reads faster than the production from a lag at the start, then is up to date; a
// growing one falls further behind.
func TestADrainingGroupEmptiesItsLag(t *testing.T) {
	clk := clock.NewManual(t0)
	c := NewSpec(Spec{
		Topics: []TopicSpec{{Name: "orders", Partitions: 2, RateMsgsPerSec: 100, Messages: 400_000}},
		Groups: []GroupSpec{
			{Name: "drain", Topics: []string{"orders"}, Behaviour: Draining, Lag: 30_000},
			{Name: "grow", Topics: []string{"orders"}, Behaviour: Growing, Lag: 30_000},
		},
	}, clk)
	start := lagOfGroup(t, c, "drain")
	if start < 55_000 {
		t.Fatalf("lag at the start: %d", start)
	}
	clk.Advance(2 * time.Minute)
	mid := lagOfGroup(t, c, "drain")
	if mid >= start || mid == 0 {
		t.Errorf("a draining group goes from %d to %d after 2 minutes: it must shrink without being empty", start, mid)
	}
	if g := lagOfGroup(t, c, "grow"); g <= start {
		t.Errorf("a growing group: %d, was %d", g, start)
	}
	clk.Advance(20 * time.Minute)
	if end := lagOfGroup(t, c, "drain"); end != 0 {
		t.Errorf("after 22 minutes a draining group is up to date, lag %d", end)
	}
}

// The state of a group can be forced: Kafka's own names that Koncierge lists, and a name that it does not know.
func TestAForcedStateIsReturnedAsIs(t *testing.T) {
	c := NewSpec(Spec{
		Topics: []TopicSpec{{Name: "orders", Partitions: 1, RateMsgsPerSec: 1}},
		Groups: []GroupSpec{
			{Name: "a", Topics: []string{"orders"}, State: "Assigning"},
			{Name: "b", Topics: []string{"orders"}, State: "Reconciling", Consumer: true},
			{Name: "c", Topics: []string{"orders"}, State: "Sleepy"},
			{Name: "d", Topics: []string{"orders"}},
		},
	}, clock.NewManual(t0))
	topo, err := c.Topology(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, g := range topo.Groups {
		got[g.Name] = g.State
	}
	want := map[string]string{"a": "Assigning", "b": "Reconciling", "c": "Sleepy", "d": "Stable"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("group %s: state %q, want %q", k, got[k], v)
		}
	}
}
