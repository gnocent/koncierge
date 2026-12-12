package clusters

import (
	"context"
	"slices"
	"testing"

	"koncierge/internal/chronicle"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

type fakeOthers struct{}

func (fakeOthers) EpisodesBetween(context.Context, []string, int64, int64) ([]store.Episode, error) {
	return []store.Episode{{ID: 1, Subject: "orders"}, {ID: 2, Subject: "other"}, {ID: 3, Subject: "main/sink"}, {ID: 4, Items: []string{"billing"}}}, nil
}
func (fakeOthers) Operations(context.Context, string, int64, int64) ([]store.Operation, error) {
	return []store.Operation{{ID: 7}}, nil
}
func (fakeOthers) MoveJobsNear(context.Context, string, int64, int64) ([]store.MoveJob, error) {
	return []store.MoveJob{{ID: 1, Target: "orders"}, {ID: 2, Target: "other"}, {ID: 3, Target: "cluster", Brokers: []int32{4}}}, nil
}
func (fakeOthers) Annotations(context.Context, string, int64, int64) ([]store.Annotation, error) {
	return []store.Annotation{
		{ID: 1, Scope: "cluster"}, {ID: 2, Scope: "topic", Name: "orders"}, {ID: 3, Scope: "topic", Name: "other"},
		{ID: 4, Scope: "team", Name: "pay"}, {ID: 5, Scope: "team", Name: "ops"}, {ID: 6, Scope: "group", Name: "billing"},
	}, nil
}

func TestChronicleOthersKeepWhatTouchesTheObjectAndItsNeighbours(t *testing.T) {
	self := chronicle.Object{Kind: chronicle.KindTopic, Name: "orders"}
	near := []chronicle.Near{{Object: chronicle.Object{Kind: chronicle.KindGroup, Name: "billing"}, Relation: chronicle.RelReadBy}, {Object: chronicle.Object{Kind: chronicle.KindConnector, Name: "main/sink"}}}
	got, err := readChronicleOthers(context.Background(), fakeOthers{}, "c1", self, near, []string{"pay"}, true, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	var eps, notes []int64
	for _, e := range got.Episodes {
		eps = append(eps, e.ID)
	}
	for _, a := range got.Annotations {
		notes = append(notes, a.ID)
	}
	if len(eps) != 3 || eps[0] != 1 || eps[1] != 3 || eps[2] != 4 {
		t.Errorf("episodes %v", eps)
	}
	// The cluster, its own, its team: not another topic, another team, nor the note of a neighbour.
	if len(notes) != 3 || notes[0] != 1 || notes[1] != 2 || notes[2] != 4 {
		t.Errorf("annotations %v", notes)
	}
	if len(got.Jobs) != 1 || got.Jobs[0].ID != 1 || len(got.Operations) != 1 {
		t.Errorf("jobs %+v operations %+v", got.Jobs, got.Operations)
	}
	b, _ := readChronicleOthers(context.Background(), fakeOthers{}, "c1", chronicle.Object{Kind: chronicle.KindBroker, Name: "4"}, nil, nil, true, 0, 100)
	if len(b.Jobs) != 1 || b.Jobs[0].ID != 3 {
		t.Errorf("a broker is in the jobs that name it: %+v", b.Jobs)
	}
}

type spanOthers struct{ fakeOthers }

func (spanOthers) EpisodesBetween(context.Context, []string, int64, int64) ([]store.Episode, error) {
	return []store.Episode{{ID: 1, Subject: "orders", Opened: 10, Closed: 60}, {ID: 2, Subject: "orders", Opened: 20}}, nil
}
func (spanOthers) Operations(context.Context, string, int64, int64) ([]store.Operation, error) {
	return []store.Operation{{ID: 3, Start: 5, End: 400, Started: 8, Ended: 90}}, nil
}
func (spanOthers) MoveJobsNear(context.Context, string, int64, int64) ([]store.MoveJob, error) {
	return []store.MoveJob{{ID: 4, Target: "orders", Created: 30}}, nil
}

// Review 2: what began before the window and meets it is an interval that ends in it (or at its end when it goes on): its newest
// bound is not its start, which "just before" would throw away.
func TestChronicleOthersBeganBeforeTheWindowAreIntervals(t *testing.T) {
	d := chronicleDeps{Others: spanOthers{}, Topo: &source.Topology{Topics: []source.Topic{{Name: "orders"}}}, Cluster: "c1"}
	self := chronicle.Object{Kind: chronicle.KindTopic, Name: "orders"}
	ans, err := buildChronicle(context.Background(), d, self, false, 50, 100, false)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][2]int64{}
	for _, it := range ans.Items {
		got[it.Source+"/"+refKey(it.Ref)] = [2]int64{it.TsLo, it.Ts}
	}
	// Without the neighbours, the operation of the cluster (it names no broker) is not the topic's: it is not rendered (review 24).
	want := map[string][2]int64{"episode/1": {10, 60}, "episode/2": {20, 100}, "job/4": {30, 100}}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s: %v, want %v", k, got[k], w)
		}
	}
	b := chronicle.SplitBefore(ans.Items, 100, 50)
	if len(b.Self) != 3 || b.Elsewhere["operation"] != 0 {
		t.Errorf("just before keeps them: self %+v elsewhere %v", b.Self, b.Elsewhere)
	}
	near, err := buildChronicle(context.Background(), d, self, true, 50, 100, false)
	if err != nil {
		t.Fatal(err)
	}
	if nb := chronicle.SplitBefore(near.Items, 100, 50); nb.Elsewhere["operation"] != 1 { // with the neighbours: the cluster's
		t.Errorf("with near the operation is elsewhere: %v", nb.Elsewhere)
	}
	if cl, _ := buildChronicle(context.Background(), d, chronicle.Object{Kind: chronicle.KindCluster}, false, 50, 100, false); !slices.ContainsFunc(cl.Items, func(it chronicle.Item) bool { return it.Source == "operation" }) {
		t.Error("the operation is the cluster's own")
	}
}

// Review 24: the text of an annotation of a team that is gone can still be corrected: the same name stays accepted.
func TestAnnotationOfAGoneTeamKeepsItsName(t *testing.T) {
	was := store.Annotation{Scope: "team", Name: "old"}
	if _, err := cleanAnnotation(annotationBody{Nature: "note", Scope: "team", Name: "old", From: 1, Text: "t"}, teamsKeeping([]string{"pay"}, was)); err != nil {
		t.Errorf("the unchanged name is refused: %v", err)
	}
	if _, err := cleanAnnotation(annotationBody{Nature: "note", Scope: "team", Name: "other", From: 1, Text: "t"}, teamsKeeping([]string{"pay"}, was)); err == nil {
		t.Error("another unknown team is accepted")
	}
}
