package sim

import (
	"testing"
	"time"

	"koncierge/internal/clock"
)

// A group that is made Stuck keeps its members and its commits, and its positions stop: the stream
// dates its last advance at the last round before it froze, and every commit after it repeats the
// same offset while the production goes on.
func TestAStuckGroupCommitsTheSameOffsetAndDoesNotAdvance(t *testing.T) {
	spec := smallSpec()
	spec.Groups = append(spec.Groups, GroupSpec{Name: "app", Topics: []string{"clickstream"}, Members: 2})
	clk := clock.NewManual(agentStart)
	c := NewSpec(spec, clk)
	s := c.OffsetStream()
	clk.Advance(2 * time.Minute)
	froze := clk.Now().Truncate(commitPeriod)
	if err := c.SetGroupBehaviour("app", Stuck); err != nil {
		t.Fatal(err)
	}
	before, _ := s.Commits("app")
	clk.Advance(10 * time.Minute)

	gi, ok := s.Group("app")
	if !ok || len(gi.Members) != 2 {
		t.Fatalf("members of a stuck group: %+v", gi)
	}
	if want := clk.Now().Truncate(commitPeriod); !gi.LastCommit.Equal(want) {
		t.Errorf("last commit %s, want the last round %s: it still commits", gi.LastCommit, want)
	}
	if !gi.LastAdvance.Equal(froze) || !gi.PrevAdvance.Equal(froze.Add(-commitPeriod)) {
		t.Errorf("advances %s and %s, want %s and the round before", gi.LastAdvance, gi.PrevAdvance, froze)
	}
	after, _ := s.Commits("app")
	if len(after) == 0 || len(after) != len(before) {
		t.Fatalf("commits %d then %d", len(before), len(after))
	}
	for i := range after {
		if after[i].Offset != before[i].Offset {
			t.Errorf("partition %d: committed %d, then %d", after[i].Partition, before[i].Offset, after[i].Offset)
		}
		if !after[i].At.Equal(gi.LastCommit) {
			t.Errorf("partition %d: commit dated %s", after[i].Partition, after[i].At)
		}
	}
	advs, ok := s.Advances("app")
	if !ok || len(advs) != len(after) {
		t.Fatalf("advances: %+v", advs)
	}
	for _, a := range advs {
		if !a.At.Equal(froze) {
			t.Errorf("partition %d: advanced at %s, want %s", a.Partition, a.At, froze)
		}
	}
	if gi.PerMinute[len(gi.PerMinute)-2] == 0 {
		t.Errorf("commits by minute: %v", gi.PerMinute)
	}
	end := c.byName["clickstream"].parts[0].endAt(clk.Now())
	if end <= after[0].Offset+1 {
		t.Errorf("the production should go on: end %d, committed %d", end, after[0].Offset)
	}

	// Running again, it advances at once.
	if err := c.SetGroupBehaviour("app", CaughtUp); err != nil {
		t.Fatal(err)
	}
	clk.Advance(30 * time.Second)
	gi, _ = s.Group("app")
	if want := clk.Now().Truncate(commitPeriod); !gi.LastAdvance.Equal(want) {
		t.Errorf("last advance %s after the restart, want %s", gi.LastAdvance, want)
	}
	if again, _ := s.Commits("app"); again[0].Offset <= after[0].Offset {
		t.Errorf("still at %d", again[0].Offset)
	}
}

// Created Stuck, a group was stuck before the stream began: no advance was seen, and none is made up.
func TestAGroupCreatedStuckHasNoAdvanceSeen(t *testing.T) {
	spec := smallSpec()
	spec.Groups = append(spec.Groups, GroupSpec{Name: "wedged", Topics: []string{"clickstream"}, Members: 2, Behaviour: Stuck})
	clk := clock.NewManual(agentStart)
	c := NewSpec(spec, clk)
	s := c.OffsetStream()
	clk.Advance(5 * time.Minute)
	gi, ok := s.Group("wedged")
	if !ok || !gi.LastAdvance.IsZero() || len(gi.Members) != 2 {
		t.Errorf("group: %+v", gi)
	}
	if advs, held := s.Advances("wedged"); !held || len(advs) != 0 {
		t.Errorf("advances: %+v", advs)
	}
	if commits, _ := s.Commits("wedged"); len(commits) == 0 || commits[0].Offset >= c.byName["clickstream"].parts[0].endAt(clk.Now()) {
		t.Errorf("commits: %+v", commits)
	}
}
