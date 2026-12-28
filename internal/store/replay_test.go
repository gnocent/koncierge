package store

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
)

// A replay and its partitions are kept, with what Kafka acknowledged of each; the
// totals follow; a cluster has one at a time, and another starts once it is over.
func TestAReplayIsKept(t *testing.T) {
	ctx := context.Background()
	st, clk := open(t)
	items := []ReplayItem{
		{Partition: 0, From: 5, Until: 15, Messages: 4, Bytes: 40},
		{Partition: 2, From: 0, Until: 30, Messages: 20, Bytes: 200},
	}
	spec := ReplaySpec{Key: "abc", Value: "x", Keep: true}
	id, err := st.CreateReplayJob(ctx, ReplayJob{Cluster: "a", Actor: "alice", Source: "in", Target: "out", Spec: spec}, items)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateReplayJob(ctx, ReplayJob{Cluster: "a", Source: "in", Target: "out"}, items); !errors.Is(err, ErrReplayRunning) {
		t.Fatalf("a second one: %v", err)
	}
	// Another cluster has its own.
	other, err := st.CreateReplayJob(ctx, ReplayJob{Cluster: "b", Source: "in", Target: "out"}, items[:1])
	if err != nil {
		t.Fatal(err)
	}

	j, err := st.ReplayJobByID(ctx, "a", id)
	if err != nil {
		t.Fatal(err)
	}
	if j.State != ReplayRunning || j.Actor != "alice" || j.Spec != spec || j.Source != "in" || j.Target != "out" || j.Created != t0.UnixMilli() ||
		j.Partitions != 2 || j.PartitionsDone != 0 || j.Messages != 24 || j.Bytes != 240 || j.DoneMessages != 0 || !j.Active() {
		t.Fatalf("job: %+v", j)
	}
	if _, err := st.ReplayJobByID(ctx, "b", id); !errors.Is(err, ErrNotFound) {
		t.Errorf("a job of another cluster: %v", err)
	}
	got, err := st.ReplayItems(ctx, id, 10, 0)
	if err != nil || len(got) != 2 || got[0].Next != 5 || got[1].Next != 0 || got[0].Finished() {
		t.Fatalf("items: %+v %v", got, err)
	}

	clk.Advance(time.Minute)
	if err := st.SetReplayProgress(ctx, id, 0, 15, 4, 40); err != nil {
		t.Fatal(err)
	}
	if err := st.SetReplayProgress(ctx, id, 2, 10, 7, 70); err != nil {
		t.Fatal(err)
	}
	j, _ = st.ReplayJobByID(ctx, "a", id)
	if j.PartitionsDone != 1 || j.DoneMessages != 11 || j.DoneBytes != 110 || j.Updated != t0.Add(time.Minute).UnixMilli() {
		t.Fatalf("after two lots: %+v", j)
	}
	active, err := st.ActiveReplayJob(ctx, "a")
	if err != nil || active == nil || active.ID != id {
		t.Fatalf("active: %+v %v", active, err)
	}

	if err := st.SetReplayState(ctx, id, ReplayPaused, "restart"); err != nil {
		t.Fatal(err)
	}
	if j, _ = st.ReplayJobByID(ctx, "a", id); j.State != ReplayPaused || j.Reason != "restart" || !j.Active() || j.Ended != 0 {
		t.Fatalf("paused: %+v", j)
	}
	if _, err := st.CreateReplayJob(ctx, ReplayJob{Cluster: "a"}, items); !errors.Is(err, ErrReplayRunning) {
		t.Errorf("a paused job still holds the cluster: %v", err)
	}
	if err := st.SetReplayState(ctx, id, ReplayCancelled, ""); err != nil {
		t.Fatal(err)
	}
	if j, _ = st.ReplayJobByID(ctx, "a", id); j.State != ReplayCancelled || j.Active() || j.Ended == 0 {
		t.Fatalf("cancelled: %+v", j)
	}
	if active, _ = st.ActiveReplayJob(ctx, "a"); active != nil {
		t.Errorf("a job over is active: %+v", active)
	}
	second, err := st.CreateReplayJob(ctx, ReplayJob{Cluster: "a", Source: "in", Target: "out"}, items[:1])
	if err != nil || second == id {
		t.Fatalf("after the end: %d %v", second, err)
	}
	list, err := st.ReplayJobs(ctx, "a", 10)
	if err != nil || len(list) != 2 || list[0].ID != second || list[1].ID != id || list[1].DoneMessages != 11 {
		t.Fatalf("list: %+v %v", list, err)
	}
	if o, _ := st.ReplayJobByID(ctx, "b", other); o.State != ReplayRunning {
		t.Errorf("the other cluster: %+v", o)
	}
}

