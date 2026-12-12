package clusters

import (
	"reflect"
	"testing"

	"koncierge/internal/store"
	"koncierge/internal/streams"
)

func journalEv(typ, topic, id string, lo, hi int64) store.Event {
	return store.Event{Type: typ, Subject: topic, TsLo: lo, TsHi: hi, Details: []byte(`{"id":"` + id + `"}`)}
}

func TestStreamsChangesAnIncompleteReadingIsNoChangeANewIdentifierIs(t *testing.T) {
	apps := []string{"orders", "orders-enricher"}
	// "orders-store-changelog" went and came back with the same identifier (a reading that was incomplete);
	// "orders-v2-changelog" is new, with no journal for it (read from the intervals only)
	journal := []store.Event{
		journalEv(store.EvTopicDeleted, "orders-store-changelog", "A", 90, 100),
		journalEv(store.EvTopicCreated, "orders-store-changelog", "A", 100, 110),
	}
	lives := []store.TopicLife{
		{Name: "orders-store-changelog", ID: "A", From: 5, To: 100},
		{Name: "orders-store-changelog", ID: "A", From: 110},
		{Name: "orders-v2-changelog", ID: "B", From: 5000},
		{Name: "orders-enricher-x-changelog", ID: "C", From: 7000},
	}
	h := streamsHistoryFrom(apps, journal, lives, 5)
	c := &Cluster{}
	if ch := c.streamsChanges(h, "orders"); len(ch) != 1 || ch[0].At != 5000 || ch[0].Lo != 0 || len(ch[0].Appeared) != 1 || ch[0].Appeared[0] != "orders-v2-changelog" {
		t.Fatalf("a topic that went and came back with its identifier is no change, a new one is: %+v", ch)
	}
	if ch := c.streamsChanges(h, "orders-enricher"); len(ch) != 1 {
		t.Fatalf("the longest name owns the topic: %+v", ch)
	}
	if h.Appeared["orders-store-changelog"] != 0 || h.Appeared["orders-v2-changelog"] != 5000 {
		t.Fatalf("appeared: a topic seen at the first capture has no date: %v", h.Appeared)
	}
	if !h.Before["orders-store-changelog"] || h.Before["orders-v2-changelog"] {
		t.Fatalf("before the history: only a topic of the first capture: %v", h.Before)
	}
	if ch := c.streamsChanges(streamsHistory{}, "orders"); ch != nil {
		t.Fatal("no history, no change")
	}
}

func TestStreamsChangesTheJournalDatesBetweenTwoCaptures(t *testing.T) {
	apps := []string{"orders"}
	journal := []store.Event{journalEv(store.EvTopicCreated, "orders-new-repartition", "N", 4900, 5000)}
	lives := []store.TopicLife{{Name: "orders-new-repartition", ID: "N", From: 5000}}
	ch := (&Cluster{}).streamsChanges(streamsHistoryFrom(apps, journal, lives, 5), "orders")
	if len(ch) != 1 || ch[0].Lo != 4900 || ch[0].At != 5000 {
		t.Fatalf("one change, dated between 4900 and 5000, not told twice: %+v", ch)
	}
}

// A topic alive since 20 days is judged on a change of 18 days: the journal is read from its first life, not from 15 days.
func TestStreamsChangesAreReadFromTheFirstLifeOfATopic(t *testing.T) {
	now := 30 * tDay
	lives := []store.TopicLife{{Name: "a-x-changelog", From: 10 * tDay}, {Name: "a-y-changelog", From: 20 * tDay}}
	if got := streamsEventsFrom(lives, now-streamsHistoryMs); got != 10*tDay {
		t.Fatalf("from %d", got)
	}
	if got := streamsEventsFrom(lives[1:], now-streamsHistoryMs); got != now-streamsHistoryMs {
		t.Fatalf("within the 15 days: %d", got)
	}
}

// The leftovers of a group that is gone are not the changes of the group that is there under a shorter name, and a
// generated name belongs to the application it names.
func TestStreamsChangesAreAttachedLikeTheDeduction(t *testing.T) {
	apps, seen := []string{"orders"}, []string{"orders", "orders-enricher"}
	lives := []store.TopicLife{
		{Name: "orders-enricher-x-changelog", ID: "C", From: 7000},
		{Name: "orders-v2-changelog", ID: "B", From: 5000},
	}
	h := streamsHistoryFromSeen(apps, seen, nil, lives, 5)
	c := &Cluster{}
	if ch := c.streamsChanges(h, "orders"); len(ch) != 1 || ch[0].At != 5000 {
		t.Fatalf("only its own: %+v", ch)
	}
	if ch := c.streamsChanges(h, "orders-enricher"); len(ch) != 1 || ch[0].At != 7000 {
		t.Fatalf("the gone group owns its topic: %+v", ch)
	}
}

