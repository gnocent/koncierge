package clusters

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/chronicle"
	"koncierge/internal/store"
)

type bigOthers struct {
	fakeOthers
	episodes, jobs int
}

func (b bigOthers) EpisodesBetween(context.Context, []string, int64, int64) ([]store.Episode, error) {
	out := make([]store.Episode, b.episodes)
	for i := range out {
		out[i] = store.Episode{ID: int64(i + 1), Subject: "other"}
	}
	return out, nil
}
func (b bigOthers) MoveJobsNear(context.Context, string, int64, int64) ([]store.MoveJob, error) {
	out := make([]store.MoveJob, b.jobs)
	for i := range out {
		out[i] = store.MoveJob{ID: int64(i + 1), Target: "other"}
	}
	return out, nil
}

func TestChronicleOthersSayWhenTheClusterWasCutBeforeTheFilter(t *testing.T) {
	self := chronicle.Object{Kind: chronicle.KindTopic, Name: "orders"}
	for _, c := range []struct {
		eps, jobs int
		partial   bool
	}{{3, 3, false}, {store.EpisodesBetweenMost, 3, true}, {3, store.NearJobsMost, true}} {
		got, err := readChronicleOthers(context.Background(), bigOthers{episodes: c.eps, jobs: c.jobs}, "c1", self, nil, nil, true, 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		if got.Partial != c.partial {
			t.Errorf("%d episodes, %d jobs: partial %v, want %v", c.eps, c.jobs, got.Partial, c.partial)
		}
	}
}

func TestChronicleThisObjectAloneBringsNoClusterNorTeamNote(t *testing.T) {
	self := chronicle.Object{Kind: chronicle.KindTopic, Name: "orders"}
	got, err := readChronicleOthers(context.Background(), fakeOthers{}, "c1", self, nil, []string{"pay"}, false, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Annotations) != 1 || got.Annotations[0].ID != 2 {
		t.Errorf("only the note of the object: %+v", got)
	}
}

type kindJournal struct{}

func (kindJournal) AuditObjects(_ context.Context, cluster string, _ []string, _, _ int64) ([]store.AuditEntry, bool, error) {
	return []store.AuditEntry{
		{ID: 1, Ts: 50, Action: "action.topic.config", Target: cluster + "/orders"},
		{ID: 2, Ts: 60, Action: "action.group.delete", Target: cluster + "/orders"},
	}, false, nil
}

func TestChronicleGestureGoesToTheObjectOfItsKind(t *testing.T) {
	self := chronicle.Object{Kind: chronicle.KindTopic, Name: "orders"}
	grp := chronicle.Object{Kind: chronicle.KindGroup, Name: "orders"}
	got, _, err := readChronicleGestures(context.Background(), kindJournal{}, "prod", self, []chronicle.Near{{Object: grp, Relation: chronicle.RelReadBy}}, 0, 100, true)
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %+v", err, got)
	}
	for _, g := range got {
		if (g.ID == 1 && g.Object != self) || (g.ID == 2 && g.Object != grp) {
			t.Errorf("gesture %d on %+v", g.ID, g.Object)
		}
	}
}

func TestChronicleGroupRebalancesAreReadByCapture(t *testing.T) {
	h := &fakeChronicleHistory{groups: []store.EventGroup{{TsLo: 1000, TsHi: 1400, Type: store.EvGroupRebalanced, Subject: "billing", Count: 3}}}
	self := chronicle.Object{Kind: chronicle.KindGroup, Name: "billing"}
	res, err := readChronicleEvents(context.Background(), h, self, nil, 0, 10_000, time.Minute, 1<<40)
	if err != nil || len(res.Items) != 1 || res.Items[0].Type != store.EvGroupRebalanced || res.Items[0].Count != 3 {
		t.Errorf("%v %+v", err, res)
	}
}

// A group deleted is never a change of the topic of the same name, whether or not the group is among the neighbours.
func TestChronicleAGroupEventIsNotAChangeOfTheTopicOfItsName(t *testing.T) {
	h := &fakeChronicleHistory{events: []store.Event{
		{ID: 1, TsLo: 500, TsHi: 500, Type: store.EvGroupDeleted, Subject: "orders"},
		{ID: 2, TsLo: 600, TsHi: 600, Type: store.EvTopicConfigChanged, Subject: "orders"},
	}}
	self := chronicle.Object{Kind: chronicle.KindTopic, Name: "orders"}
	res, err := readChronicleEvents(context.Background(), h, self, nil, 0, 10_000, time.Minute, 1<<40)
	if err != nil || len(res.Items) != 1 || res.Items[0].ID != 2 {
		t.Errorf("%v %+v", err, res.Items)
	}
}
