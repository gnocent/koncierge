package collector

import (
	"errors"
	"slices"
	"testing"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// topicEvents lists the events of the history of the given type, oldest first.
func (ir *incompleteRig) topicEvents(typ string) []store.Event {
	ir.t.Helper()
	evs, _, err := ir.hist.Events(ir.ctx, 0, ir.clk.Now().UnixMilli()+1e9, []string{typ}, 1000, nil)
	if err != nil {
		ir.t.Fatal(err)
	}
	return evs
}

func (ir *incompleteRig) wantNone(typ string) {
	ir.t.Helper()
	if evs := ir.topicEvents(typ); len(evs) != 0 {
		ir.t.Fatalf("%s written: %+v", typ, evs)
	}
}

// Another broker knows the topics: no deletion is written, and their return is no creation.
func TestLateReadingWritesNoDeletionAndNoCreation(t *testing.T) {
	ir := newIncompleteRig(t)
	ir.src.topics = opinion(3, viewsOf(ir.full))
	ir.src.cut(withoutTopics("orders", "payments"))
	ir.read()
	if ir.incomplete() == nil {
		t.Fatal("the reading is not said incomplete")
	}
	ir.wantNone(store.EvTopicDeleted)
	ir.src.cut(nil)
	ir.read()
	if ir.incomplete() != nil {
		t.Fatalf("still incomplete: %+v", ir.incomplete())
	}
	ir.wantNone(store.EvTopicDeleted)
	ir.wantNone(store.EvTopicCreated)
}

// No broker answers: nothing is closed; once one says it ignores the topic, one deletion is written.
func TestDeletionWaitsForAnAnswer(t *testing.T) {
	ir := newIncompleteRig(t)
	ir.src.topics = func([]string) ([]source.TopicsOpinion, error) { return nil, nil }
	ir.src.cut(withoutTopics("orders"))
	ir.read()
	ir.read()
	ir.wantNone(store.EvTopicDeleted)
	ir.src.topics = opinion(3, ignorant)
	ir.read()
	if ir.incomplete() != nil {
		t.Fatalf("%+v", ir.incomplete())
	}
	evs := ir.topicEvents(store.EvTopicDeleted)
	if len(evs) != 1 || evs[0].Subject != "orders" {
		t.Fatalf("%+v", evs)
	}
	ir.read()
	if n := len(ir.topicEvents(store.EvTopicDeleted)); n != 1 {
		t.Fatalf("%d deletions", n)
	}
}

// A real deletion is one event, bounded by the reading that saw it and the one before.
func TestRealDeletionIsOneEventAtTheBoundsOfTheReading(t *testing.T) {
	ir := newIncompleteRig(t)
	ir.src.topics = opinion(3, ignorant)
	before, err := ir.hist.LastCapture(ir.ctx)
	if err != nil || before == nil {
		t.Fatal(err)
	}
	ir.src.cut(withoutTopics("orders"))
	ir.read()
	last, _ := ir.hist.LastCapture(ir.ctx)
	evs := ir.topicEvents(store.EvTopicDeleted)
	if len(evs) != 1 || evs[0].TsLo != before.TS || evs[0].TsHi != last.TS {
		t.Fatalf("%+v before %d last %d", evs, before.TS, last.TS)
	}
}

// More than 50 absent topics: the opinion on 50 of them says the reading complete, and all are closed at its date.
func TestMoreThanFiftyAbsentTopicsAreClosedByOneReading(t *testing.T) {
	ir := newIncompleteRig(t)
	ir.src.cut(bulk(60))
	ir.read()
	ir.src.topics = opinion(3, ignorant)
	ir.src.cut(nil)
	ir.read()
	evs := ir.topicEvents(store.EvTopicDeleted)
	if len(evs) != 60 {
		t.Fatalf("%d deletions after one reading, want 60", len(evs))
	}
	for _, e := range evs {
		if e.TsLo != evs[0].TsLo || e.TsHi != evs[0].TsHi {
			t.Fatalf("bounds %d %d, want %d %d like the others", e.TsLo, e.TsHi, evs[0].TsLo, evs[0].TsHi)
		}
	}
	ir.read()
	if n := len(ir.topicEvents(store.EvTopicDeleted)); n != 60 {
		t.Fatalf("%d deletions after the next reading, want the same 60", n)
	}
}

// The first reading after a restart is shorter than the total of another broker: nothing is closed.
func TestFirstReadingAfterARestartClosesNothing(t *testing.T) {
	ir := newIncompleteRig(t)
	ir.src.cut(withoutTopics("orders"))
	ir.rig.open()
	ir.coll.SetSource(ir.src)
	ir.read()
	if ir.incomplete() == nil {
		t.Fatal("not said incomplete")
	}
	ir.wantNone(store.EvTopicDeleted)
}

// A reading without A but with a new B, then one with A and without B: B is asked about and stays open.
func TestATopicWrittenByAnIncompleteReadingIsNotClosedByTheNext(t *testing.T) {
	ir := newIncompleteRig(t)
	withB := func(t *source.Topology) { bulk(1)(t) }
	known := viewsOf(ir.full)
	ir.src.topics = opinion(3, func(name string) kafkaclient.TopicView {
		if name == "bulk-00" {
			return kafkaclient.TopicView{Known: true, Partitions: 1}
		}
		return known(name)
	})
	ir.src.cut(func(t *source.Topology) { withoutTopics("orders")(t); withB(t) })
	ir.read()
	if ir.incomplete() == nil {
		t.Fatal("reading 1 not incomplete")
	}
	ir.src.cut(nil) // A is back, B is not
	ir.read()
	ir.wantNone(store.EvTopicDeleted)
}

// While the question is asked, the other events of the capture are already in the journal.
func TestOtherEventsOfTheCaptureAreReadableDuringTheQuestion(t *testing.T) {
	ir := newIncompleteRig(t)
	var seen int
	ir.src.topics = func(names []string) ([]source.TopicsOpinion, error) {
		seen = len(ir.topicEvents(store.EvTopicCreated))
		return opinion(3, ignorant)(names)
	}
	ir.src.cut(func(t *source.Topology) { withoutTopics("orders")(t); bulk(1)(t) })
	ir.read()
	if seen == 0 {
		t.Fatal("the creation of the new topic is not written before the question")
	}
}

func refused(string) kafkaclient.TopicView {
	return kafkaclient.TopicView{Err: errors.New("topic authorization failed")}
}

// Kafka hides from the list the topics a right was lost on and refuses them one by one: none is said deleted.
func TestAbsentTopicsThatAllRefuseAreNeverClosed(t *testing.T) {
	ir := newIncompleteRig(t)
	ir.src.cut(bulk(60))
	ir.read()
	ir.src.topics = opinion(3, refused)
	ir.src.cut(nil)
	for range 3 {
		ir.read()
		ir.wantNone(store.EvTopicDeleted)
	}
}

// One topic of the sample without an opinion: the 49 that concluded are closed, the other ten are asked at the next
// reading, from the name after the last asked.
func TestAnUndecidedTopicOfTheSampleKeepsTheOthersOpenUntilAsked(t *testing.T) {
	ir := newIncompleteRig(t)
	ir.src.cut(bulk(60))
	ir.read()
	ir.src.topics = opinion(3, func(name string) kafkaclient.TopicView {
		if name == "bulk-10" {
			return refused(name)
		}
		return ignorant(name)
	})
	ir.src.cut(nil)
	ir.read()
	if n := len(ir.topicEvents(store.EvTopicDeleted)); n != 49 {
		t.Fatalf("%d deletions after the first reading, want 49", n)
	}
	ir.read()
	evs := ir.topicEvents(store.EvTopicDeleted)
	if len(evs) != 59 {
		t.Fatalf("%d deletions after the second reading, want 59", len(evs))
	}
	for _, e := range evs {
		if e.Subject == "bulk-10" {
			t.Fatalf("the topic without an opinion is closed: %+v", e)
		}
	}
}

// Seen at the first reading, absent from the second to the 49th without an answer, closed at the 50th: the lower
// bound is the first reading.
func TestDeletionBoundIsTheLastReadingThatSawTheTopic(t *testing.T) {
	ir := newIncompleteRig(t)
	before, err := ir.hist.LastCapture(ir.ctx)
	if err != nil || before == nil {
		t.Fatal(err)
	}
	ir.src.topics = func([]string) ([]source.TopicsOpinion, error) { return nil, nil }
	ir.src.cut(withoutTopics("orders"))
	for range 49 {
		ir.read()
	}
	ir.wantNone(store.EvTopicDeleted)
	ir.src.topics = opinion(3, ignorant)
	ir.read()
	last, _ := ir.hist.LastCapture(ir.ctx)
	evs := ir.topicEvents(store.EvTopicDeleted)
	if len(evs) != 1 || evs[0].TsLo != before.TS || evs[0].TsHi != last.TS {
		t.Fatalf("%+v before %d last %d", evs, before.TS, last.TS)
	}
}

// restartCutTo restarts the collector on a reading without the topics, and says of the total that the other brokers
// count the same as the reading (they hide the same topics).
func (ir *incompleteRig) restartCutTo(names ...string) {
	ir.t.Helper()
	cut := *ir.full
	cut.Topics = slices.Clone(ir.full.Topics)
	withoutTopics(names...)(&cut)
	n := cut.Counts().Partitions
	ir.src.total = func() (int, int32, bool, error) { return n, 3, true, nil }
	ir.src.cut(withoutTopics(names...))
	ir.rig.open()
	ir.coll.SetSource(ir.src)
}

// After a restart the totals are equal when the other brokers hide the same topics: those that all refuse to say are
// not closed.
func TestRestartWithEqualTotalsClosesNothingThatAllRefuse(t *testing.T) {
	ir := newIncompleteRig(t)
	ir.src.topics = opinion(3, refused)
	ir.restartCutTo("orders")
	ir.read()
	if inc := ir.incomplete(); inc != nil {
		t.Fatalf("incomplete: %+v", inc)
	}
	ir.wantNone(store.EvTopicDeleted)
}

// Same restart, the other brokers ignore the topic: it is gone, closed at this reading.
func TestRestartWithEqualTotalsClosesWhatAllIgnore(t *testing.T) {
	ir := newIncompleteRig(t)
	ir.src.topics = opinion(3, ignorant)
	ir.restartCutTo("orders")
	ir.read()
	if evs := ir.topicEvents(store.EvTopicDeleted); len(evs) != 1 || evs[0].Subject != "orders" {
		t.Fatalf("deletions: %+v", evs)
	}
}

// Same restart, another broker knows the topic: the reading is incomplete and nothing is closed.
func TestRestartWithEqualTotalsAndAnotherBrokerThatKnowsIsIncomplete(t *testing.T) {
	ir := newIncompleteRig(t)
	ir.src.topics = opinion(3, viewsOf(ir.full))
	ir.restartCutTo("orders")
	ir.read()
	if ir.incomplete() == nil {
		t.Fatal("not said incomplete")
	}
	ir.wantNone(store.EvTopicDeleted)
}