// The journal and the interval of a topic tell one creation at two dates (the event and the capture that read it):
// the identifier says it is the same, so it counts once.
func TestStreamsChangesTheSameCreationToldTwiceCountsOnce(t *testing.T) {
	journal := []store.Event{journalEv(store.EvTopicCreated, "orders-new-repartition", "N", 4900, 4950)}
	lives := []store.TopicLife{{Name: "orders-new-repartition", ID: "N", From: 5000}}
	ch := (&Cluster{}).streamsChanges(streamsHistoryFrom([]string{"orders"}, journal, lives, 5), "orders")
	if len(ch) != 1 || len(ch[0].Appeared) != 1 {
		t.Fatalf("one creation: %+v", ch)
	}
}

// A topic whose record is rewritten (closed and reopened with the same identifier) after the journal told its creation is no change:
// neither its end nor its next start is told, so no deletion is left alone.
func TestStreamsChangesARewrittenRecordAfterTheJournalIsNoChange(t *testing.T) {
	apps := []string{"orders"}
	journal := []store.Event{journalEv(store.EvTopicCreated, "orders-new-repartition", "N", 4900, 5000)}
	lives := []store.TopicLife{
		{Name: "orders-new-repartition", ID: "N", From: 5000, To: 8000},
		{Name: "orders-new-repartition", ID: "N", From: 8000, To: 9000},
		{Name: "orders-new-repartition", ID: "N", From: 9000},
	}
	ch := (&Cluster{}).streamsChanges(streamsHistoryFrom(apps, journal, lives, 5), "orders")
	if len(ch) != 1 || ch[0].At != 5000 || len(ch[0].Appeared) != 1 || len(ch[0].Disappeared) != 0 {
		t.Fatalf("one creation, no deletion: %+v", ch)
	}
}

// The history reads further back than the 15 days for the abandoned topics; the changes told stop at the 15 days.
func TestStreamsChangesToldStopAtTheFifteenDays(t *testing.T) {
	now := int64(100 * tDay)
	old := streams.Change{At: now - streamsHistoryMs - 1}
	recent := streams.Change{At: now - streamsHistoryMs}
	got := streamsChangesSince([]streams.Change{old, recent}, now)
	if len(got) != 1 || got[0].At != recent.At {
		t.Fatalf("changes: %+v", got)
	}
}

func TestStreamsJournalReadsTheIncrementAndGivesTheWholeReading(t *testing.T) {
	const h = int64(3_600_000)
	all := []store.Event{}
	for i := int64(1); i <= 10; i++ {
		all = append([]store.Event{{ID: i, TsHi: i * h}}, all...) // newest first
	}
	calls := 0
	var starts []int64
	fetch := func(from, to int64) ([]store.Event, error) {
		calls++
		starts = append(starts, from)
		var out []store.Event
		for _, e := range all {
			if e.TsHi >= from && e.TsHi <= to {
				out = append(out, e)
			}
		}
		return out, nil
	}
	var j streamsJournal
	if _, err := j.read(h, 5*h, fetch); err != nil {
		t.Fatal(err)
	}
	// the second pass: only what follows the last reading, less the margin, is read; the answer is the whole reading
	got, err := j.read(2*h, 9*h, fetch)
	whole, _ := fetch(2*h, 9*h)
	calls--
	if err != nil || calls != 2 || starts[1] != 5*h-streamsJournalLate {
		t.Fatalf("calls %d starts %v %v", calls, starts, err)
	}
	if !reflect.DeepEqual(got, whole) {
		t.Fatalf("the increment gives %+v, the whole reading %+v", got, whole)
	}
	// a window that starts before the memory reads it all again
	if _, err := j.read(h, 9*h, fetch); err != nil || starts[len(starts)-1] != h {
		t.Fatalf("%v %v", starts, err)
	}
}

// An event dated before a stop of the collection and written after it is read by the next pass: the increment starts at
// the last capture that read, not at the date of the previous pass.
func TestStreamsJournalStartsAgainFromTheLastCaptureThatRead(t *testing.T) {
	const h = int64(3_600_000)
	var starts []int64
	fetch := func(from, to int64) ([]store.Event, error) {
		starts = append(starts, from)
		return nil, nil
	}
	var j streamsJournal
	if _, err := j.readCovered(0, 10*h, 4*h, fetch); err != nil { // the pass at 10 h found the base written up to 4 h
		t.Fatal(err)
	}
	if _, err := j.readCovered(0, 11*h, 11*h, fetch); err != nil {
		t.Fatal(err)
	}
	if want := 4*h - streamsJournalLate; starts[1] != want {
		t.Fatalf("the increment starts at %d, want %d", starts[1], want)
	}
}
