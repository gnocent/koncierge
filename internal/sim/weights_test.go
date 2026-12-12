package sim

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/source"
)

func weighted(t *testing.T) *Cluster {
	t.Helper()
	clk := clock.NewManual(time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC))
	return NewSpec(Spec{Seed: 3, Topics: []TopicSpec{
		{Name: "skewed", Partitions: 4, RF: 3, RateMsgsPerSec: 100, Messages: 4000, MsgBytes: 1000,
			Weights: []float64{1, 1, 1, 7}, Leaders: map[int]int32{1: 99, 2: 0}},
	}, Groups: []GroupSpec{{Name: "open", Topics: []string{"skewed"}}, {Name: "closed", Topics: []string{"skewed"}}},
		RefusedGroups: []string{"closed"}}, clk)
}

// The weights share the log and the rate by partition; a leader that is not the first replica is kept, one that is not a replica is not.
func TestTopicWeightsAndLeadersOutOfThePreferred(t *testing.T) {
	c := weighted(t)
	ctx := context.Background()
	topo, err := c.Topology(ctx)
	if err != nil {
		t.Fatal(err)
	}
	tp := topo.Topic("skewed")
	s, _ := c.Offsets(ctx, []string{"skewed"}, nil)
	ends := s.End["skewed"]
	if ends[3] < 5*ends[0] || ends[0] == 0 {
		t.Errorf("ends %v: the weight 7 is not seven times the weight 1", ends)
	}
	for _, p := range tp.Partitions {
		if p.Leader != p.Replicas[0] {
			t.Errorf("partition %d led by %d, not by its first replica %d (the leader named is not a replica)", p.ID, p.Leader, p.Replicas[0])
		}
	}
	c2 := NewSpec(Spec{Seed: 3, Topics: []TopicSpec{{Name: "t", Partitions: 2, Assignment: [][]int32{{1, 5, 9}, {5, 1, 9}}, Leaders: map[int]int32{1: 1}}}},
		clock.NewManual(time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)))
	t2, _ := c2.Topology(ctx)
	if ps := t2.Topic("t").Partitions; ps[0].Leader != 1 || ps[1].Leader != 1 {
		t.Errorf("leaders %d and %d: the second is led by its second replica, 1", ps[0].Leader, ps[1].Leader)
	}
}

// A refused group is listed, not described, with the line of the reading, and gives no position.
func TestRefusedGroupsAreListedNotDescribed(t *testing.T) {
	c := weighted(t)
	ctx := context.Background()
	topo, _ := c.Topology(ctx)
	var closed, open *source.Group
	for i := range topo.Groups {
		switch topo.Groups[i].Name {
		case "closed":
			closed = &topo.Groups[i]
		case "open":
			open = &topo.Groups[i]
		}
	}
	if closed == nil || !closed.Undescribed || len(closed.Members) != 0 || open == nil || open.Undescribed || len(open.Members) == 0 {
		t.Fatalf("closed %+v open %+v", closed, open)
	}
	found := false
	for _, e := range topo.Errors {
		found = found || e == "members: 1 refused: "+RefusedGroup.Error()
	}
	if !found {
		t.Errorf("errors: %v", topo.Errors)
	}
	s, _ := c.Offsets(ctx, nil, nil)
	if _, ok := s.Commits["closed"]; ok || s.GroupErrors["closed"] == "" || s.Commits["open"] == nil {
		t.Errorf("commits %v errors %v", s.Commits, s.GroupErrors)
	}
}
