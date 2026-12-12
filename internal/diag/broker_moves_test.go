package diag

import (
	"testing"

	"koncierge/internal/source"
)

func movesTopo() *source.Topology {
	return &source.Topology{Topics: []source.Topic{{Name: "t", Partitions: []source.Partition{
		{ID: 0, Leader: 1, Replicas: []int32{1, 2, 4}, ISR: []int32{1, 4}, Adding: []int32{2}, Removing: []int32{4}},
		{ID: 1, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1}, Adding: []int32{2}},
		{ID: 2, Leader: 1, Replicas: []int32{1, 3}, ISR: []int32{1, 3}},
	}}}}
}

func TestBrokerMovesInOutAndRate(t *testing.T) {
	now := gapSizes(map[[2]int32]int64{{0, 1}: 1000, {0, 2}: 400, {0, 4}: 1000, {1, 1}: 500, {1, 2}: 100})
	for i := range now {
		now[i].Topic = "t"
	}
	before := gapSizes(map[[2]int32]int64{{0, 2}: 100, {1, 2}: 0})
	for i := range before {
		before[i].Topic = "t"
	}
	got := BrokerMovesOf(movesTopo(), now, before, 50_000, 10_000, 2, 10)
	if got.In != 2 || got.Out != 0 || got.Copied != 500 || got.ToCopy != 1500 || got.Rate == nil || *got.Rate != 10 {
		t.Fatalf("broker 2: %+v", got)
	}
	if got.Items[0].Partition != 0 || got.Items[0].Direction != "in" { // 600 left against 400
		t.Errorf("items: %+v", got.Items)
	}
	out := BrokerMovesOf(movesTopo(), now, nil, 70_000, 0, 4, 10)
	if out.Out != 1 || out.In != 0 || out.Free != 1000 || out.Rate != nil || out.Items[0].Direction != "out" {
		t.Fatalf("broker 4: %+v", out)
	}
	if none := BrokerMovesOf(movesTopo(), now, before, 70_000, 10_000, 3, 10); none.In+none.Out != 0 || len(none.Items) != 0 {
		t.Errorf("broker 3 is not touched: %+v", none)
	}
}

func TestBrokerMovesWithoutSizesSaysUnknown(t *testing.T) {
	got := BrokerMovesOf(movesTopo(), nil, nil, 0, 0, 2, 10)
	if got.In != 2 || got.Copied != 0 || got.ToCopy != 0 || got.Items[0].Copied != -1 || got.Items[0].ToCopy != -1 {
		t.Fatalf("%+v", got)
	}
}
