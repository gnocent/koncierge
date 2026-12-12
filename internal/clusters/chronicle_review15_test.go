package clusters

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"koncierge/internal/chronicle"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

type prefixJournal struct{ asked *[]string }

func (p prefixJournal) AuditObjects(_ context.Context, cluster string, subjects []string, _, _ int64) ([]store.AuditEntry, bool, error) {
	*p.asked = append(*p.asked, subjects...)
	return []store.AuditEntry{{ID: 9, Ts: 50, Actor: "alice", Action: "action.topic.config", Target: cluster + "/ord"}}, false, nil
}

// Review 15: an ACL is no neighbour. A prefixed ACL "ord" that covers the topic orders brings no gesture of the topic "ord" to it.
func TestChronicleAnACLNeverBringsTheGesturesOfItsName(t *testing.T) {
	var asked []string
	d := chronicleDeps{
		Others: fakeOthers{}, Journal: prefixJournal{&asked}, Cluster: "c1",
		Topo: &source.Topology{Topics: []source.Topic{{Name: "orders"}}},
	}
	ans, err := buildChronicle(context.Background(), d, chronicle.Object{Kind: chronicle.KindTopic, Name: "orders"}, true, 0, 100, true)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(asked, "ord") {
		t.Errorf("the name of an ACL is no subject of the journal: %v", asked)
	}
	for _, it := range ans.Items {
		if it.Source != "gesture" {
			continue
		}
		t.Errorf("nothing of the topic ord is the chronicle of orders: %+v", it)
	}
}

// Review 15: the merged list of neighbours (topology and links) is bounded, and the answer says when it cut.
func TestChronicleTheMergedNeighboursAreBoundedAndSaid(t *testing.T) {
	conns := map[string][]string{}
	for i := 0; i < chronicle.MaxNear+50; i++ {
		conns[fmt.Sprintf("main/c%03d", i)] = []string{"orders"}
	}
	d := chronicleDeps{Others: fakeOthers{}, Cluster: "c1", Topo: &source.Topology{Topics: []source.Topic{{Name: "orders"}}}, Connectors: conns}
	ans, err := buildChronicle(context.Background(), d, chronicle.Object{Kind: chronicle.KindTopic, Name: "orders"}, true, 0, 100, false)
	if err != nil {
		t.Fatal(err)
	}
	if !ans.Partial || ans.NearMore != 50 {
		t.Errorf("200 kept and the cut said: partial %v, near_more %d", ans.Partial, ans.NearMore)
	}
}
