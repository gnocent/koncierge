package clusters

import (
	"slices"
	"testing"

	"koncierge/internal/placement"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// F3a review 3, 5: the exemption of the undo of a demotion covers the partitions of that demotion while it is open, not those of
// another job (an older demotion with the same away broker, picked one by one).
func TestUndoOfAnotherDemotionIsNotExemptedFromTheGuards(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	away := r.topology().Brokers[0].ID
	r.finish(r.startJob(actionBody{Kind: actLeaders, Away: []int32{away}}))
	r.c.coll.CollectTopology(r.ctx)
	topo := copyOf(t, r.topology())
	open, err := r.c.openDemotions(r.ctx, topo)
	if err != nil || len(open) != 1 {
		t.Fatalf("%v %v", open, err)
	}
	var ref source.PartitionRef
	for k := range open[0].parts {
		ref = k
		break
	}
	var now []int32
	for _, tp := range topo.Topics {
		for _, x := range tp.Partitions {
			if tp.Name == ref.Topic && x.ID == ref.Partition {
				now = slices.Clone(x.Replicas)
			}
		}
	}
	toAway := append([]int32{away}, slices.DeleteFunc(slices.Clone(now), func(b int32) bool { return b == away })...)
	move := []placement.Move{{Topic: ref.Topic, Partition: ref.Partition, From: toAway, To: now}}
	req := jsonOf(t, demoteRequest{Away: []int32{away}})
	// The open demotion itself: exempt. A job of the same kind and away that is not the open one: guarded.
	p := &prepared{}
	if err := r.c.guardBackOpen(r.ctx, store.MoveJob{Kind: actLeaders, ID: open[0].Job, Request: req}, topo, move, false, p); err != nil || len(p.plan.Blockers) != 0 {
		t.Errorf("the open demotion is blocked: %v %+v", err, p.plan.Blockers)
	}
	p = &prepared{}
	if err := r.c.guardBackOpen(r.ctx, store.MoveJob{Kind: actLeaders, ID: open[0].Job + 1000, Request: req}, topo, move, true, p); err != nil || !hasNote(p.plan.Blockers, "undo_first_held") {
		t.Errorf("an older demotion gives the partitions of the open one back: %v %+v", err, p.plan.Blockers)
	}
}

// F3a review 3, 8: an election whose leader is no longer on a broker set aside (it went elsewhere, outside the perimeter) is left
// and counted at the execution, as one whose first replica leads already.
func TestDemoteRunLeavesTheElectionWhoseLeaderLeftTheAwayBrokers(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	away := r.topology().Brokers[0].ID
	electionsOnly(r, away)
	body := actionBody{Kind: actLeaders, Away: []int32{away}}
	seen := r.plan(body)
	v := seen.view(t)
	if v.Elected == 0 || len(v.Elections) == 0 {
		t.Fatal("no election in the plan seen")
	}
	e := v.Elections[0]
	topo := copyOf(t, r.topology())
	for i := range topo.Topics {
		for j := range topo.Topics[i].Partitions {
			x := &topo.Topics[i].Partitions[j]
			if topo.Topics[i].Name != e.Topic || x.ID != e.Partition {
				continue
			}
			for _, id := range x.Replicas {
				if id != away && id != x.Replicas[0] {
					x.Leader = id
				}
			}
			if x.Leader == away || x.Leader == x.Replicas[0] {
				t.Fatalf("no third broker: %+v", x)
			}
		}
	}
	now, _ := replanSeen(t, r, body, seen, topo)
	if now.Elected != v.Elected-1 {
		t.Errorf("seen %d elections, run %d: the one whose leader left is sent", v.Elected, now.Elected)
	}
}

// F3a review 3, 10: what the preview leaves as not ready (undo_not_ready) is never sent at the execution, on any undo.
func TestUndoRunDoesNotSendWhatThePreviewLeftAsNotReady(t *testing.T) {
	r := rigWith(t, openCluster)
	r.c.coll.CollectTopology(r.ctx)
	away := r.topology().Brokers[0].ID
	a := r.startJob(actionBody{Kind: actLeaders, Away: []int32{away}})
	r.finish(a)
	u := r.startJob(actionBody{Kind: actUndo, Job: a})
	r.finish(u)
	r.c.coll.CollectTopology(r.ctx)
	body := actionBody{Kind: actUndo, Job: u}
	seen := r.plan(body)
	topo := copyOf(t, r.topology())
	// The new first replica of one partition (the first of what the undo lays) leaves the ISR after the preview.
	uitems, err := r.server.Store().MoveItems(r.ctx, u, store.ItemDone, 1<<30, 0)
	if err != nil {
		t.Fatal(err)
	}
	var cut source.PartitionRef
	for _, it := range uitems {
		x := partOf(topo, it.Topic, it.Partition)
		if len(it.Before) > 0 && !slices.Equal(it.Before, it.After) && slices.Equal(x.Replicas, it.After) {
			cut = source.PartitionRef{Topic: it.Topic, Partition: it.Partition}
			for i := range topo.Topics {
				for j := range topo.Topics[i].Partitions {
					if y := &topo.Topics[i].Partitions[j]; topo.Topics[i].Name == it.Topic && y.ID == it.Partition {
						y.ISR = slices.DeleteFunc(slices.Clone(y.ISR), func(id int32) bool { return id == it.Before[0] })
					}
				}
			}
			break
		}
	}
	if cut.Topic == "" {
		t.Fatal("no partition to cut")
	}
	out, err := planMoves(r.ctx, r.c, topo, withSeen(body, seen.Fingerprint))
	if err != nil {
		t.Fatal(err)
	}
	res, err := out.run(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	items, err := r.server.Store().MoveItems(r.ctx, res.(map[string]any)["job"].(int64), "", 1<<30, 0)
	if err != nil || len(items) == 0 {
		t.Fatalf("%d items: %v", len(items), err)
	}
	for _, it := range items {
		if (source.PartitionRef{Topic: it.Topic, Partition: it.Partition}) == cut {
			t.Errorf("%s/%d is sent though its new first replica is out of the ISR", cut.Topic, cut.Partition)
		}
	}
}

func withSeen(b actionBody, f string) actionBody { b.seen = f; return b }

func partOf(t *source.Topology, topic string, id int32) source.Partition {
	for _, tp := range t.Topics {
		if tp.Name == topic {
			for _, x := range tp.Partitions {
				if x.ID == id {
					return x
				}
			}
		}
	}
	return source.Partition{}
}
