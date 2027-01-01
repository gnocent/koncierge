package collector

import (
	"context"
	"slices"
	"testing"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

// lateSource is an opinionSource that can read again: better is what the other brokers say (nil: none does better).
type lateSource struct {
	*opinionSource
	better func(*source.Topology)
	calls  int
	readBy *int32
}

func (s *lateSource) ReadAgain(_ context.Context, topo *source.Topology, fresh func(*source.Topology) (bool, error)) (int32, bool, error) {
	s.calls++
	s.readBy = topo.ReadBy
	if s.better == nil {
		return 0, false, nil
	}
	cp := *topo
	cp.Topics = slices.Clone(topo.Topics)
	for i := range cp.Topics {
		cp.Topics[i].Partitions = slices.Clone(cp.Topics[i].Partitions)
	}
	s.better(&cp)
	if ok, err := fresh(&cp); err != nil || !ok {
		return 0, false, err
	}
	topo.Topics = cp.Topics
	return 3, true, nil
}

// moved is the reading after a change of leader of orders/0, one epoch later, with the old leader out of the ISR.
func moved(t *source.Topology) {
	for i := range t.Topics {
		if t.Topics[i].Name != "orders" {
			continue
		}
		p := &t.Topics[i].Partitions[0]
		old := p.Leader
		for _, r := range p.Replicas {
			if r != old {
				p.Leader = r
				break
			}
		}
		p.LeaderEpoch += 5
		p.ISR = slices.DeleteFunc(slices.Clone(p.ISR), func(b int32) bool { return b == old })
	}
}

func (ir *incompleteRig) late() *lateSource {
	ir.t.Helper()
	ls := &lateSource{opinionSource: ir.src}
	ir.coll.SetSource(ls)
	return ls
}

// restartLate restarts the collector on a source that serves, first, the state the history held before the change.
func (ir *incompleteRig) restartLate() *lateSource {
	ir.t.Helper()
	ir.rig.open()
	return ir.late()
}

func (ir *incompleteRig) partitionEvents() int {
	return len(ir.topicEvents(store.EvLeaderChanged)) + len(ir.topicEvents(store.EvISRShrunk)) + len(ir.topicEvents(store.EvISRExpanded))
}

// After a restart, the broker that answers first has not applied a change of leader yet: its older epoch writes no
// false change that the next reading would undo.
func TestALateReadingAfterARestartWritesNoFalseLeaderChange(t *testing.T) {
	ir := newIncompleteRig(t)
	ir.src.cut(moved)
	ir.read()
	want := ir.partitionEvents()
	if want == 0 {
		t.Fatal("the change of leader is not written")
	}
	ls := ir.restartLate()
	ls.better = moved
	ir.src.cut(nil) // the broker that lags: the old epoch
	ir.read()
	if n := ir.partitionEvents(); n != want {
		t.Fatalf("%d events about the partitions after the late reading, want %d: %+v", n, want, ir.topicEvents(store.EvLeaderChanged))
	}
	if ls.calls != 1 {
		t.Errorf("read again %d times, want 1", ls.calls)
	}
	ir.src.cut(moved) // the next reading is the right one
	ir.read()
	if n := ir.partitionEvents(); n != want {
		t.Fatalf("%d events after the right reading, want %d", n, want)
	}
	if ls.calls != 1 {
		t.Errorf("read again %d times, want 1: the right reading is not behind", ls.calls)
	}
}

// No broker does better: the reading is taken as it is (a real step back must not freeze the history).
func TestALateReadingThatNoBrokerImprovesIsTakenAsItIs(t *testing.T) {
	ir := newIncompleteRig(t)
	ir.src.cut(moved)
	ir.read()
	want := ir.partitionEvents()
	ls := ir.restartLate()
	ir.src.cut(nil)
	ir.read()
	if ls.calls != 1 {
		t.Fatalf("read again %d times, want 1", ls.calls)
	}
	if n := ir.partitionEvents(); n <= want {
		t.Errorf("%d events, want more than %d: the reading is taken", n, want)
	}
}

// A reading that is not behind is not read again, and the broker that served it stays the one of the reading.
func TestAHealthyReadingIsNotReadAgainAndKeepsItsBroker(t *testing.T) {
	ir := newIncompleteRig(t)
	ls := ir.late()
	id := int32(2)
	ir.src.cut(func(t *source.Topology) { t.ReadBy = &id })
	ir.read()
	if ls.calls != 0 {
		t.Fatalf("read again %d times, want 0", ls.calls)
	}
	ir.src.cut(moved)
	ir.read()
	ir.src.cut(func(t *source.Topology) { moved(t); t.ReadBy = &id })
	ir.read()
	if ls.calls != 0 {
		t.Fatalf("read again %d times", ls.calls)
	}
	// behind, and improved: ReadBy is still the first broker
	ls.better = moved
	ir.src.cut(func(t *source.Topology) { t.ReadBy = &id })
	ir.read()
	if ls.calls != 1 || ls.readBy == nil || *ls.readBy != id {
		t.Fatalf("calls %d, readBy %v", ls.calls, ls.readBy)
	}
	if rb := ir.coll.Latest().Topology.ReadBy; rb == nil || *rb != id {
		t.Errorf("ReadBy %v, want %d", rb, id)
	}
}
