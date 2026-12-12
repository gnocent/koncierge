package sim

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/clock"
)

// RewindGroup puts every position of a running group back by the same amount and the stream tells each as a
// rewind (old, new, dated now); the group then reads again from there, and a second call is a second rewind.
func TestRewindGroupPutsThePositionsBackAndTheStreamTellsIt(t *testing.T) {
	spec := smallSpec()
	spec.Groups = append(spec.Groups, GroupSpec{Name: "app", Topics: []string{"clickstream"}, Members: 2})
	clk := clock.NewManual(agentStart)
	c := NewSpec(spec, clk)
	s := c.OffsetStream()
	clk.Advance(2 * time.Minute)
	before, _ := s.Commits("app")
	if err := c.RewindGroup("app", 1000); err != nil {
		t.Fatal(err)
	}
	got := s.RewindsSince(0)
	if len(got) != len(before) {
		t.Fatalf("rewinds %d for %d partitions", len(got), len(before))
	}
	for i, r := range got {
		if r.Group != "app" || r.Topic != "clickstream" || r.Seq != uint64(i+1) || !r.At.Equal(clk.Now()) || r.Old-r.New != min(1000, r.Old) || r.New >= r.Old {
			t.Errorf("rewind %d: %+v", i, r)
		}
	}
	if more := s.RewindsSince(got[len(got)-1].Seq); len(more) != 0 {
		t.Errorf("after the last: %+v", more)
	}
	clk.Advance(5 * time.Second)
	after, _ := s.Commits("app")
	for i := range after {
		if after[i].Offset >= before[i].Offset || after[i].Offset < got[i].New {
			t.Errorf("partition %d: committed %d, was %d, put back to %d", after[i].Partition, after[i].Offset, before[i].Offset, got[i].New)
		}
	}
	if gi, _ := s.Group("app"); len(gi.Members) != 2 {
		t.Errorf("the members stay: %+v", gi.Members)
	}
	if err := c.RewindGroup("app", 0); err == nil {
		t.Error("a rewind by nothing accepted")
	}
	if err := c.RewindGroup("nobody", 10); err == nil {
		t.Error("an unknown group accepted")
	}
}

// A rewind is for the stream that was there to see the commit: before it starts, none is told. The offsets that a
// caller writes to a group without members are rewinds when they go below the position, and only then.
func TestRewindsOfTheStreamOnlyCountCommitsThatGoBack(t *testing.T) {
	spec := smallSpec()
	spec.Groups = append(spec.Groups, GroupSpec{Name: "idle", Topics: []string{"clickstream"}, Behaviour: Stopped})
	clk := clock.NewManual(agentStart)
	c := NewSpec(spec, clk)
	ctx := context.Background()
	top := c.byName["clickstream"].parts[0].endAt(clk.Now())
	if err := c.OffsetsCommit(ctx, "idle", map[string]map[int32]int64{"clickstream": {0: 10}}); err != nil {
		t.Fatal(err)
	}
	s := c.OffsetStream()
	if got := s.RewindsSince(0); len(got) != 0 {
		t.Fatalf("a rewind before the stream: %+v", got)
	}
	// Up, then back, then the same again: one rewind.
	for _, v := range []int64{50, 20, 20} {
		if err := c.OffsetsCommit(ctx, "idle", map[string]map[int32]int64{"clickstream": {0: v}}); err != nil {
			t.Fatal(err)
		}
	}
	got := s.RewindsSince(0)
	if len(got) != 1 || got[0].Old != 50 || got[0].New != 20 || got[0].Partition != 0 {
		t.Errorf("rewinds: %+v (end %d)", got, top)
	}
}

// CommitBeyondEnd puts the commit of every partition over the end, and it holds while the production is below it.
func TestCommitBeyondEndHolds(t *testing.T) {
	spec := smallSpec()
	spec.Groups = append(spec.Groups, GroupSpec{Name: "app", Topics: []string{"clickstream"}, Members: 1})
	clk := clock.NewManual(agentStart)
	c := NewSpec(spec, clk)
	s := c.OffsetStream()
	clk.Advance(time.Minute)
	if err := c.CommitBeyondEnd("app", 5000); err != nil {
		t.Fatal(err)
	}
	clk.Advance(2 * time.Minute)
	commits, _ := s.Commits("app")
	if len(commits) == 0 {
		t.Fatal("no commit")
	}
	for _, p := range commits {
		end := c.byName["clickstream"].parts[p.Partition].endAt(clk.Now())
		if p.Offset <= end {
			t.Errorf("partition %d: committed %d, end %d", p.Partition, p.Offset, end)
		}
	}
	if got := s.RewindsSince(0); len(got) != 0 {
		t.Errorf("going up is no rewind: %+v", got)
	}
}
