package clusters

import (
	"encoding/json"
	"slices"
	"testing"

	"koncierge/internal/placement"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

type awayOut struct {
	Demotions []openDemotion `json:"demotions"`
	Held      int            `json:"held"`
}

// A demotion done stays open while its partitions keep the order it laid down, tells the leaders an away broker still holds
// at the capture, and closes by itself when the order changes.
func TestLeadershipAwayFollowsADemotionFromTheJournalAndTheCapture(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	if status, out := r.rawGet("/api/v1/clusters/demo/leadership-away"); status != 200 || string(out) == "" {
		t.Fatalf("%d %s", status, out)
	}
	away := r.topology().Brokers[0].ID
	id := r.startJob(actionBody{Kind: actLeaders, Away: []int32{away}})
	if j := r.finish(id); j.State != store.MoveDone {
		t.Fatalf("%+v", j)
	}
	r.c.coll.CollectTopology(r.ctx)
	status, raw := r.rawGet("/api/v1/clusters/demo/leadership-away")
	var got awayOut
	if err := json.Unmarshal(raw, &got); status != 200 || err != nil {
		t.Fatalf("%d %s %v", status, raw, err)
	}
	if len(got.Demotions) != 1 || got.Demotions[0].Job != id || !slices.Equal(got.Demotions[0].Away, []int32{away}) || got.Demotions[0].Open == 0 || got.Demotions[0].State != store.MoveDone {
		t.Fatalf("%s", raw)
	}
	if got.Held != 0 {
		t.Errorf("the elections are done: %d leaders held", got.Held)
	}
	// A leader that goes back to the away broker is held; an order changed since closes the partition.
	topo := copyOf(t, r.topology())
	open, err := r.c.openDemotions(r.ctx, topo)
	if err != nil || len(open) != 1 {
		t.Fatalf("%v %v", open, err)
	}
	var changed, led source.PartitionRef
	for ref := range open[0].parts {
		if changed == (source.PartitionRef{}) {
			changed = ref
		} else if led == (source.PartitionRef{}) {
			led = ref
		}
	}
	for ti := range topo.Topics {
		for pi := range topo.Topics[ti].Partitions {
			x := &topo.Topics[ti].Partitions[pi]
			switch (source.PartitionRef{Topic: topo.Topics[ti].Name, Partition: x.ID}) {
			case led:
				x.Leader = away
			case changed:
				slices.Reverse(x.Replicas)
			}
		}
	}
	again, err := r.c.openDemotions(r.ctx, topo)
	if err != nil || len(again) != 1 {
		t.Fatalf("%v %v", again, err)
	}
	if again[0].Open != open[0].Open-1 || again[0].Held != 1 {
		t.Errorf("open %d held %d, want %d and 1", again[0].Open, again[0].Held, open[0].Open-1)
	}
	// Older than the window: not followed.
	topo.At += awayWindow.Milliseconds() * 2
	if old, _ := r.c.openDemotions(r.ctx, topo); len(old) != 0 {
		t.Errorf("a demotion beyond 30 days is followed: %v", old)
	}
}

// A second demotion does not take as new first replica a broker that an open demotion holds away.
func TestLeadershipAwayHoldsTheBrokersOfAnOpenDemotionOutOfTheNextPlan(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	brokers := r.topology().Brokers
	first, second := brokers[0].ID, brokers[1].ID
	r.finish(r.startJob(actionBody{Kind: actLeaders, Away: []int32{first}}))
	r.c.coll.CollectTopology(r.ctx)
	p := r.plan(actionBody{Kind: actLeaders, Away: []int32{second}})
	v := p.view(t)
	if len(v.Moves)+len(v.Elections) == 0 {
		t.Fatal("the plan does nothing: it proves nothing")
	}
	// Without the hold, the broker would have been taken as first on some partition: the test is about that choice.
	pc, err := r.c.placementOf(r.ctx, r.topology())
	if err != nil {
		t.Fatal(err)
	}
	if free := placement.Demote(pc, []int32{second}, nil); !slices.ContainsFunc(free.Moves, func(m placement.Move) bool { return m.To[0] == first }) {
		t.Fatalf("no partition would go to %d without the hold: the test proves nothing", first)
	}
	for _, m := range v.Moves {
		if m.To[0] == first {
			t.Errorf("%s/%d goes to the broker %d that an open demotion holds away: %v", m.Topic, m.Partition, first, m.To)
		}
	}
	for _, e := range v.Elections {
		if e.To == first {
			t.Errorf("%s/%d is elected to the broker %d that an open demotion holds away", e.Topic, e.Partition, first)
		}
	}
}
