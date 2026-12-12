package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"koncierge/internal/clock"
)

// How far a job went with a partition is kept: nothing, the throttle of its topic written, its
// move sent. It is the job's own, and the API does not show it.
func TestHowFarAJobWentWithAPartitionIsKept(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	items := []MoveItem{
		{Topic: "a", Partition: 0, Before: []int32{1}, After: []int32{2}},
		{Topic: "a", Partition: 1, Before: []int32{1}, After: []int32{2}},
		{Topic: "b", Partition: 0, Before: []int32{1}, After: []int32{2}},
	}
	id, err := st.CreateMoveJob(ctx, MoveJob{Cluster: "c", Kind: "placement.move", Target: "a", Actor: "alice", Rate: 1}, items)
	if err != nil {
		t.Fatal(err)
	}
	reached := func() map[string]int {
		t.Helper()
		got, err := st.MoveItems(ctx, id, "", 10, 0)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]int{}
		for _, it := range got {
			out[it.Topic+"/"+string(rune('0'+it.Partition))] = it.Reached
		}
		return out
	}
	if got := reached(); got["a/0"] != ReachNone || got["a/1"] != ReachNone || got["b/0"] != ReachNone {
		t.Fatalf("at the start: %v", got)
	}
	if err := st.MarkMoveItems(ctx, id, items[:2], ReachThrottled); err != nil {
		t.Fatal(err)
	}
	if err := st.MarkMoveItems(ctx, id, items[:1], ReachSent); err != nil {
		t.Fatal(err)
	}
	if got := reached(); got["a/0"] != ReachSent || got["a/1"] != ReachThrottled || got["b/0"] != ReachNone {
		t.Errorf("marked: %v", got)
	}
	// A state change leaves it alone.
	if err := st.SetMoveItems(ctx, id, items[:1], ItemMoving); err != nil {
		t.Fatal(err)
	}
	if got := reached(); got["a/0"] != ReachSent {
		t.Errorf("after a change of state: %v", got)
	}
}

// A database of before has no memory of how far its jobs went: they are taken to have gone all
// the way, as they were treated, the throttle of every topic taken off and every partition
// not noted as sent cancelled if it moves.
func TestAMoveDatabaseOfBeforeIsTakenToHaveGoneAllTheWay(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "meta.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	step := -1
	for i, s := range metaSchema {
		if strings.Contains(s, "ALTER TABLE move_item ADD COLUMN reached") {
			step = i
		}
	}
	if step < 0 {
		t.Fatal("no step of the schema adds the column of how far a job went")
	}
	if err := Migrate(ctx, db, metaSchema[:step]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO move_job(id, cluster, kind, target, actor, state, rate, brokers, low_isr, created, updated) VALUES (3, 'c', 'placement.move', 't', 'x', 'paused', 1, '[]', '[]', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO move_item(job, topic, partition, before, after, bytes, state) VALUES (3, 't', 0, '[1]', '[2]', 5, 'pending'), (3, 't', 1, '[1]', '[2]', 5, 'moving')`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	st, err := Open(ctx, dir, clock.NewManual(t0))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	items, err := st.MoveItems(ctx, 3, "", 10, 0)
	if err != nil || len(items) != 2 || items[0].Reached != ReachSent || items[1].Reached != ReachSent {
		t.Errorf("items: %+v %v", items, err)
	}
}

// A base of before the step migrates: the jobs read 5 moves at once and no detail of a pause.
func TestAMoveDatabaseOfBeforeF1bReadsFiveAtOnceAndNoDetail(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "meta.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	step := -1
	for i, s := range metaSchema {
		if strings.Contains(s, "ALTER TABLE move_job ADD COLUMN per_broker") {
			step = i
		}
	}
	if step < 0 {
		t.Fatal("no step of the schema adds the column per_broker")
	}
	if err := Migrate(ctx, db, metaSchema[:step]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO move_job(id, cluster, kind, target, actor, state, rate, brokers, low_isr, created, updated) VALUES (4, 'c', 'placement.move', 't', 'x', 'paused', 1, '[]', '[]', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	st, err := Open(ctx, dir, clock.NewManual(t0))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	j, err := st.MoveJobByID(ctx, "c", 4)
	if err != nil || j.PerBroker != 5 || j.PauseDetail != nil {
		t.Errorf("job: %+v %v", j, err)
	}
}

// What caused a pause is kept with it, and a change of reason without detail erases it.
func TestThePauseDetailIsKeptAndErasedByTheNextReason(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	id, err := st.CreateMoveJob(ctx, MoveJob{Cluster: "c", Kind: "placement.move", Target: "a", Actor: "alice", Rate: 1},
		[]MoveItem{{Topic: "a", Partition: 0, Before: []int32{1}, After: []int32{2}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetMovePerBroker(ctx, id, 2); err != nil {
		t.Fatal(err)
	}
	if err := st.SetMovePause(ctx, id, MovePaused, "under_min_isr:3", []byte(`{"total":3}`)); err != nil {
		t.Fatal(err)
	}
	j, _ := st.MoveJobByID(ctx, "c", id)
	if j.PerBroker != 2 || string(j.PauseDetail) != `{"total":3}` || j.Reason != "under_min_isr:3" {
		t.Fatalf("paused: %+v", j)
	}
	if err := st.SetMoveState(ctx, id, MovePaused, "operator"); err != nil {
		t.Fatal(err)
	}
	if j, _ = st.MoveJobByID(ctx, "c", id); j.PauseDetail != nil || j.PerBroker != 2 {
		t.Errorf("after another reason: %+v", j)
	}
}
