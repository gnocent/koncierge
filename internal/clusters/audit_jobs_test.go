package clusters

import (
	"context"
	"fmt"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// countingJobs counts what the tie asks of the store.
type countingJobs struct {
	r          JobReader
	near, sent int
}

func (c *countingJobs) MoveJobsNear(ctx context.Context, cluster string, from, to int64) ([]store.MoveJob, error) {
	c.near++
	return c.r.MoveJobsNear(ctx, cluster, from, to)
}

func (c *countingJobs) MovedIn(ctx context.Context, job int64, refs []source.PartitionRef) (map[source.PartitionRef]bool, error) {
	c.sent++
	return c.r.MovedIn(ctx, job, refs)
}

func replicasChange(id string, partition int, at time.Time) Change {
	ts := at.UnixMilli()
	return Change{ID: id, Cluster: "atelier", Event: store.Event{ID: 1, TsLo: ts - 20_000, TsHi: ts, Type: store.EvReplicasChanged, Subject: fmt.Sprintf("orders/%d", partition)}}
}

// A change of replicas is tied to the job that sent the partition while it was alive; a page of 50 changes of one job reads the
// store twice; one made an hour after the end, on a partition the job did not send, or of another cluster, is tied to none.
func TestMatchMoveJobsTiesTheChangesOfReplicasToTheJobThatSentThePartition(t *testing.T) {
	ctx := context.Background()
	base := time.UnixMilli(2_000_000_000)
	clk := clock.NewManual(base)
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var items []store.MoveItem
	for i := range 60 {
		items = append(items, store.MoveItem{Topic: "orders", Partition: int32(i), Before: []int32{1}, After: []int32{2}})
	}
	id, err := st.CreateMoveJob(ctx, store.MoveJob{Cluster: "atelier", Kind: "placement.rebalance", Target: "atelier", Actor: "m.leroy", Rate: 1}, items)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.MarkMoveItems(ctx, id, items[:55], store.ReachSent); err != nil {
		t.Fatal(err)
	}
	clk.Advance(30 * time.Minute)
	if err := st.SetMoveState(ctx, id, store.MoveDone, ""); err != nil {
		t.Fatal(err)
	}
	end := clk.Now()
	interval := func(string) time.Duration { return 30 * time.Second }
	rd := &countingJobs{r: st}

	var page []Change
	for i := range 50 {
		page = append(page, replicasChange(fmt.Sprintf("atelier/w/%d", i), i, base.Add(time.Duration(i+1)*20*time.Second)))
	}
	got, err := MatchMoveJobs(ctx, rd, page, interval)
	if err != nil || len(got) != 50 {
		t.Fatalf("%d tied: %v", len(got), err)
	}
	if j := got["atelier/w/7"]; j.ID != id || j.Kind != "placement.rebalance" || j.Actor != "m.leroy" {
		t.Errorf("job: %+v", j)
	}
	if rd.near != 1 || rd.sent != 1 {
		t.Errorf("%d reads of the jobs and %d of the partitions for 50 changes of one job, want 1 and 1", rd.near, rd.sent)
	}

	other := []Change{
		replicasChange("late", 3, end.Add(time.Hour)),          // an hour after the end
		replicasChange("untouched", 58, base.Add(time.Minute)), // a partition the job did not send (55 to 59)
		replicasChange("unknown", 3, base.Add(-time.Hour)),     // before the job
		{ID: "elsewhere", Cluster: "other", Event: store.Event{TsLo: base.UnixMilli(), TsHi: base.UnixMilli() + 1000, Type: store.EvReplicasChanged, Subject: "orders/3"}},
		{ID: "topic", Cluster: "atelier", Event: store.Event{TsLo: base.UnixMilli(), TsHi: base.UnixMilli() + 1000, Type: store.EvTopicCreated, Subject: "orders"}},
		replicasChange("slack", 4, end.Add(time.Minute)), // just after the end: within a capture interval and a minute
	}
	got, err = MatchMoveJobs(ctx, rd, other, interval)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got["slack"].ID != id {
		t.Errorf("tied: %v, want only the one just after the end", got)
	}
}

// Two jobs could explain it: the later one.
func TestMatchMoveJobsTakesTheLaterOfTwoJobs(t *testing.T) {
	ctx := context.Background()
	base := time.UnixMilli(2_000_000_000)
	clk := clock.NewManual(base)
	st, err := store.Open(ctx, t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	item := []store.MoveItem{{Topic: "orders", Partition: 3, Before: []int32{1}, After: []int32{2}}}
	var last int64
	for range 2 {
		id, err := st.CreateMoveJob(ctx, store.MoveJob{Cluster: "atelier", Kind: "placement.move", Target: "orders", Actor: "x", Rate: 1}, item)
		if err != nil {
			t.Fatal(err)
		}
		if err := st.MarkMoveItems(ctx, id, item, store.ReachSent); err != nil {
			t.Fatal(err)
		}
		last = id
		clk.Advance(time.Minute)
		if err := st.SetMoveState(ctx, id, store.MoveDone, ""); err != nil {
			t.Fatal(err)
		}
	}
	got, err := MatchMoveJobs(ctx, st, []Change{replicasChange("c", 3, base.Add(30*time.Second))}, func(string) time.Duration { return 30 * time.Second })
	if err != nil || got["c"].ID != last {
		t.Errorf("%v %v, want job %d", got, err, last)
	}
}
