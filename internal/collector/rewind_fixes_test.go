package collector

import (
	"context"
	"sync"
	"testing"
	"time"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

// A rewind that the other cycle stages while a capture is being written is not lost: the capture takes the
// rewinds it read, and gives back for good only those (the offsets and the topology are collected by
// different goroutines, and the write to the history takes time).
func TestARewindStagedDuringTheWriteOfACaptureIsKept(t *testing.T) {
	r := newRewindRig(t, nil)
	r.steps(2)
	r.commits(map[int32]int64{0: 40, 1: 1000, 2: 1000})
	r.coll.CollectOffsets(r.ctx) // stages the rewind of the partition 0
	r.clk.Advance(30 * time.Second)
	// The capture is made by hand (a cycle of the topology would take the rewind and give it back at once).
	later := func() *source.Topology {
		topo := *r.coll.Latest().Topology
		topo.At = r.clk.Now().UnixMilli()
		return &topo
	}

	told, done := r.coll.rewindsFor(later())
	if len(told) != 1 || told[0].Partitions[0].Partition != 0 {
		t.Fatalf("the capture must tell the first rewind: %+v", told)
	}
	// While it is written, a sample of the other cycle sees another one.
	at := r.clk.Now().UnixMilli()
	before := &source.OffsetsSample{At: at, Commits: map[string]map[string]map[int32]int64{"app": {"clickstream": {1: 1000}}}}
	after := &source.OffsetsSample{At: at + 15_000, Commits: map[string]map[string]map[int32]int64{"app": {"clickstream": {1: 70}}}}
	r.coll.rewindSample(before, after)
	done()

	r.clk.Advance(time.Minute)
	next, done := r.coll.rewindsFor(later())
	done()
	if len(next) != 1 || next[0].Partitions[0].Partition != 1 || next[0].Partitions[0].New != 70 {
		t.Fatalf("the rewind staged during the write was lost: %+v", next)
	}
}

// auditsOfKoncierge writes the audit entry of a reset of the group "app" to 40 on the three partitions.
func (r *rewindRig) auditReset() {
	r.t.Helper()
	var changes []map[string]any
	for p := range 3 {
		changes = append(changes, map[string]any{"group": "app", "topic": "clickstream", "partition": p, "old": 1000, "new": 40})
	}
	if err := r.st.Audit(r.ctx, "m.durand", "action.offsets.reset", "demo/app", map[string]any{"changes": changes}); err != nil {
		r.t.Fatal(err)
	}
}

// A reset by Koncierge that lasts longer than the 10 seconds that a rewind waits for its audit entry (which is
// written after the commits) is still its own: while an action of Koncierge writes the positions of the group, the
// rewind waits for its end.
func TestARewindWhileKonciergeStillWritesWaitsForItsAuditEntry(t *testing.T) {
	r := newRewindRig(t, nil)
	r.steps(2)
	r.coll.WritingOffsets("app")
	r.commits(map[int32]int64{0: 40, 1: 40, 2: 40})
	r.steps(3) // 90 seconds: the write goes on
	if got := r.rewinds(); len(got) != 0 {
		t.Fatalf("told while the action still writes: %+v", got)
	}
	r.auditReset() // the action is over: the entry, then the end of the write
	r.coll.DoneWritingOffsets("app")
	r.steps(2)
	got := r.rewinds()
	if len(got) != 1 {
		t.Fatalf("events: %+v", got)
	}
	if d := detailsOf(t, got[0]); d.By != "koncierge" || d.AuditID == 0 {
		t.Errorf("by %q: %s", d.By, got[0].Details)
	}
}

// An action that never ends (a request that did not come back) does not hold the rewind for good: after the bound,
// it is told, and from outside, since nothing proves otherwise.
func TestARewindIsNotHeldForeverByAWriteThatDoesNotEnd(t *testing.T) {
	r := newRewindRig(t, nil)
	r.steps(2)
	r.coll.WritingOffsets("app")
	r.commits(map[int32]int64{0: 40, 1: 40, 2: 40})
	r.steps(10) // five minutes
	if got := r.rewinds(); len(got) != 0 {
		t.Fatalf("told after 5 minutes: %+v", got)
	}
	r.steps(14) // twelve minutes in all
	got := r.rewinds()
	if len(got) != 1 {
		t.Fatalf("events after the bound: %+v", got)
	}
	if d := detailsOf(t, got[0]); d.By != "outside" {
		t.Errorf("by %q: %s", d.By, got[0].Details)
	}
}

// slowAudits is an audit trail whose reading lasts until the test lets it go.
type slowAudits struct {
	entered, release chan struct{}
}

func (a slowAudits) AuditsOf(ctx context.Context, target string, limit int, before int64) ([]store.AuditEntry, error) {
	close(a.entered)
	<-a.release
	return nil, nil
}

// The audit trail is read without the lock of the rewinds (up to 5 s a rewind): the samples of the offsets, which stage
// the rewinds under that lock, do not wait for it.
func TestTheAuditTrailIsNotReadUnderTheLockOfTheRewinds(t *testing.T) {
	r := newRewindRig(t, nil)
	r.steps(2)
	r.commits(map[int32]int64{0: 40, 1: 1000, 2: 1000})
	r.coll.CollectOffsets(r.ctx)
	r.clk.Advance(30 * time.Second)
	audits := slowAudits{entered: make(chan struct{}), release: make(chan struct{})}
	r.coll.SetAudits(audits)
	topo := *r.coll.Latest().Topology
	topo.At = r.clk.Now().UnixMilli()

	var wg sync.WaitGroup
	wg.Go(func() { r.coll.rewindsFor(&topo) })
	select {
	case <-audits.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the audit trail was not read")
	}
	staged := make(chan struct{})
	go func() {
		r.coll.rewindSample(&source.OffsetsSample{At: 1}, &source.OffsetsSample{At: 2})
		close(staged)
	}()
	select {
	case <-staged:
	case <-time.After(2 * time.Second):
		t.Error("a sample of the offsets waits for the reading of the audit trail")
	}
	close(audits.release)
	wg.Wait()
}
