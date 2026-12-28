package clusters

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

func (r *rig) liveView() *view {
	snap := r.c.coll.Latest()
	return &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap}
}

func (r *rig) journal(evs ...store.NewEvent) {
	r.t.Helper()
	if ok, err := r.c.hist.RecordEvents(r.ctx, 0, evs); !ok || err != nil {
		r.t.Fatal(ok, err)
	}
}

func deletion(typ, name string) store.NewEvent {
	return store.NewEvent{Type: typ, Severity: "info", Subject: name}
}

// The journal answers by pages: the deletions are read to the oldest.
func TestTheDeletionsAreReadToTheEnd(t *testing.T) {
	r := newRig(t)
	r.run(2)
	first := r.liveView()
	r.journal(deletion(store.EvTopicDeleted, "the-oldest"))
	evs := []store.NewEvent{deletion(store.EvGroupDeleted, "gone-group")}
	for i := range 999 {
		evs = append(evs, deletion(store.EvTopicDeleted, fmt.Sprintf("gone-%d", i)))
	}
	at := slices.IndexFunc(first.Topology.Topics, func(t source.Topic) bool { return !t.Internal })
	present := first.Topology.Topics[at].Name
	r.journal(append(evs, deletion(store.EvTopicDeleted, present))...)

	gone, unknown, err := r.c.noteGone(r.ctx, first)
	if err != nil || unknown {
		t.Fatal(unknown, err)
	}
	if gone[topicObj("the-oldest")] == 0 || gone[groupObj("gone-group")] == 0 || len(gone) != 1001 {
		t.Errorf("%d deletions, the oldest at %d", len(gone), gone[topicObj("the-oldest")])
	}
	if at, said := gone[topicObj(present)]; said {
		t.Errorf("%s is there, and said deleted at %d", present, at)
	}

	// At a past date, a name that is there today is not said deleted.
	past := *first.Topology
	past.Topics = slices.Delete(slices.Clone(past.Topics), at, at+1)
	r.clk.Advance(time.Minute)
	gone, _, err = r.c.noteGone(r.ctx, &view{At: first.At, Topology: &past})
	if _, said := gone[topicObj(present)]; err != nil || said || len(gone) != 1001 {
		t.Errorf("past: %d, %v said %v, %v", len(gone), present, said, err)
	}

	// A journal that cannot be read is said, it does not pass for one without deletions.
	r.reg.Close()
	if _, _, err := r.c.noteGone(r.ctx, &view{At: first.At, Topology: first.Topology}); err == nil {
		t.Error("no error from a closed history")
	}
}

// A reading that lacks a part of the cluster writes deletions that did not happen: none is said.
func TestAnIncompleteReadingDeletesNothing(t *testing.T) {
	r, _, lag := laggingRig(t)
	r.journal(deletion(store.EvTopicDeleted, "ghost"))
	gone, unknown, err := r.c.noteGone(r.ctx, r.liveView())
	if err != nil || unknown || gone[topicObj("ghost")] == 0 {
		t.Fatal(gone, unknown, err)
	}
	lag.setLose(losing)
	r.run(2)
	gone, unknown, err = r.c.noteGone(r.ctx, r.liveView())
	if err != nil || !unknown || len(gone) != 0 {
		t.Errorf("%v %v %v", gone, unknown, err)
	}
}
