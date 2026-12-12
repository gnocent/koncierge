package clusters

import (
	"testing"
)

type offsetsStateList struct {
	At             int64      `json:"at"`
	Now            int64      `json:"now"`
	OffsetsAt      int64      `json:"offsets_at"`
	OffsetsPending bool       `json:"offsets_pending"`
	Refused        int        `json:"refused"`
	Items          []groupOut `json:"items"`
}

// Before the first reading of the offsets, no group is unreadable: the list says that the offsets are not there yet, and refuses none.
func TestGroupListBeforeTheOffsetsAreReadSaysItAndRefusesNone(t *testing.T) {
	r := newRig(t)
	r.c.coll.CollectTopology(r.ctx)
	var l offsetsStateList
	if s := r.get("/api/v1/clusters/demo/groups?limit=200", &l); s != 200 {
		t.Fatal(s)
	}
	if !l.OffsetsPending || l.OffsetsAt != 0 || l.Refused != 0 || len(l.Items) == 0 {
		t.Errorf("pending %v, offsets_at %d, refused %d, %d groups", l.OffsetsPending, l.OffsetsAt, l.Refused, len(l.Items))
	}
	for _, g := range l.Items {
		if g.CommitsRefused {
			t.Errorf("%s is said to be refused before any reading", g.Name)
		}
	}
}

// A group whose commits the broker refuses is said so, with no lag (unknown, not 0); the date of the reading of the offsets and the
// clock of the server come with the list.
func TestGroupListSaysTheGroupsWhoseCommitsAreRefused(t *testing.T) {
	r := newRig(t)
	r.run(4)
	topo := r.c.coll.Latest().Topology
	refused := topo.Group("analytics").Coordinator
	if err := r.sim.BrokerDown(refused); err != nil {
		t.Fatal(err)
	}
	r.c.coll.CollectOffsets(r.ctx)
	var l offsetsStateList
	if s := r.get("/api/v1/clusters/demo/groups?limit=200", &l); s != 200 {
		t.Fatal(s)
	}
	if l.OffsetsPending || l.OffsetsAt == 0 || l.Now == 0 || l.Now < l.OffsetsAt {
		t.Errorf("pending %v, offsets_at %d, now %d", l.OffsetsPending, l.OffsetsAt, l.Now)
	}
	want, got := 0, 0
	for _, g := range topo.Groups {
		if g.Coordinator == refused {
			want++
		}
	}
	for _, g := range l.Items {
		if !g.CommitsRefused {
			continue
		}
		got++
		if g.Lag != nil || g.CatchUp != nil || g.RetentionLeft != nil {
			t.Errorf("%s: a refused group has no lag, slope or deadline: %v %+v", g.Name, g.Lag, g.CatchUp)
		}
	}
	if got == 0 || got != want || l.Refused != want {
		t.Errorf("refused: %d listed, %d counted, %d groups of the coordinator %d", got, l.Refused, want, refused)
	}
	// The count is the cluster's, not the filter's.
	var one offsetsStateList
	r.get("/api/v1/clusters/demo/groups?limit=1&q=analytics", &one)
	if one.Refused != want {
		t.Errorf("a filter changes the count of the refused: %d", one.Refused)
	}
}
