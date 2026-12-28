package store

import (
	"context"
	"fmt"
	"testing"
	"time"

	"koncierge/internal/source"
)

// The jobs read for a window are those alive in it, of the cluster: not one that ended days before, not one started after.
func TestMoveJobsNearReadsTheJobsAliveInTheWindow(t *testing.T) {
	ctx := context.Background()
	st, clk := open(t)
	item := []MoveItem{{Topic: "a", Partition: 0, Before: []int32{1}, After: []int32{2}}}
	start := func(cluster string) int64 {
		id, err := st.CreateMoveJob(ctx, MoveJob{Cluster: cluster, Kind: "placement.move", Target: "a", Actor: "alice", Rate: 1}, item)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	old := start("c")
	clk.Advance(time.Minute)
	if err := st.SetMoveState(ctx, old, MoveDone, ""); err != nil {
		t.Fatal(err)
	}
	other := start("other")
	_ = other
	clk.Advance(3 * 24 * time.Hour)
	now := clk.Now().UnixMilli()
	live := start("c")
	clk.Advance(time.Hour)
	later := clk.Now().UnixMilli()

	got, err := st.MoveJobsNear(ctx, "c", now-int64(time.Minute/time.Millisecond), now+60_000)
	if err != nil || len(got) != 1 || got[0].ID != live || got[0].Actor != "alice" {
		t.Fatalf("a change of today: %+v %v", got, err)
	}
	// The job of three days ago is not read for a change of today, and is for one of its own time.
	got, _ = st.MoveJobsNear(ctx, "c", t0.UnixMilli(), t0.UnixMilli()+30_000)
	if len(got) != 1 || got[0].ID != old {
		t.Errorf("a change of three days ago: %+v", got)
	}
	// A job that still runs has no end: it covers what comes after its start.
	if got, _ = st.MoveJobsNear(ctx, "c", later, later+1000); len(got) != 1 || got[0].ID != live {
		t.Errorf("a running job: %+v", got)
	}
	if got, _ = st.MoveJobsNear(ctx, "none", 0, later); len(got) != 0 {
		t.Errorf("another cluster: %+v", got)
	}
}

// A partition is in a job when the job sent it: one it did not reach, or only throttled, is not.
func TestMovedInSaysWhatTheJobSent(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	var items []MoveItem
	for i := range 1000 {
		items = append(items, MoveItem{Topic: fmt.Sprint("t", i%7), Partition: int32(i), Before: []int32{1}, After: []int32{2}})
	}
	id, err := st.CreateMoveJob(ctx, MoveJob{Cluster: "c", Kind: "placement.move", Target: "a", Actor: "alice", Rate: 1}, items)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.MarkMoveItems(ctx, id, items[:600], ReachSent); err != nil {
		t.Fatal(err)
	}
	if err := st.MarkMoveItems(ctx, id, items[600:700], ReachThrottled); err != nil {
		t.Fatal(err)
	}
	var asked []source.PartitionRef
	for _, it := range items {
		asked = append(asked, source.PartitionRef{Topic: it.Topic, Partition: it.Partition})
	}
	asked = append(asked, source.PartitionRef{Topic: "unknown", Partition: 1})
	got, err := st.MovedIn(ctx, id, asked)
	if err != nil || len(got) != 600 {
		t.Fatalf("%d sent, %v", len(got), err)
	}
	if !got[asked[0]] || got[asked[650]] || got[asked[900]] || got[asked[1000]] {
		t.Error("the wrong partitions")
	}
	if got, err := st.MovedIn(ctx, id, nil); err != nil || len(got) != 0 {
		t.Errorf("none asked: %v %v", got, err)
	}
}

// The lists of the throttle of a topic are exactly those of the move: all the replicas before as leaders, the added ones as followers.
func TestThrottleNamesSaysTheExactListsByKey(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	items := []MoveItem{{Topic: "orders", Partition: 0, Before: []int32{1, 2}, After: []int32{1, 3}}}
	id, err := st.CreateMoveJob(ctx, MoveJob{Cluster: "c", Kind: "placement.move", Target: "a", Actor: "alice", Rate: 1}, items)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.MarkMoveItems(ctx, id, items, ReachThrottled); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		follower bool
		brokers  []int32
		want     bool
	}{
		{false, []int32{2, 1}, true},
		{false, []int32{1}, false},
		{false, []int32{1, 2, 3}, false},
		{true, []int32{3}, true},
		{true, []int32{1}, false},
		{true, []int32{1, 3}, false},
	} {
		var named []TopicReplica
		for _, b := range c.brokers {
			named = append(named, TopicReplica{Partition: 0, Broker: b})
		}
		if got, err := st.ThrottleNames(ctx, id, "orders", c.follower, named); err != nil || got != c.want {
			t.Errorf("follower %v, %v: %v %v", c.follower, c.brokers, got, err)
		}
	}
	if got, err := st.ThrottleNames(ctx, id, "orders", false, []TopicReplica{{Partition: 1, Broker: 1}}); err != nil || got {
		t.Errorf("a partition that the job does not copy: %v %v", got, err)
	}
}
