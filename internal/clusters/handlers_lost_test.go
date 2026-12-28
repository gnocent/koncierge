package clusters

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/sim"
	"koncierge/internal/source"
)

type lostPage struct {
	Summary struct {
		Lag  *int64 `json:"lag"`
		Lost *int64 `json:"lost"`
	} `json:"summary"`
	Positions []struct {
		Partition int32  `json:"partition"`
		Lag       *int64 `json:"lag"`
		Lost      *int64 `json:"lost"`
	} `json:"positions"`
}

// lostRig is a stopped group 110 messages behind on two partitions; the retention then deletes 60 of those of the first
// one, and nothing the group had not read on the second one.
func lostRig(t *testing.T) *rig {
	t.Helper()
	r := newRig(t)
	spec := sim.TopicSpec{Name: "rt", Partitions: 2, RF: 3, Messages: 1000}
	if err := r.sim.CreateTopic(spec); err != nil {
		t.Fatal(err)
	}
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "rg", Topics: []string{"rt"}, Behaviour: sim.Stopped, Lag: 110}); err != nil {
		t.Fatal(err)
	}
	r.c.coll.CollectTopology(r.ctx)
	r.c.coll.CollectOffsets(r.ctx)
	commits := r.c.coll.Latest().Offsets.Commits["rg"]["rt"]
	if err := r.sim.RecordsDelete(r.ctx, "rt", map[int32]int64{0: commits[0] + 60, 1: commits[1] - 20}); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(15 * time.Second)
	r.c.coll.CollectOffsets(r.ctx)
	return r
}

func (r *rig) lostPage() lostPage {
	r.t.Helper()
	var p lostPage
	if status := r.get("/api/v1/clusters/demo/groups/rg", &p); status != 200 {
		r.t.Fatalf("status %d", status)
	}
	if len(p.Positions) != 2 {
		r.t.Fatalf("positions: %+v", p.Positions)
	}
	return p
}

// The page of a group says how many messages of each lag are gone, and their sum; the lag keeps them.
func TestTheGroupRouteServesTheMessagesLost(t *testing.T) {
	p := lostRig(t).lostPage()
	for i, want := range []int64{60, 0} {
		po := p.Positions[i]
		if po.Lag == nil || *po.Lag != 110 || po.Lost == nil || *po.Lost != want {
			t.Errorf("partition %d: lag %v lost %v, want 110 and %d", i, derefInt(po.Lag), derefInt(po.Lost), want)
		}
	}
	if s := p.Summary; s.Lag == nil || *s.Lag != 220 || s.Lost == nil || *s.Lost != 60 {
		t.Errorf("summary: lag %v lost %v, want 220 and 60", derefInt(s.Lag), derefInt(s.Lost))
	}
}

// noStartOfLog does not give the start of the log of the first partition of rt.
type noStartOfLog struct{ source.Source }

func (s noStartOfLog) Offsets(ctx context.Context, topics, groups []string) (*source.OffsetsSample, error) {
	o, err := s.Source.Offsets(ctx, topics, groups)
	if err == nil {
		delete(o.Start["rt"], 0)
	}
	return o, err
}

// Without the start of the log of a partition, what is gone is unknown there and for the group, not 0.
func TestLostIsAbsentWithoutTheStartOfTheLog(t *testing.T) {
	r := lostRig(t)
	r.c.coll = collector.New(r.c.Cfg, noStartOfLog{r.c.src}, r.c.hist, collector.Options{Clock: r.clk})
	r.c.coll.CollectTopology(r.ctx)
	r.c.coll.CollectOffsets(r.ctx)
	p := r.lostPage()
	if po := p.Positions[0]; po.Lag == nil || po.Lost != nil {
		t.Errorf("partition 0: lag %v lost %v, want a lag and no lost", derefInt(po.Lag), derefInt(po.Lost))
	}
	if po := p.Positions[1]; po.Lost == nil || *po.Lost != 0 {
		t.Errorf("partition 1: lost %v, want 0", derefInt(po.Lost))
	}
	if p.Summary.Lost != nil {
		t.Errorf("summary: lost %d, want none", *p.Summary.Lost)
	}
}

func derefInt(n *int64) any {
	if n == nil {
		return nil
	}
	return *n
}
