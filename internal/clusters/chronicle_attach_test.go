package clusters

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"koncierge/internal/chronicle"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

type attachOthers struct{}

func (attachOthers) EpisodesBetween(context.Context, []string, int64, int64) ([]store.Episode, error) {
	return []store.Episode{{ID: 1, Subject: "orders"}, {ID: 2, Subject: "orders-value"}, {ID: 3, Subject: "ord"}}, nil
}
func (attachOthers) Operations(context.Context, string, int64, int64) ([]store.Operation, error) {
	sc, _ := json.Marshal(map[string]any{"brokers": []int{4}})
	return []store.Operation{{ID: 7, Kind: "maintenance", Author: "ops", Scope: sc}}, nil
}
func (attachOthers) MoveJobsNear(context.Context, string, int64, int64) ([]store.MoveJob, error) {
	return []store.MoveJob{{ID: 1, Kind: "reassign", Actor: "ana", Target: "orders"}, {ID: 2, Target: "main/sink"}}, nil
}
func (attachOthers) Annotations(context.Context, string, int64, int64) ([]store.Annotation, error) {
	return nil, nil
}

// The schema and the ACL of a topic are neighbours, and what is about a neighbour is told on the neighbour, with its relation:
// the object keeps its own, and the name of an ACL (a resource that a topic or a group may share) is never an object.
func TestChronicleAttachEpisodesJobsAndOperationsToTheirRealObject(t *testing.T) {
	topo := &source.Topology{Topics: []source.Topic{{Name: "orders"}}}
	d := chronicleDeps{
		Others: attachOthers{}, Topo: topo, Cluster: "c1",
		Connectors: map[string][]string{"main/sink": {"orders"}},
		Subjects:   []string{"orders-value"},
	}
	self := chronicle.Object{Kind: chronicle.KindTopic, Name: "orders"}
	ans, err := buildChronicle(context.Background(), d, self, true, 0, 100, false)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]chronicle.Item{}
	for _, it := range ans.Items {
		got[it.Source+"/"+refKey(it.Ref)] = it
	}
	want := map[string]chronicle.Near{
		"episode/1":   {Object: self, Relation: chronicle.RelSelf},
		"episode/2":   {Object: chronicle.Object{Kind: kindSchema, Name: "orders-value"}, Relation: relTiedTo},
		"job/1":       {Object: self, Relation: chronicle.RelSelf},
		"job/2":       {Object: chronicle.Object{Kind: chronicle.KindConnector, Name: "main/sink"}, Relation: relTiedTo},
		"operation/7": {Object: chronicle.Object{Kind: chronicle.KindCluster}, Relation: RelCluster},
	}
	for k, w := range want {
		if g, ok := got[k]; !ok || g.Object != w.Object || g.Relation != w.Relation {
			t.Errorf("%s: %+v, want %+v", k, g, w)
		}
	}
	if _, ok := got["episode/3"]; ok {
		t.Errorf("an ACL name is no object: %+v", got["episode/3"])
	}
	// Without the registry read, the schema is not a neighbour: its episode is not the topic's.
	d.Subjects = nil
	ans, _ = buildChronicle(context.Background(), d, self, true, 0, 100, false)
	for _, it := range ans.Items {
		if it.Source == "episode" && it.Ref == 2 {
			t.Errorf("a schema nobody read is no neighbour: %+v", it)
		}
	}
	// An operation on a broker is told on the broker.
	b, _ := buildChronicle(context.Background(), d, chronicle.Object{Kind: chronicle.KindBroker, Name: "4"}, false, 0, 100, false)
	var op chronicle.Item
	for _, it := range b.Items {
		if it.Source == "operation" {
			op = it
		}
	}
	if op.Object.Kind != chronicle.KindBroker || op.Relation != chronicle.RelSelf {
		t.Errorf("operation on broker 4: %+v", op)
	}
}

// An operation and a reassignment say what they are and who asked for them: "maintenance declared by ops".
func TestChronicleOperationsAndJobsCarryTheirKindAndAuthor(t *testing.T) {
	d := chronicleDeps{Others: attachOthers{}, Topo: &source.Topology{Topics: []source.Topic{{Name: "orders"}}}, Cluster: "c1"}
	ans, err := buildChronicle(context.Background(), d, chronicle.Object{Kind: chronicle.KindTopic, Name: "orders"}, true, 0, 100, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range ans.Items {
		switch it.Source + "/" + refKey(it.Ref) {
		case "job/1":
			if it.Type != "reassign" || it.Author != "ana" {
				t.Errorf("job: %+v", it)
			}
		case "operation/7":
			if it.Type != "maintenance" || it.Author != "ops" {
				t.Errorf("operation: %+v", it)
			}
		}
	}
	b, _ := buildChronicle(context.Background(), d, chronicle.Object{Kind: chronicle.KindBroker, Name: "4"}, false, 0, 100, false)
	if !slices.ContainsFunc(b.Items, func(it chronicle.Item) bool {
		return it.Source == "operation" && it.Type == "maintenance" && it.Author == "ops"
	}) {
		t.Errorf("operation on broker 4: %+v", b.Items)
	}
}

func refKey(n int64) string { b, _ := json.Marshal(n); return string(b) }

// The minute is kept by the registry: two caches share nothing, and an answer is never served to another right, window, object or
// neighbourhood, nor after a minute.
func TestChronicleMemoryNeverServesAnotherRightOrDate(t *testing.T) {
	topic := chronicle.Object{Kind: chronicle.KindTopic, Name: "orders"}
	base := chronicleKey("a", topic, 10, 20, true, true, 0)
	for name, k := range map[string]string{
		"role":    chronicleKey("a", topic, 10, 20, true, false, 0),
		"from":    chronicleKey("a", topic, 11, 20, true, true, 0),
		"to":      chronicleKey("a", topic, 10, 21, true, true, 0),
		"near":    chronicleKey("a", topic, 10, 20, false, true, 0),
		"cluster": chronicleKey("b", topic, 10, 20, true, true, 0),
		"back":    chronicleKey("a", topic, 10, 20, true, true, 1800000),
		"object":  chronicleKey("a", chronicle.Object{Kind: chronicle.KindGroup, Name: "orders"}, 10, 20, true, true, 0),
	} {
		if k == base {
			t.Errorf("the key does not tell the %s", name)
		}
	}
	var c1, c2 chronicleCache
	calls := 0
	mk := func() (ChronicleAnswer, error) { calls++; return ChronicleAnswer{Gestures: calls == 1}, nil }
	a, _ := c1.kept(base, 1000, mk)
	b, _ := c1.kept(base, 30_000, mk)
	if calls != 1 || a.Gestures != b.Gestures {
		t.Errorf("kept a minute: %d calls", calls)
	}
	if _, _ = c1.kept(chronicleKey("a", topic, 10, 20, true, false, 0), 30_000, mk); calls != 2 {
		t.Errorf("another right is another answer: %d calls", calls)
	}
	if _, _ = c1.kept(base, 61_001, mk); calls != 3 {
		t.Errorf("a minute later it is read again: %d calls", calls)
	}
	if _, _ = c2.kept(base, 61_002, mk); calls != 4 {
		t.Errorf("two caches share nothing: %d calls", calls)
	}
}
