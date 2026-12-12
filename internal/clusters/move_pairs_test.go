package clusters

import (
	"reflect"
	"testing"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

func TestMovePairsTable(t *testing.T) {
	item := func(topic string, p int32, before, after []int32, bytes int64, state string) store.MoveItem {
		return store.MoveItem{Topic: topic, Partition: p, Before: before, After: after, Bytes: bytes, State: state}
	}
	type pair struct {
		from, to    int32
		parts       int
		bytes, copy int64
		left        int64
		done        bool
	}
	ref := func(topic string, p int32) source.PartitionRef {
		return source.PartitionRef{Topic: topic, Partition: p}
	}
	cases := []struct {
		name    string
		items   []store.MoveItem
		copied  map[source.PartitionRef]int64
		want    []pair
		dropped int
	}{
		{"simple move", []store.MoveItem{item("a", 0, []int32{1, 2}, []int32{1, 3}, 100, store.ItemPending)}, nil,
			[]pair{{2, 3, 1, 100, 0, 100, false}}, 0},
		{"two arrivals share the copy", []store.MoveItem{item("a", 0, []int32{1, 2}, []int32{3, 4}, 100, store.ItemMoving)},
			map[source.PartitionRef]int64{ref("a", 0): 40},
			[]pair{{1, 3, 1, 50, 20, 30, false}, {2, 4, 1, 50, 20, 30, false}}, 0},
		{"factor raised: a new copy", []store.MoveItem{item("a", 0, []int32{1}, []int32{1, 0}, 80, store.ItemPending)}, nil,
			[]pair{{NewCopy, 0, 1, 80, 0, 80, false}}, 0},
		{"factor lowered: nothing to draw, counted", []store.MoveItem{item("a", 0, []int32{1, 2, 3}, []int32{1, 2}, 80, store.ItemPending)}, nil,
			[]pair{}, 1},
		{"one replaced and one dropped", []store.MoveItem{item("a", 0, []int32{1, 2, 3}, []int32{1, 4}, 60, store.ItemPending)}, nil,
			[]pair{{2, 4, 1, 60, 0, 60, false}}, 1},
		{"election alone excluded", []store.MoveItem{item("a", 0, []int32{1, 2}, []int32{2, 1}, 100, store.ItemDone)}, nil,
			[]pair{}, 0},
		{"done, failed and cancelled", []store.MoveItem{
			item("a", 0, []int32{1}, []int32{2}, 100, store.ItemDone),
			item("a", 1, []int32{1}, []int32{2}, 50, store.ItemFailed),
			item("a", 2, []int32{1}, []int32{2}, 30, store.ItemCancelled),
			item("a", 3, []int32{1}, []int32{2}, 20, store.ItemPending),
		}, nil, []pair{{1, 2, 4, 200, 100, 20, false}}, 0},
		{"all done", []store.MoveItem{item("a", 0, []int32{1}, []int32{2}, 100, store.ItemDone), item("b", 0, []int32{1}, []int32{2}, 10, store.ItemDone)}, nil,
			[]pair{{1, 2, 2, 110, 110, 0, true}}, 0},
		{"sorted by source then target", []store.MoveItem{
			item("a", 0, []int32{3}, []int32{1}, 1, store.ItemPending),
			item("a", 1, []int32{2}, []int32{9}, 1, store.ItemPending),
			item("a", 2, []int32{2}, []int32{5}, 1, store.ItemPending),
		}, nil, []pair{{2, 5, 1, 1, 0, 1, false}, {2, 9, 1, 1, 0, 1, false}, {3, 1, 1, 1, 0, 1, false}}, 0},
		{"a copy larger than the partition is capped", []store.MoveItem{item("a", 0, []int32{1}, []int32{2}, 100, store.ItemMoving)},
			map[source.PartitionRef]int64{ref("a", 0): 500}, []pair{{1, 2, 1, 100, 100, 0, false}}, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, dropped := movePairs(c.items, c.copied)
			want := []pair{}
			for _, g := range got {
				want = append(want, pair{g.From, g.To, g.Partitions, g.Bytes, g.Copied, g.Left, g.Done})
			}
			if !reflect.DeepEqual(want, c.want) || dropped != c.dropped {
				t.Fatalf("got %+v dropped %d, want %+v dropped %d", want, dropped, c.want, c.dropped)
			}
		})
	}
}
