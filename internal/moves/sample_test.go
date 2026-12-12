package moves

import (
	"testing"
	"time"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

func (k *rig) samples(id int64) []store.MoveSample {
	k.t.Helper()
	got, err := k.st.MoveSamples(k.ctx, id, 0)
	if err != nil {
		k.t.Fatal(err)
	}
	return got
}

// seen is a capture whose sizes were read at the date given.
func (k *rig) seen(at time.Time) {
	k.t.Helper()
	k.read()
	k.topo.LogDirsAt = at.UnixMilli()
}

// Three captures on the same sizes make one reading; sizes read again make another.
func TestSampleOnePerReadingOfTheSizes(t *testing.T) {
	k := newRig(t, busy)
	id := k.start(k.items("t"))
	k.clk.Advance(Every)
	read1 := k.clk.Now()
	k.seen(read1)
	for range 3 {
		k.step()
		k.clk.Advance(time.Second)
	}
	got := k.samples(id)
	if len(got) != 1 || got[0].At != read1.UnixMilli() || !got[0].Running || got[0].Rate != 1<<30 {
		t.Fatalf("three captures on the same sizes: %+v", got)
	}
	k.seen(k.clk.Now())
	k.step()
	k.clk.Advance(Every)
	k.seen(k.clk.Now())
	k.step()
	got = k.samples(id)
	if len(got) != 3 || got[2].At <= got[1].At {
		t.Fatalf("sizes read again: %+v", got)
	}
	last := got[len(got)-1]
	if last.Copied <= 0 || last.Copied > 120*1000 {
		t.Errorf("the copied bytes of the reading: %d", last.Copied)
	}
}

// A pause is a reading like another, noted as paused: Kafka finishes what it was sent, and the speed that is measured then is
// not the job's.
func TestSampleNotesThePause(t *testing.T) {
	k := newRig(t, busy)
	id := k.start(k.items("t"))
	k.clk.Advance(Every)
	k.seen(k.clk.Now())
	k.step()
	if err := k.r.Pause(k.ctx, "alice", id); err != nil {
		t.Fatal(err)
	}
	k.clk.Advance(Every)
	k.seen(k.clk.Now())
	k.step()
	got := k.samples(id)
	if len(got) != 2 || !got[0].Running || got[1].Running {
		t.Errorf("readings: %+v", got)
	}
}

// Nothing is read while the runner waits for the cluster to be told apart; sizes read before the job existed are left out.
func TestSampleWaitsForTheGuardAndForTheJob(t *testing.T) {
	k := newRig(t, busy)
	id := k.start(k.items("t"))
	k.seen(k.clk.Now().Add(-time.Hour))
	k.step()
	if got := k.samples(id); len(got) != 0 {
		t.Errorf("sizes of before the job: %+v", got)
	}
	k.clk.Advance(Every)
	k.seen(k.clk.Now())
	k.r.GuardStart(func() bool { return true })
	k.step()
	if got := k.samples(id); len(got) != 0 {
		t.Errorf("a reading during the guard: %+v", got)
	}
	k.r.GuardStart(func() bool { return false })
	k.step()
	if got := k.samples(id); len(got) != 1 {
		t.Errorf("the guard lifted: %+v", got)
	}
}

// A runner that starts again on the same data (Reopen) does not write a second reading of sizes already read.
func TestSampleNoDoubleAfterReopen(t *testing.T) {
	k := newRig(t, busy)
	id := k.start(k.items("t"))
	k.clk.Advance(Every)
	k.seen(k.clk.Now())
	k.step()
	again := New("c1", k.c, k.st, func() *source.Topology { return k.topo }, k.clk, k.r.log)
	if err := again.Reopen(k.ctx); err != nil {
		t.Fatal(err)
	}
	if err := again.Step(k.ctx); err != nil {
		t.Fatal(err)
	}
	if got := k.samples(id); len(got) != 1 {
		t.Errorf("readings: %+v", got)
	}
}

// At its end a job keeps 300 readings: the first, the last, and both sides of its pauses.
func TestSampleReducedAtTheEnd(t *testing.T) {
	k := newRig(t, busy)
	id := k.start(k.items("t"))
	base := k.clk.Now().UnixMilli()
	for i := range 1000 {
		m := store.MoveSample{At: base + int64(i)*30_000, Copied: int64(i), Running: i < 400 || i >= 500, Receivers: 1, Rate: 10}
		if err := k.st.AddMoveSample(k.ctx, id, m); err != nil {
			t.Fatal(err)
		}
	}
	if j := k.run(id); j.State != store.MoveDone {
		t.Fatalf("%+v", j)
	}
	got := k.samples(id)
	if len(got) > samples || len(got) < samples-5 {
		t.Errorf("%d readings kept", len(got))
	}
	if got[0].At != base {
		t.Errorf("the first reading is lost: %+v", got[0])
	}
}

// A reading says how many of the receivers the collection had set aside, whose sizes it kept: the speed is not measured on them,
// and the estimate of the job says the measure partial, naming them.
func TestSampleNotesTheReceiversSetAside(t *testing.T) {
	k := newRig(t, busy)
	id := k.start(k.items("t"))
	k.clk.Advance(Every)
	k.seen(k.clk.Now())
	k.step()
	moving, err := k.st.MoveItems(k.ctx, id, store.ItemMoving, 100, 0)
	if err != nil || len(moving) == 0 || len(Receivers(moving)) == 0 {
		t.Fatalf("nothing in progress after the first step: %v", err)
	}
	k.clk.Advance(Every)
	k.seen(k.clk.Now())
	k.topo.LogDirsKept = Receivers(moving)[:1]
	k.step()
	got := k.samples(id)
	if len(got) != 2 || got[0].Muted != 0 || got[1].Muted != 1 {
		t.Fatalf("readings: %+v", got)
	}
	if left := mutedReceivers(moving, k.topo.LogDirsKept); len(left) != 1 || left[0] != k.topo.LogDirsKept[0] {
		t.Errorf("receivers set aside: %v", left)
	}
}

// The sizes stop being read for 90 minutes: the progress of the job says the measure interrupted, with the date of the last reading,
// and no end that would slide with the clock.
func TestProgressSaysTheMeasureInterruptedWhenNoSizesAreReadAnymore(t *testing.T) {
	k := newRig(t, busy)
	id := k.start(k.items("t"))
	var last time.Time
	for range 5 {
		k.clk.Advance(30 * time.Second)
		last = k.clk.Now()
		k.seen(last)
		k.topo.LogDirsEvery = 30_000
		k.step()
	}
	if got := k.samples(id); len(got) < 3 {
		t.Fatalf("readings: %+v", got)
	} else {
		last = time.UnixMilli(got[len(got)-1].At) // the job ends quickly on the simulator: its last reading may be before the last capture
	}
	job, err := k.st.MoveJobByID(k.ctx, "c1", id)
	if err != nil {
		t.Fatal(err)
	}
	job.State = store.MoveRunning // the copy of the simulator is done at once; the job is followed as if it went on
	for _, silence := range []time.Duration{time.Minute, 30 * time.Minute, 90 * time.Minute} {
		k.clk.Set(last.Add(silence))
		p, _, _, err := k.r.Progress(k.ctx, job)
		if err != nil || p.ETA == nil {
			t.Fatalf("progress: %+v %v", p, err)
		}
		interrupted := silence > 90*time.Second
		if (p.ETA.State == ETAInterrupted) != interrupted || interrupted && (p.ETA.EndMs != 0 || p.ETA.SizesAt != last.UnixMilli()) {
			t.Errorf("%v without a reading: %+v", silence, p.ETA)
		}
	}
}
