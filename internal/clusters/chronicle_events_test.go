package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"koncierge/internal/source"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/chronicle"
	"koncierge/internal/store"
)

// fakeChronicleHistory holds events, answers by Subjects like the store does, and records every filter it was given.
type fakeChronicleHistory struct {
	events  []store.Event
	groups  []store.EventGroup
	filters []store.EventFilter // of the searches
	// fakeSubjectless: a filter with no Subjects reads every subject (the store does).
	fakeSubjectless bool
}

func (f *fakeChronicleHistory) SearchEventsBudget(_ context.Context, from, to int64, ef store.EventFilter, limit int, _ *store.EventCursor) ([]store.Event, *store.EventCursor, bool, error) {
	f.filters = append(f.filters, ef)
	var out []store.Event
	for _, e := range f.events {
		if e.TsHi >= from && e.TsHi <= to && (slices.Contains(ef.Subjects, e.Subject) || (f.fakeSubjectless && len(ef.Subjects) == 0)) && slices.Contains(ef.Types, e.Type) {
			out = append(out, e)
		}
	}
	return out, nil, false, nil
}

func (f *fakeChronicleHistory) EventGroups(_ context.Context, from, to int64, ef store.EventFilter, limit int) ([]store.EventGroup, int64, error) {
	if ef.Subject == "" {
		panic("groups of the whole cluster")
	}
	return f.groups, 0, nil
}

func TestChronicleEventsReadBySubjectAndKeepTheObjectOnABigCluster(t *testing.T) {
	h := &fakeChronicleHistory{}
	// 25 000 topics each with a change in the window, and the object among them.
	for i := 0; i < 25000; i++ {
		h.events = append(h.events, store.Event{ID: int64(i), TsLo: 1000, TsHi: 1500, Type: store.EvTopicConfigChanged, Subject: fmt.Sprint("t", i)})
	}
	h.events = append(h.events, store.Event{ID: 99999, TsLo: 900, TsHi: 900, Type: store.EvTopicConfigChanged, Subject: "orders"})
	self := chronicle.Object{Kind: chronicle.KindTopic, Name: "orders"}
	near := []chronicle.Near{{Object: chronicle.Object{Kind: chronicle.KindGroup, Name: "billing"}, Relation: chronicle.RelReadBy}}
	res, err := readChronicleEvents(context.Background(), h, self, near, 0, 10_000, time.Minute, 1<<40)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 1 || res.Items[0].Subject != "orders" || res.Items[0].Relation != chronicle.RelSelf || res.Partial || res.Pending {
		t.Errorf("only the object is found: %+v", res)
	}
	for _, f := range h.filters {
		if len(f.Subjects) == 0 && f.Subject == "" {
			t.Errorf("a read of the whole cluster: %+v", f)
		}
		if slices.Contains(f.Types, store.EvReplicasChanged) {
			t.Errorf("the partitions are read by capture, not by line: %v", f.Types)
		}
	}
}

func TestChronicleEventsRightEdgeAndReassignments(t *testing.T) {
	h := &fakeChronicleHistory{
		events: []store.Event{
			{ID: 1, TsLo: 100, TsHi: 400, Type: store.EvTopicConfigChanged, Subject: "orders"}, // seen after the edge, began before: kept, as an interval
			{ID: 2, TsLo: 350, TsHi: 450, Type: store.EvTopicConfigChanged, Subject: "orders"}, // began after the edge: left out
		},
		groups: []store.EventGroup{{TsLo: 50, TsHi: 50, Type: store.EvReplicasChanged, Count: 500, Subject: "orders/0"}},
	}
	self := chronicle.Object{Kind: chronicle.KindTopic, Name: "orders"}
	res, err := readChronicleEvents(context.Background(), h, self, nil, 0, 300, 200*time.Millisecond, 100)
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, it := range res.Items {
		ids = append(ids, it.ID)
	}
	if !slices.Equal(ids, []int64{1, 0}) || res.Items[1].Count != 500 {
		t.Errorf("items %v: %+v", ids, res.Items)
	}
	if !res.Pending {
		t.Error("the next reading has not happened: it is said")
	}
}

// limitHistory honours the limit of a read, the newest first, as the store does.
type limitHistory struct{ events []store.Event }

