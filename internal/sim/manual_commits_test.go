package sim

import (
	"testing"
	"time"

	"koncierge/internal/clock"
)

// A partition that a manual group no longer commits is not dated at the last round of the group: the
// stream saw it commit at the start and never again, as a real consumer that left it would show.
func TestAFrozenPartitionIsNotDatedAtTheLastRound(t *testing.T) {
	clk := clock.NewManual(agentStart)
	c, err := New("manual", clk)
	if err != nil {
		t.Fatal(err)
	}
	s := c.OffsetStream()
	clk.Advance(12 * time.Minute)
	commits, ok := s.Commits("fraud-feed")
	if !ok {
		t.Fatal("no commits")
	}
	var frozen, others int
	last := clk.Now().Truncate(20 * time.Second)
	for _, pc := range commits {
		if pc.Partition == 4 {
			frozen++
			if last.Sub(pc.At) < 11*time.Minute {
				t.Errorf("the frozen partition is dated %s, the last round is %s", pc.At.Format(time.TimeOnly), last.Format(time.TimeOnly))
			}
			continue
		}
		others++
		if !pc.At.Equal(last) {
			t.Errorf("partition %d is dated %s, want the last round %s", pc.Partition, pc.At.Format(time.TimeOnly), last.Format(time.TimeOnly))
		}
	}
	if frozen != 1 || others != 5 {
		t.Errorf("%d frozen, %d others", frozen, others)
	}
}