// What the retention took from a replay is counted by partition and in the total, and the
// position moves up to the start of the log.
func TestWhatTheRetentionTookFromAReplayIsCounted(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	id, err := st.CreateReplayJob(ctx, ReplayJob{Cluster: "a", Source: "in", Target: "out", Spec: ReplaySpec{Limit: 50}},
		[]ReplayItem{{Partition: 0, From: 0, Until: 30, Messages: 30}, {Partition: 1, From: 0, Until: 30, Messages: 30}})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetReplayLost(ctx, id, 1, 12, 12); err != nil {
		t.Fatal(err)
	}
	if err := st.SetReplayLost(ctx, id, 1, 20, 8); err != nil {
		t.Fatal(err)
	}
	j, _ := st.ReplayJobByID(ctx, "a", id)
	items, _ := st.ReplayItems(ctx, id, 10, 0)
	if j.Lost != 20 || j.Spec.Limit != 50 || items[0].Lost != 0 || items[1].Lost != 20 || items[1].Next != 20 || items[1].DoneMessages != 0 {
		t.Errorf("job %+v, items %+v", j, items)
	}
}

// A database that has the tables of the replays of before (with their column of silences)
// opens, keeps its jobs, and gains the count of what the retention took.
func TestAReplayDatabaseOfBeforeGainsTheCountOfWhatTheRetentionTook(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "meta.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	// The step that drops the silences, whatever steps follow it.
	last := slices.IndexFunc(metaSchema, func(step string) bool { return strings.Contains(step, "DROP COLUMN silent") })
	if last < 0 {
		t.Fatal("no step of the schema drops the silences")
	}
	if err := Migrate(ctx, db, metaSchema[:last]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO replay_job(id, cluster, actor, source, target, spec, state, created, updated) VALUES (7, 'a', 'x', 'in', 'out', '{"keep_partitions":true}', 'paused', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO replay_item(job, partition, from_offset, until_offset, next_offset, messages, bytes, silent) VALUES (7, 0, 0, 10, 4, 10, 100, 1)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	st, err := Open(ctx, dir, clock.NewManual(t0))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	items, err := st.ReplayItems(ctx, 7, 10, 0)
	if err != nil || len(items) != 1 || items[0].Next != 4 || items[0].Lost != 0 || items[0].Messages != 10 {
		t.Errorf("items: %+v %v", items, err)
	}
	if j, err := st.ReplayJobByID(ctx, "a", 7); err != nil || j.State != ReplayPaused || j.Lost != 0 {
		t.Errorf("job: %+v %v", j, err)
	}
}

// The cluster that a replay writes to is kept with the job, and a job of before has none: it
// wrote to its own cluster.
func TestAReplayKeepsTheClusterItWritesTo(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "meta.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	step := slices.IndexFunc(metaSchema, func(s string) bool { return strings.Contains(s, "target_cluster") })
	if step < 0 {
		t.Fatal("no step adds the cluster of the target")
	}
	if err := Migrate(ctx, db, metaSchema[:step]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO replay_job(id, cluster, actor, source, target, spec, state, created, updated) VALUES (7, 'a', 'x', 'in', 'out', '{"keep_partitions":true}', 'done', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	st, err := Open(ctx, dir, clock.NewManual(t0))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if j, err := st.ReplayJobByID(ctx, "a", 7); err != nil || j.TargetCluster != "" || j.State != ReplayDone {
		t.Errorf("job of before: %+v %v", j, err)
	}
	id, err := st.CreateReplayJob(ctx, ReplayJob{Cluster: "a", Actor: "x", Source: "in", Target: "out", TargetCluster: "b"}, []ReplayItem{{Partition: 0, Until: 3, Messages: 3}})
	if err != nil {
		t.Fatal(err)
	}
	j, err := st.ReplayJobByID(ctx, "a", id)
	if err != nil || j.TargetCluster != "b" {
		t.Fatalf("job: %+v %v", j, err)
	}
	if act, err := st.ActiveReplayJob(ctx, "a"); err != nil || act == nil || act.TargetCluster != "b" {
		t.Errorf("active: %+v %v", act, err)
	}
	// Listed under the cluster of the source, not under the target's.
	if jobs, _ := st.ReplayJobs(ctx, "b", 10); len(jobs) != 0 {
		t.Errorf("listed under the target: %+v", jobs)
	}
	if jobs, _ := st.ReplayJobs(ctx, "a", 10); len(jobs) != 2 || jobs[0].TargetCluster != "b" {
		t.Errorf("listed: %+v", jobs)
	}
}

// A finished partition that the retention cut short leaves nothing to produce.
func TestWhatIsLeftOfAReplayLeavesTheFinishedPartitionsOut(t *testing.T) {
	ctx := context.Background()
	s, err := Open(ctx, t.TempDir(), clock.NewManual(time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	id, err := s.CreateReplayJob(ctx, ReplayJob{Cluster: "c", Source: "in", Target: "out"}, []ReplayItem{
		{Partition: 0, Until: 100, Messages: 100}, {Partition: 1, Until: 50, Messages: 50}})
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(s.SetReplayProgress(ctx, id, 0, 100, 60, 1), s.SetReplayProgress(ctx, id, 1, 20, 20, 1)); err != nil {
		t.Fatal(err)
	}
	j, err := s.ReplayJobByID(ctx, "c", id)
	if err != nil || j.LeftMessages != 30 || j.Filtered {
		t.Errorf("job: %+v %v", j, err)
	}
}
