package clusters

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"koncierge/internal/chronicle"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// D4a web review 2, 16, 19, 11: a hole is served with source "gap", every element has a key unique over the window, an ACL
// that covers the object is on its line with what it covers, and the neighbours say the date of the state they come from.
func TestChronicleReviewD4aServedFields(t *testing.T) {
	acl := json.RawMessage(`{"resource_type":"topic","resource_name":"ord","pattern":"prefixed"}`)
	h := &wholeHistory{events: []store.Event{
		{ID: 1, Week: "2027-W01", TsLo: 500, TsHi: 900, Type: store.EvCollectionGap},
		{ID: 1, Week: "2027-W02", TsLo: 950, TsHi: 950, Type: store.EvTopicConfigChanged, Subject: "orders"},
		{ID: 1, Week: "2027-W03", TsLo: 960, TsHi: 960, Type: store.EvACLAdded, Subject: "ord", Details: acl},
	}}
	d := chronicleDeps{Hist: h, Others: fakeOthers{}, Cluster: "c1", Interval: time.Millisecond, SeenUntil: 5000}
	ans, err := buildChronicle(context.Background(), d, chronicle.Object{Kind: chronicle.KindTopic, Name: "orders"}, false, 0, 1000, false)
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]bool{}
	ans.Items = slices.DeleteFunc(ans.Items, func(it chronicle.Item) bool { return it.Source != "event" && it.Source != "gap" })
	if len(ans.Items) != 3 {
		t.Fatalf("items: %+v", ans.Items)
	}
	var gap, aclOK bool
	for _, it := range ans.Items {
		if keys[it.Key] || it.Key == "" {
			t.Errorf("key not unique: %+v", it)
		}
		keys[it.Key] = true
		gap = gap || it.Source == "gap" && it.Relation == RelGap
		if it.Type == store.EvACLAdded {
			aclOK = it.Object.Kind == chronicle.KindTopic && it.Object.Name == "orders" && it.Relation == chronicle.RelSelf && it.Covers == "topic ord* (prefixed)"
		}
	}
	if !gap || !aclOK {
		t.Errorf("gap=%v acl=%v items=%+v", gap, aclOK, ans.Items)
	}
}

func TestChronicleReviewD4aNeighboursSayTheirDate(t *testing.T) {
	d := chronicleDeps{Others: fakeOthers{}, Cluster: "c1", Interval: time.Minute, Topo: topoWithAt(10 * 60_000)}
	ans, err := buildChronicle(context.Background(), d, chronicle.Object{Kind: chronicle.KindCluster}, true, 0, 1000, false)
	if err != nil || ans.NearAt != 10*60_000 || !ans.NearToday {
		t.Fatalf("%+v %v", ans, err)
	}
	ans, _ = buildChronicle(context.Background(), d, chronicle.Object{Kind: chronicle.KindCluster}, true, 0, 10*60_000, false)
	if ans.NearToday {
		t.Errorf("a window that ends at the capture: %+v", ans)
	}
}

func TestCollectionOfSaysLate(t *testing.T) {
	m := time.Minute
	if c := collectionOf(0, m, 9); c.State != "none" {
		t.Error(c)
	}
	if c := collectionOf(1000, m, 1000+m.Milliseconds()); c.State != "ok" || c.LastSeen != 1000 {
		t.Error(c)
	}
	if c := collectionOf(1000, m, 1000+3*m.Milliseconds()); c.State != "late" || c.LastSeen != 1000 {
		t.Error(c)
	}
}

func topoWithAt(at int64) *source.Topology { return &source.Topology{At: at} }
