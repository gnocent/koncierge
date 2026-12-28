package clusters

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/chronicle"
	"koncierge/internal/store"
)

// beforeHistory answers by subject, and by type for the whole cluster (groups).
type beforeHistory struct{ events []store.Event }

func (h beforeHistory) SearchEventsBudget(_ context.Context, from, to int64, f store.EventFilter, _ int, _ *store.EventCursor) ([]store.Event, *store.EventCursor, bool, error) {
	var out []store.Event
	for _, e := range h.events {
		if e.TsHi >= from && e.TsHi <= to && slices.Contains(f.Subjects, e.Subject) && slices.Contains(f.Types, e.Type) {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b store.Event) int { return int(b.TsHi - a.TsHi) })
	return out, nil, false, nil
}

func (h beforeHistory) EventGroups(_ context.Context, from, to int64, f store.EventFilter, _ int) ([]store.EventGroup, int64, error) {
	var out []store.EventGroup
	for _, e := range h.events {
		if e.TsHi >= from && e.TsHi <= to && slices.Contains(f.Types, e.Type) {
			out = append(out, store.EventGroup{TsLo: e.TsLo, TsHi: e.TsHi, Type: e.Type, Count: 1, Subject: e.Subject})
		}
	}
	return out, 0, nil
}

// CountEventFacts counts one fact for a type, an object (a topic and its partitions are one) and a second, as the store does.
func (h beforeHistory) CountEventFacts(_ context.Context, from, to int64, f store.EventFilter) (int, map[string]int, error) {
	out, n, seen := map[string]int{}, 0, map[string]bool{}
	for _, e := range h.events {
		without := slices.ContainsFunc(f.Without, func(w string) bool { return e.Subject == w || strings.HasPrefix(e.Subject, w+"/") })
		if e.TsHi >= from && e.TsHi <= to && slices.Contains(f.Types, e.Type) && !without {
			base := e.Subject
			if e.Type == store.EvReplicasChanged {
				base, _, _ = strings.Cut(base, "/")
			}
			if k := fmt.Sprint(e.Type, "|", base, "|", e.TsHi/1000); !seen[k] {
				seen[k] = true
				out[e.Type]++
				n++
			}
		}
	}
	return n, out, nil
}

// Review 9: the counts of "elsewhere" leave out the object (its partitions too), the neighbours and the global level; the
// brokers, the connectors and the schemas are counted; a group of several events on the object is not counted.
func TestChronicleBeforeElsewhereCountsExactly(t *testing.T) {
	const min = 60_000
	at := int64(100 * min)
	ev := func(typ, subject string, ago int64) store.Event {
		return store.Event{TsLo: at - ago*min, TsHi: at - ago*min, Type: typ, Subject: subject}
	}
	h := beforeHistory{events: []store.Event{
		ev(store.EvReplicasChanged, "orders/0", 3), ev(store.EvReplicasChanged, "orders/1", 3), ev(store.EvReplicasChanged, "other/0", 3),
		ev(store.EvBrokerLeft, "2", 4), ev(store.EvConnectorFailed, "main/a", 5), ev(store.EvSchemaRegistered, "orders-value", 6),
		ev(store.EvSchemaLevelChanged, "*", 7), ev(store.EvQuorumVotersChanged, "", 8), ev(store.EvTopicCreated, "orders", 9),
	}}
	self := chronicle.Object{Kind: chronicle.KindTopic, Name: "orders"}
	d := chronicleDeps{Hist: h, Others: attachOthers{}, Cluster: "c1", SeenUntil: at + 10*min, Interval: 5 * time.Minute}
	ans := ChronicleAnswer{Object: self}
	ans, err := chronicleBefore(context.Background(), d, ans, at, 30*min)
	if err != nil {
		t.Fatal(err)
	}
	got := ans.Before.Elsewhere
	want := map[string]int{store.EvReplicasChanged: 1, store.EvBrokerLeft: 1, store.EvConnectorFailed: 1, store.EvSchemaRegistered: 1}
	if !maps.Equal(got, want) {
		t.Errorf("elsewhere %v, want %v", got, want)
	}
}

// Review 10 (D4a): "elsewhere" counts facts: the partitions of another topic at one date are one, a second date is another.
func TestChronicleBeforeElsewhereCountsFactsNotLines(t *testing.T) {
	const min = 60_000
	at := int64(100 * min)
	var evs []store.Event
	for i := 0; i < 50; i++ {
		evs = append(evs, store.Event{TsLo: at - 3*min, TsHi: at - 3*min, Type: store.EvReplicasChanged, Subject: fmt.Sprintf("other/%d", i)})
	}
	evs = append(evs, store.Event{TsLo: at - 9*min, TsHi: at - 9*min, Type: store.EvReplicasChanged, Subject: "other/0"})
	d := chronicleDeps{Hist: beforeHistory{events: evs}, Others: attachOthers{}, Cluster: "c1", SeenUntil: at + 10*min, Interval: 5 * time.Minute}
	ans, err := chronicleBefore(context.Background(), d, ChronicleAnswer{Object: chronicle.Object{Kind: chronicle.KindTopic, Name: "orders"}}, at, 30*min)
	if err != nil {
		t.Fatal(err)
	}
	if got := ans.Before.Elsewhere[store.EvReplicasChanged]; got != 2 {
		t.Errorf("elsewhere %v, want 2 facts", ans.Before.Elsewhere)
	}
}