func (h limitHistory) SearchEventsBudget(_ context.Context, from, to int64, f store.EventFilter, limit int, _ *store.EventCursor) ([]store.Event, *store.EventCursor, bool, error) {
	var out []store.Event
	for _, e := range h.events {
		if e.TsHi >= from && e.TsHi <= to && slices.Contains(f.Subjects, e.Subject) && slices.Contains(f.Types, e.Type) {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b store.Event) int { return int(b.TsHi - a.TsHi) })
	return out[:min(len(out), limit)], nil, false, nil
}

func (limitHistory) EventGroups(context.Context, int64, int64, store.EventFilter, int) ([]store.EventGroup, int64, error) {
	return nil, 0, nil
}

// Review 3: 250 changes of the neighbours never push the changes of the object out, and a read cut after the end of the window is Partial.
func TestChronicleEventsOfTheObjectSurviveTheNeighboursAndTheCutIsTold(t *testing.T) {
	self := chronicle.Object{Kind: chronicle.KindTopic, Name: "orders"}
	var near []chronicle.Near
	h := limitHistory{events: []store.Event{{ID: 1, TsLo: 100, TsHi: 100, Type: store.EvTopicConfigChanged, Subject: "orders"}}}
	for i := range 250 {
		n := fmt.Sprintf("n%d", i)
		near = append(near, chronicle.Near{Object: chronicle.Object{Kind: chronicle.KindTopic, Name: n}, Relation: chronicle.RelReads})
		h.events = append(h.events, store.Event{ID: int64(10 + i), TsLo: 1000 + int64(i), TsHi: 1000 + int64(i), Type: store.EvTopicConfigChanged, Subject: n},
			store.Event{ID: int64(1000 + i), TsLo: 3000 + int64(i), TsHi: 3000 + int64(i), Type: store.EvTopicConfigChanged, Subject: n})
	}
	res, err := readChronicleEvents(context.Background(), h, self, near, 0, 5000, 0, 6000)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, it := range res.Items {
		found = found || it.Relation == chronicle.RelSelf
	}
	if !found || !res.Partial || len(res.Items) != chronicleEventsMax {
		t.Errorf("object kept %v, partial %v, %d items", found, res.Partial, len(res.Items))
	}
	// 201 changes after the end of the window: nothing in it, but not a complete answer either.
	h = limitHistory{}
	for i := range 201 {
		h.events = append(h.events, store.Event{ID: int64(i + 1), TsLo: 9000 + int64(i), TsHi: 9000 + int64(i), Type: store.EvTopicConfigChanged, Subject: "orders"})
	}
	res, err = readChronicleEvents(context.Background(), h, self, nil, 0, 5000, 10_000*time.Millisecond, 20_000)
	if err != nil || len(res.Items) != 0 || !res.Partial {
		t.Errorf("after the window: %+v %v", res, err)
	}
}

// Review 12: an event of the chronicle carries its week (an id is only unique in its file), its old and new values and its own
// author; the reader never gets the entry of the audit trail.
func TestChronicleItemOfAnEventCarriesItsDetailsAuthorAndWeek(t *testing.T) {
	h := &fakeChronicleHistory{events: []store.Event{{ID: 7, TsLo: 50, TsHi: 50, Type: store.EvTopicConfigChanged, Subject: "orders", Week: "2026-W48",
		Details: json.RawMessage(`{"old":"1","new":"2","actor":"bob","audit_id":9}`)}}}
	d := chronicleDeps{Hist: h, Others: fakeOthers{}, Journal: &countingJournal{}, Topo: &source.Topology{Topics: []source.Topic{{Name: "orders"}}}, Cluster: "c1", SeenUntil: 1 << 40, Interval: time.Minute}
	self := chronicle.Object{Kind: chronicle.KindTopic, Name: "orders"}
	for _, see := range []bool{true, false} {
		ans, err := buildChronicle(context.Background(), d, self, false, 0, 100, see)
		var evs []chronicle.Item
		for _, x := range ans.Items {
			if x.Source == "event" {
				evs = append(evs, x)
			}
		}
		if err != nil || len(evs) != 1 {
			t.Fatalf("see=%v: %v %+v", see, err, ans.Items)
		}
		it := evs[0]
		if it.Week != "2026-W48" || it.Author != "bob" || !strings.Contains(string(it.Details), `"new":"2"`) {
			t.Errorf("see=%v: %+v", see, it)
		}
		if has := strings.Contains(string(it.Details), "audit_id"); has == !see {
			t.Errorf("see=%v: audit_id present=%v", see, has)
		}
	}
}

