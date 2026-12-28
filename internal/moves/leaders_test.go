package moves

import (
	"fmt"
	"testing"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

func TestLeadersBeforeAndAfter(t *testing.T) {
	topo := &source.Topology{Brokers: []source.Broker{{ID: 1}, {ID: 2}, {ID: 3}},
		Topics: []source.Topic{{Name: "t", Partitions: []source.Partition{{ID: 0, Leader: 2}, {ID: 1, Leader: 1}, {ID: 2, Leader: 1}, {ID: 3, Leader: 1}}}}}
	item := func(p int32, state string, before, after []int32) store.MoveItem {
		return store.MoveItem{Topic: "t", Partition: p, State: state, Before: before, After: after}
	}
	said := func(list []BrokerLeads) string {
		s := ""
		for _, l := range list {
			before := "?"
			if l.Before != nil {
				before = fmt.Sprint(*l.Before)
			}
			s += fmt.Sprintf("%d:%s>%d ", l.Broker, before, l.After)
		}
		return s
	}
	items := []store.MoveItem{
		item(0, store.ItemDone, []int32{1, 2}, []int32{2, 1}),    // done and elected: 1 led it
		item(1, store.ItemPending, []int32{1, 3}, []int32{3, 1}), // left: 3 will lead it
		item(2, store.ItemFailed, []int32{1, 3}, []int32{3, 1}),  // counts in neither
		item(3, store.ItemMoving, []int32{2, 1}, []int32{2, 1}),  // an election left: 2 will lead it
	}
	if got := said(LeadersOf(items, topo)); got != "1:4>1 2:0>2 3:0>1 " {
		t.Errorf("leaders: %s", got)
	}
	items[3] = item(3, store.ItemDone, []int32{1, 2}, []int32{1, 2})
	if got := said(LeadersOf(items, topo)); got != "1:?>2 2:?>1 3:?>1 " {
		t.Errorf("after an election alone: %s", got)
	}
	if LeadersOf(items, nil) != nil {
		t.Error("without a capture")
	}
}