func TestChronicleBeforeThreeStepsOlderAndWhatWasSeenAfter(t *testing.T) {
	const min = 60_000
	at := int64(100 * min)
	topic := store.EvTopicConfigChanged
	h := beforeHistory{events: []store.Event{
		{TsLo: at - 10*min, TsHi: at - 10*min, Type: topic, Subject: "other-a"}, // elsewhere
		{TsLo: at - 20*min, TsHi: at - 20*min, Type: topic, Subject: "other-b"}, // elsewhere
		{TsLo: at - 5*min, TsHi: at - 5*min, Type: topic, Subject: "billing"},   // a neighbour
		{TsLo: at - 90*min, TsHi: at - 90*min, Type: topic, Subject: "orders"},  // the object, older than the window
		{TsLo: at - 2*min, TsHi: at + 2*min, Type: topic, Subject: "orders"},    // began before, seen after
	}}
	self := chronicle.Object{Kind: chronicle.KindTopic, Name: "orders"}
	d := chronicleDeps{Hist: h, Others: attachOthers{}, Cluster: "c1", SeenUntil: at + 10*min}
	d.Interval = 5 * 60 * 1e9
	ans, err := buildChronicle(context.Background(), d, self, false, at-30*min, at, false)
	if err != nil {
		t.Fatal(err)
	}
	ans, err = chronicleBefore(context.Background(), d, ans, at, 30*min)
	if err != nil {
		t.Fatal(err)
	}
	b := ans.Before
	if len(b.Self) != 0 || len(b.Late) != 1 || b.Late[0].TsLo != at-2*min {
		t.Errorf("self %+v late %+v", b.Self, b.Late)
	}
	if b.Older == nil || b.Older.Ts != at-90*min || b.Older.Relation != chronicle.RelSelf {
		t.Errorf("the last older change of the object: %+v", b.Older)
	}
	if b.Elsewhere[topic] != 3 { // the two others and billing (not read as a neighbour here)
		t.Errorf("elsewhere %v", b.Elsewhere)
	}
}

// Review 2: an annotation on the object carries the relation of the object, so that "just before" tells it on the object.
type noteOthers struct {
	attachOthers
	at int64
}

func (n noteOthers) EpisodesBetween(context.Context, []string, int64, int64) ([]store.Episode, error) {
	return nil, nil
}
func (n noteOthers) Operations(context.Context, string, int64, int64) ([]store.Operation, error) {
	return nil, nil
}
func (n noteOthers) MoveJobsNear(context.Context, string, int64, int64) ([]store.MoveJob, error) {
	return nil, nil
}
func (n noteOthers) Annotations(context.Context, string, int64, int64) ([]store.Annotation, error) {
	return []store.Annotation{{ID: 5, Nature: "note", Scope: "topic", Name: "orders", From: n.at - 25*60_000, To: n.at + 20*60_000}}, nil
}

func TestChronicleBeforeAnAnnotationOfTheObjectIsOnTheObject(t *testing.T) {
	at := int64(100 * 60_000)
	self := chronicle.Object{Kind: chronicle.KindTopic, Name: "orders"}
	d := chronicleDeps{Hist: beforeHistory{}, Others: noteOthers{at: at}, Cluster: "c1", SeenUntil: at + 600_000, Interval: 5 * time.Minute}
	ans, err := buildChronicle(context.Background(), d, self, false, at-30*60_000, at, false)
	if err != nil {
		t.Fatal(err)
	}
	ans, err = chronicleBefore(context.Background(), d, ans, at, 30*60_000)
	if err != nil {
		t.Fatal(err)
	}
	if b := ans.Before; len(b.Self) != 1 || b.Self[0].Source != "annotation" || len(b.Late) != 0 || len(b.Near) != 0 {
		t.Errorf("self %+v near %+v late %+v", b.Self, b.Near, b.Late)
	}
}

type writtenOthers struct{ noteOthers }

func (w writtenOthers) Annotations(context.Context, string, int64, int64) ([]store.Annotation, error) {
	return []store.Annotation{{ID: 6, Nature: "change", Scope: "topic", Name: "orders", From: w.at - 60_000, To: w.at, Author: "marc", Text: "new schema"}}, nil
}

func TestChronicleAnAnnotationSaysWhoWroteWhat(t *testing.T) {
	at := int64(100 * 60_000)
	d := chronicleDeps{Hist: beforeHistory{}, Others: writtenOthers{noteOthers{at: at}}, Cluster: "c1", SeenUntil: at + 600_000, Interval: 5 * time.Minute}
	ans, err := buildChronicle(context.Background(), d, chronicle.Object{Kind: chronicle.KindTopic, Name: "orders"}, false, at-30*60_000, at, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(ans.Items) != 1 || ans.Items[0].Author != "marc" || ans.Items[0].Text != "new schema" {
		t.Errorf("items %+v", ans.Items)
	}
}
