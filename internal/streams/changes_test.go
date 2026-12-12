package streams

import "testing"

func TestChangesAGroupedChangeAndItsDate(t *testing.T) {
	got := ChangesOf([]TopicEvent{
		{Topic: "a-x-changelog", Created: true, Lo: 90, Hi: 100 * minuteMs, ID: "n1"},
		{Topic: "a-y-changelog", Created: true, Hi: 110 * minuteMs, ID: "n2"},
		{Topic: "a-old-changelog", Hi: 120 * minuteMs, ID: "o1"},
		{Topic: "a-z-changelog", Created: true, Hi: 500 * minuteMs, ID: "n3"},
	})
	if len(got) != 2 || got[0].At != 100*minuteMs || len(got[0].Appeared) != 2 || len(got[0].Disappeared) != 1 || got[0].Lo != 90 || got[1].At != 500*minuteMs {
		t.Fatalf("%+v", got)
	}
}

// An incomplete reading writes topic_deleted then topic_created with the same identifier: no change.
func TestChangesIncompleteReadingIsNoChange(t *testing.T) {
	ev := []TopicEvent{
		{Topic: "a-x-changelog", Hi: 100 * minuteMs, ID: "same"},
		{Topic: "a-x-changelog", Created: true, Hi: 105 * minuteMs, ID: "same"},
	}
	if got := ChangesOf(ev); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
	// the topic came back with another identifier: it was deleted and created again, a change
	ev[1].ID = "other"
	if got := ChangesOf(ev); len(got) != 1 || len(got[0].Appeared) != 1 || len(got[0].Disappeared) != 1 {
		t.Fatalf("%+v", got)
	}
}

func TestChangesChainedEventsStayOneChange(t *testing.T) {
	var ev []TopicEvent
	for i := 0; i < 4; i++ {
		ev = append(ev, TopicEvent{Topic: "t", Created: true, Hi: int64(i) * 25 * minuteMs, ID: string(rune('a' + i))})
	}
	if got := ChangesOf(ev); len(got) != 1 || len(got[0].Appeared) != 4 {
		t.Fatalf("%+v", got)
	}
}