// Review 4: the chronicle of the cluster holds its own changes (a broker that left, a disk, a topic) and the quorum, all of the
// object itself, never "elsewhere".
func TestChronicleOfTheClusterHoldsItsBrokersDisksAndQuorum(t *testing.T) {
	h := &fakeChronicleHistory{}
	for i, ty := range []string{store.EvBrokerLeft, store.EvLogDirOffline, store.EvQuorumVotersChanged, store.EvTopicCreated} {
		h.events = append(h.events, store.Event{ID: int64(i + 1), TsLo: 50, TsHi: 50, Type: ty, Subject: "2"})
	}
	h.fakeSubjectless = true
	self := chronicle.Object{Kind: chronicle.KindCluster}
	d := chronicleDeps{Hist: h, Others: fakeOthers{}, Topo: &source.Topology{}, Cluster: "c1", SeenUntil: 1 << 40, Interval: time.Minute}
	ans, err := buildChronicle(context.Background(), d, self, false, 0, 100, false)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, it := range ans.Items {
		if it.Source == "event" {
			got[it.Type] = it.Relation
		}
	}
	for _, ty := range []string{store.EvBrokerLeft, store.EvLogDirOffline, store.EvQuorumVotersChanged, store.EvTopicCreated} {
		if got[ty] != chronicle.RelSelf {
			t.Errorf("%s: relation %q, want self (got %v)", ty, got[ty], got)
		}
	}
}

// Review 16: a topic and a group of the same name: the group deleted is the group's, never a change of the topic.
func TestChronicleEventOfAGroupIsNotTheOneOfTheTopicOfTheSameName(t *testing.T) {
	h := &wholeHistory{events: []store.Event{
		{ID: 1, TsLo: 10, TsHi: 10, Type: store.EvGroupDeleted, Subject: "orders"},
		{ID: 2, TsLo: 20, TsHi: 20, Type: store.EvTopicConfigChanged, Subject: "orders"},
	}}
	self := chronicle.Object{Kind: chronicle.KindTopic, Name: "orders"}
	near := []chronicle.Near{{Object: chronicle.Object{Kind: chronicle.KindGroup, Name: "orders"}, Relation: chronicle.RelReadBy}}
	res, err := readChronicleEvents(context.Background(), h, self, near, 0, 100, time.Millisecond, 1000)
	if err != nil {
		t.Fatal(err)
	}
	got := map[int64]string{}
	for _, it := range res.Items {
		got[it.ID] = it.Object.Kind + "/" + it.Relation
	}
	if got[1] != "group/read_by" || got[2] != "topic/self" || len(got) != 2 {
		t.Errorf("%v", got)
	}
}

func (*fakeChronicleHistory) CountEventFacts(context.Context, int64, int64, store.EventFilter) (int, map[string]int, error) {
	return 0, nil, nil
}

func (limitHistory) CountEventFacts(context.Context, int64, int64, store.EventFilter) (int, map[string]int, error) {
	return 0, nil, nil
}

func TestChronicleEventsOfATopicTellTheRebalancesOfItsGroups(t *testing.T) {
	h := &fakeChronicleHistory{events: []store.Event{
		{ID: 1, TsLo: 1000, TsHi: 1000, Type: store.EvGroupRebalanced, Subject: "billing"},
		{ID: 2, TsLo: 1100, TsHi: 1100, Type: store.EvGroupRebalanced, Subject: "billing"}, // touches the first: one element
		{ID: 3, TsLo: 9000, TsHi: 9000, Type: store.EvGroupRebalanced, Subject: "billing"},
		{ID: 4, TsLo: 1000, TsHi: 1000, Type: store.EvGroupRebalanced, Subject: "other"}, // reads another topic
	}}
	self := chronicle.Object{Kind: chronicle.KindTopic, Name: "orders"}
	near := []chronicle.Near{{Object: chronicle.Object{Kind: chronicle.KindGroup, Name: "billing"}, Relation: chronicle.RelReadBy}}
	res, err := readChronicleEvents(context.Background(), h, self, near, 0, 10_000, time.Second, 1<<40)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, it := range res.Items {
		got = append(got, fmt.Sprintf("%s/%s/%d", it.Object.Name, it.Relation, it.Count))
	}
	if !slices.Equal(got, []string{"billing/" + chronicle.RelReadBy + "/1", "billing/" + chronicle.RelReadBy + "/2"}) || res.Partial {
		t.Errorf("rebalances of the groups that read the topic, those that touch folded: %v %+v", got, res)
	}
}
