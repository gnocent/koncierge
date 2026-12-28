package sim

import (
	"testing"

	"koncierge/internal/clock"
)

// The range assignor cuts each topic into runs from the first member; in turn, a partition follows the other whatever its topic.
func TestRankOf(t *testing.T) {
	for _, tc := range []struct {
		n, members int
		want       []int
	}{
		{1, 50, []int{0}},
		{2, 50, []int{0, 1}},
		{6, 3, []int{0, 0, 1, 1, 2, 2}},
		{7, 3, []int{0, 0, 0, 1, 1, 2, 2}},
		{3, 3, []int{0, 1, 2}},
	} {
		for i, want := range tc.want {
			if got := rankOf(true, 1000+i, i, tc.n, tc.members); got != want {
				t.Errorf("range: partition %d of %d over %d members goes to %d, want %d", i, tc.n, tc.members, got, want)
			}
			if got := rankOf(false, 1000+i, i, tc.n, tc.members); got != (1000+i)%tc.members {
				t.Errorf("in turn: place %d over %d members goes to %d", 1000+i, tc.members, got)
			}
		}
	}
}

// The preset crowd: 2,000 tables of one or two partitions, and what each of its groups is there to show.
func TestCrowd(t *testing.T) {
	c, err := New("crowd", clock.NewManual(agentStart))
	if err != nil {
		t.Fatal(err)
	}
	tables := 0
	for _, tp := range c.topics {
		if n := len(tp.parts); n <= 2 {
			tables++
		}
	}
	if tables != 2000 {
		t.Errorf("%d topics of one or two partitions, want 2000", tables)
	}
	busy := func(name string) (n, most int) {
		for _, m := range c.members(c.byGroup[name]) {
			held := 0
			for _, ps := range m.Assigned {
				held += len(ps)
			}
			if held > 0 {
				n++
			}
			most = max(most, held)
		}
		return n, most
	}
	if n, most := busy(CrowdHealthy); n != 50 || most != 60 {
		t.Errorf("%s: %d members read, the most loaded %d partitions, want 50 and 60", CrowdHealthy, n, most)
	}
	if n, most := busy(CrowdRange); n != 2 || most != 2000 {
		t.Errorf("%s: %d members read, the most loaded %d partitions, want 2 and 2000", CrowdRange, n, most)
	}
	if n, most := busy(CrowdPods); n != 50 || most != 4 {
		t.Errorf("%s: %d members read, the most loaded %d partitions, want 50 and 4", CrowdPods, n, most)
	}
}
