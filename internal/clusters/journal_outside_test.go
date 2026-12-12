package clusters

import (
	"context"
	"errors"
	"strings"
	"testing"

	"koncierge/internal/source"
)

// cutAfterLooking looks at the journal when the cancel is sent, then loses the answer.
type cutAfterLooking struct {
	source.Source
	look func()
}

func (s cutAfterLooking) ReplicasCancel(context.Context, []source.PartitionRef) (map[source.PartitionRef]error, error) {
	s.look()
	return nil, errors.New("connection reset")
}

// The cancel writes its entry before the sending, with every partition asked; the partitions without answer are named in the result.
func TestTheCancelKeepsEveryPartitionInTheJournalBeforeSending(t *testing.T) {
	r := rigWith(t, openCluster)
	b := threeMoving(t, r)
	looked := false
	r.c.src = cutAfterLooking{r.c.src, func() {
		looked = true
		started := r.entriesNamed("action.started.placement.cancel")
		if len(started) != 1 {
			t.Errorf("before the sending the journal holds: %+v", started)
			return
		}
		for _, p := range b.Reassigned[0].Parts {
			if !strings.Contains(string(started[0].Details), "/"+string(rune('0'+p.Partition))) {
				t.Errorf("partition %d missing from %s", p.Partition, started[0].Details)
			}
		}
	}}
	p := r.plan(b)
	r.execute(b, p.Fingerprint, p.Confirm)
	if !looked {
		t.Error("nothing was sent")
	}
}

// What has no answer or was not sent is named, not only counted.
func TestTheCancelNamesWhatHasNoAnswerOrWasNotSent(t *testing.T) {
	r := rigWith(t, openCluster)
	b := threeMoving(t, r)
	out, err := runCancel(t, r, &flakyCancel{cutAt: 1}, b)
	if err != nil || out.Unknown != 3 || len(out.UnknownObjects) != 3 || !strings.HasPrefix(out.UnknownObjects[0], b.Reassigned[0].Topic+"/") {
		t.Fatalf("%v %+v", err, out)
	}
}

// The throttles removed: the entry holds every object asked before the writing, and an object without answer is named.
func TestTheUnthrottleKeepsItsObjectsInTheJournalAndNamesTheUnknown(t *testing.T) {
	r := rigWith(t, openCluster)
	name := throttleSome(t, r)
	b := actionBody{Kind: actUnthrottle, Topics: []string{name}, Brokers: []int32{1, 2}}
	f := &flakyThrottle{Source: r.c.src, cutTopics: true}
	r.c.src = f
	f.look = func() {
		started := r.entriesNamed("action.started.placement.unthrottle")
		if len(started) != 1 || !strings.Contains(string(started[0].Details), name) {
			t.Errorf("before the writing the journal holds: %+v", started)
		}
	}
	p := r.plan(b)
	r.execute(b, p.Fingerprint, p.Confirm)
	out, err := runUnthrottle(t, r, &flakyThrottle{cutTopics: true}, b)
	if err != nil || out.Unknown != 1 || len(out.UnknownObjects) != 1 || out.UnknownObjects[0] != "topic:"+name || len(out.NotSentObjects) != 2 {
		t.Fatalf("%v %+v", err, out)
	}
}
