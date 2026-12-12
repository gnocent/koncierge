package clusters

import (
	"testing"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

type judgeJob struct {
	active bool
	ended  int64
	away   []int32
	items  []store.MoveItem
}

type judgeWant struct {
	open  bool
	parts int
	held  int
}

// F3a review 2, N1 to N4: whether a demotion is open, judged from its items and the capture only (pure), the latest job first.
func TestJudgeDemotionTable(t *testing.T) {
	p0 := source.PartitionRef{Topic: "t", Partition: 0}
	p1 := source.PartitionRef{Topic: "t", Partition: 1}
	re := func(ref source.PartitionRef, st string, before, after []int32) store.MoveItem {
		return store.MoveItem{Topic: ref.Topic, Partition: ref.Partition, State: st, Before: before, After: after}
	}
	part := func(leader int32, replicas ...int32) source.Partition {
		return source.Partition{ID: 0, Leader: leader, Replicas: replicas}
	}
	cases := []struct {
		name string
		at   int64
		now  map[source.PartitionRef]source.Partition
		jobs []judgeJob // the latest first
		want []judgeWant
	}{
		{"complete demotion, laid", 100, map[source.PartitionRef]source.Partition{p0: part(2, 2, 1, 3)},
			[]judgeJob{{ended: 50, away: []int32{1}, items: []store.MoveItem{re(p0, store.ItemDone, []int32{1, 2, 3}, []int32{2, 1, 3})}}},
			[]judgeWant{{true, 1, 0}}},
		{"complete demotion, given back", 100, map[source.PartitionRef]source.Partition{p0: part(1, 1, 2, 3)},
			[]judgeJob{{ended: 50, away: []int32{1}, items: []store.MoveItem{re(p0, store.ItemDone, []int32{1, 2, 3}, []int32{2, 1, 3})}}},
			[]judgeWant{{false, 0, 0}}},
		{"election alone, then given back, then demotion of 2", 100, map[source.PartitionRef]source.Partition{p0: part(1, 1, 2, 3)},
			[]judgeJob{
				{ended: 90, away: []int32{2}, items: []store.MoveItem{re(p0, store.ItemDone, []int32{1, 2, 3}, []int32{1, 2, 3})}},
				{ended: 50, away: []int32{1}, items: []store.MoveItem{re(p0, store.ItemDone, []int32{2, 1, 3}, []int32{2, 1, 3})}},
			},
			[]judgeWant{{false, 0, 0}, {false, 0, 0}}},
		{"election alone claims nothing: the older demotion stays its own", 100, map[source.PartitionRef]source.Partition{p0: part(1, 2, 1, 3)},
			[]judgeJob{
				{ended: 90, away: []int32{1}, items: []store.MoveItem{re(p0, store.ItemDone, []int32{2, 1, 3}, []int32{2, 1, 3})}},
				{ended: 50, away: []int32{1}, items: []store.MoveItem{re(p0, store.ItemDone, []int32{1, 2, 3}, []int32{2, 1, 3})}},
			},
			[]judgeWant{{false, 0, 0}, {true, 1, 1}}},
		{"cancelled before the first lot", 100, map[source.PartitionRef]source.Partition{p0: part(1, 1, 2, 3)},
			[]judgeJob{{ended: 50, away: []int32{1}, items: []store.MoveItem{re(p0, store.ItemPending, []int32{1, 2, 3}, []int32{2, 1, 3})}}},
			[]judgeWant{{false, 0, 0}}},
		{"cancelled half way, resumed by an election, then given back", 100, map[source.PartitionRef]source.Partition{p0: part(1, 1, 2, 3), p1: part(1, 1, 2, 3)},
			[]judgeJob{
				{ended: 90, away: []int32{1}, items: []store.MoveItem{re(p0, store.ItemDone, []int32{2, 1, 3}, []int32{2, 1, 3}), re(p1, store.ItemDone, []int32{2, 1, 3}, []int32{2, 1, 3})}},
				{ended: 50, away: []int32{1}, items: []store.MoveItem{re(p0, store.ItemDone, []int32{1, 2, 3}, []int32{2, 1, 3}), re(p1, store.ItemPending, []int32{1, 2, 3}, []int32{2, 1, 3})}},
			},
			[]judgeWant{{false, 0, 0}, {false, 0, 0}}},
		{"cancelled half way, resumed by an election, not given back: the leaders are held", 100, map[source.PartitionRef]source.Partition{p0: part(1, 2, 1, 3), p1: part(1, 1, 2, 3)},
			[]judgeJob{
				{ended: 90, away: []int32{1}, items: []store.MoveItem{re(p0, store.ItemDone, []int32{2, 1, 3}, []int32{2, 1, 3}), re(p1, store.ItemDone, []int32{2, 1, 3}, []int32{2, 1, 3})}},
				{ended: 50, away: []int32{1}, items: []store.MoveItem{re(p0, store.ItemDone, []int32{1, 2, 3}, []int32{2, 1, 3}), re(p1, store.ItemPending, []int32{1, 2, 3}, []int32{2, 1, 3})}},
			},
			[]judgeWant{{false, 0, 0}, {true, 1, 2}}},
		{"ten failures, then given back", 100, map[source.PartitionRef]source.Partition{p0: part(1, 1, 2, 3)},
			[]judgeJob{{ended: 50, away: []int32{1}, items: []store.MoveItem{re(p0, store.ItemFailed, []int32{1, 2, 3}, []int32{2, 1, 3})}}},
			[]judgeWant{{false, 0, 0}}},
		{"active job: its failed item is held", 100, map[source.PartitionRef]source.Partition{p0: part(1, 1, 2, 3)},
			[]judgeJob{{active: true, away: []int32{1}, items: []store.MoveItem{re(p0, store.ItemFailed, []int32{1, 2, 3}, []int32{2, 1, 3})}}},
			[]judgeWant{{true, 0, 1}}},
		{"late capture: a done item counts as held, not 0", 40, map[source.PartitionRef]source.Partition{p0: part(1, 1, 2, 3)},
			[]judgeJob{{ended: 50, away: []int32{1}, items: []store.MoveItem{re(p0, store.ItemDone, []int32{1, 2, 3}, []int32{2, 1, 3})}}},
			[]judgeWant{{true, 1, 1}}},
		// F3a review 3, 1, 4, 6, 7, 9.
		{"r3-1: cancelled after a lot, the failed and cancelled items still led by the away broker are held", 100, map[source.PartitionRef]source.Partition{p0: part(2, 2, 1, 3), p1: part(1, 1, 2, 3)},
			[]judgeJob{{ended: 50, away: []int32{1}, items: []store.MoveItem{re(p0, store.ItemDone, []int32{1, 2, 3}, []int32{2, 1, 3}), re(p1, store.ItemCancelled, []int32{1, 2, 3}, []int32{2, 1, 3})}}},
			[]judgeWant{{true, 1, 1}}},
		{"r3-7: failures whose leaders are gone (taken by another job): nothing held", 100, map[source.PartitionRef]source.Partition{p0: part(2, 2, 1, 3), p1: part(2, 2, 1, 3)},
			[]judgeJob{{ended: 50, away: []int32{1}, items: []store.MoveItem{re(p0, store.ItemDone, []int32{1, 2, 3}, []int32{2, 1, 3}), re(p1, store.ItemFailed, []int32{1, 2, 3}, []int32{2, 1, 3})}}},
			[]judgeWant{{true, 1, 0}}},
		{"r4: elections alone that did not take do not open the demotion (nothing to give back)", 100, map[source.PartitionRef]source.Partition{p0: part(1, 2, 1, 3)},
			[]judgeJob{{ended: 50, away: []int32{1}, items: []store.MoveItem{re(p0, store.ItemDone, []int32{2, 1, 3}, []int32{2, 1, 3})}}},
			[]judgeWant{{false, 0, 0}}},
		{"r3-4: elections alone that took close the demotion", 100, map[source.PartitionRef]source.Partition{p0: part(2, 2, 1, 3)},
			[]judgeJob{{ended: 50, away: []int32{1}, items: []store.MoveItem{re(p0, store.ItemDone, []int32{2, 1, 3}, []int32{2, 1, 3})}}},
			[]judgeWant{{false, 0, 0}}},
		{"r4-2: open by an active job, the failed and pending items are held with the election", 100, map[source.PartitionRef]source.Partition{p0: part(1, 1, 2, 3), p1: part(1, 2, 1, 3)},
			[]judgeJob{{active: true, away: []int32{1}, items: []store.MoveItem{re(p0, store.ItemPending, []int32{1, 2, 3}, []int32{2, 1, 3}), re(p1, store.ItemDone, []int32{2, 1, 3}, []int32{2, 1, 3})}}},
			[]judgeWant{{true, 0, 2}}},
		{"r4-4: an election on a partition given back (the away broker is first) is not held", 100, map[source.PartitionRef]source.Partition{p0: part(1, 1, 2, 3), p1: part(1, 1, 2, 3)},
			[]judgeJob{{active: true, away: []int32{1}, items: []store.MoveItem{re(p0, store.ItemDone, []int32{1, 2, 3}, []int32{1, 2, 3}), re(p1, store.ItemPending, []int32{1, 2, 3}, []int32{2, 1, 3})}}},
			[]judgeWant{{true, 0, 1}}},
		{"r3-6: active job, a done item whose capture still shows Before is late", 100, map[source.PartitionRef]source.Partition{p0: part(1, 1, 2, 3)},
			[]judgeJob{{active: true, away: []int32{1}, items: []store.MoveItem{re(p0, store.ItemDone, []int32{1, 2, 3}, []int32{2, 1, 3})}}},
			[]judgeWant{{true, 1, 1}}},
		{"r3-9: a partition led by a broker that is not away is not counted by the first job, the next one counts it", 100, map[source.PartitionRef]source.Partition{p0: part(1, 2, 3, 1)},
			[]judgeJob{
				{active: true, away: []int32{3}, items: []store.MoveItem{re(p0, store.ItemDone, []int32{2, 3, 1}, []int32{2, 3, 1})}},
				{ended: 50, away: []int32{1}, items: []store.MoveItem{re(p0, store.ItemDone, []int32{1, 2, 3}, []int32{2, 3, 1})}},
			},
			[]judgeWant{{true, 0, 0}, {true, 1, 1}}},
		{"two demotions in a row on the same partition: the latest owns it", 100, map[source.PartitionRef]source.Partition{p0: part(3, 3, 2, 1)},
			[]judgeJob{
				{ended: 90, away: []int32{2}, items: []store.MoveItem{re(p0, store.ItemDone, []int32{2, 1, 3}, []int32{3, 2, 1})}},
				{ended: 50, away: []int32{1}, items: []store.MoveItem{re(p0, store.ItemDone, []int32{1, 2, 3}, []int32{2, 1, 3})}},
			},
			[]judgeWant{{true, 1, 0}, {false, 0, 0}}},
	}
	for _, tc := range cases {
		claimed, counted := map[source.PartitionRef]bool{}, map[source.PartitionRef]bool{}
		for i, j := range tc.jobs {
			parts, held, open := judgeDemotion(j.active, j.ended, tc.at, j.away, j.items, tc.now, claimed, counted)
			if got := (judgeWant{open, len(parts), held}); got != tc.want[i] {
				t.Errorf("%s, job %d: got %+v, want %+v", tc.name, i, got, tc.want[i])
			}
		}
	}
}
