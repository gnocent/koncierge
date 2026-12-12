package collector

import (
	"bytes"
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/sim"
)

func (r *rig) behind(group, topic string) *diag.Behind {
	r.t.Helper()
	for _, g := range r.coll.Live().Lags {
		if g.Group == group && g.Topic == topic {
			return g.Behind
		}
	}
	r.t.Fatalf("no lag for %s on %s", group, topic)
	return nil
}

// A restart keeps the bounds of a delay. Started over, the upper one stays open
// and the age falls back to what the new run has seen: a loss risk already
// notified would end by mistake, and the next one would stay silent.
func TestRestartKeepsTheBounds(t *testing.T) {
	r := newRig(t)
	r.run(8)
	if err := r.sim.SetGroupBehaviour("billing", sim.Stopped); err != nil {
		t.Fatal(err)
	}
	r.run(40)
	before := r.behind("billing", "orders")
	if before == nil || before.Open {
		t.Fatalf("before the restart: %+v", before)
	}
	r.coll.flush(r.ctx)
	r.hist.Close()
	r.open()
	r.run(1)
	after := r.behind("billing", "orders")
	if after == nil || after.Open {
		t.Fatalf("after the restart: %+v", after)
	}
	if after.Age() < before.Age() {
		t.Errorf("the delay went back: %+v then %+v", before, after)
	}
}

// Marks that cannot be read start over: the bounds widen, the collection goes on.
func TestCorruptEndsStartOver(t *testing.T) {
	r := newRig(t)
	r.run(8)
	if err := r.hist.PutMarks(r.ctx, []byte{0xff, 0xff, 0xff}); err != nil {
		t.Fatal(err)
	}
	r.hist.Close()
	r.open()
	r.run(2)
	if h := r.coll.Health(); !h.LastOffsetsOK {
		t.Errorf("health: %+v", h)
	}
	if len(r.coll.ends) == 0 {
		t.Error("no marks after the restart")
	}
}

func TestEndsRoundTrip(t *testing.T) {
	var a, b marks
	for i := range int64(200) {
		a = a.observe(i*i*7, i*15_000, i*15_000+40)
		b = b.observe(i*3, i*15_000+5, i*15_000+90)
	}
	ends := map[string]*topicMarks{
		"orders": {seen: 42, parts: map[int32]marks{0: a, 1: b}},
		"empty":  {seen: 7, parts: map[int32]marks{}},
	}
	data := encodeEnds(ends)
	got, err := decodeEnds(data)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, ends) {
		t.Errorf("read back: %+v", got)
	}
	for i := range data {
		if _, err := decodeEnds(data[:i]); err == nil {
			t.Fatalf("cut at %d of %d: no error", i, len(data))
		}
	}
	if _, err := decodeEnds(append(data, 0)); err == nil {
		t.Error("a byte too many: no error")
	}
}

// What a flush writes at 100,000 partitions, each with a fortnight of readings.
func TestEndsCost(t *testing.T) {
	for _, perCycle := range []int64{10, 100_000} {
		var m marks
		for i := range int64(15 * 24 * 240) {
			m = m.observe(i*perCycle, i*15_000, i*15_000+50)
		}
		ends := make(map[string]*topicMarks, 25_000)
		for i := range 25_000 {
			parts := make(map[int32]marks, 4)
			for p := range int32(4) {
				parts[p] = m
			}
			ends[fmt.Sprintf("team-%05d.events", i)] = &topicMarks{seen: 1, parts: parts}
		}
		at := time.Now()
		data := encodeEnds(ends)
		took := time.Since(at)
		t.Logf("%d messages a cycle: %d marks a partition, %.1f MiB, encoded in %v", perCycle, len(m), float64(len(data))/(1<<20), took)
	}
}

// The end marks, tens of MiB on a large cluster, are written once an hour and
// not at each flush.
func TestMarksWrittenHourly(t *testing.T) {
	r := newRig(t)
	r.run(4)
	r.coll.flush(r.ctx)
	first, err := r.hist.Marks(r.ctx)
	if err != nil || len(first) == 0 {
		t.Fatalf("marks not written: %v", err)
	}
	r.run(20) // 5 minutes
	r.coll.flush(r.ctx)
	if again, _ := r.hist.Marks(r.ctx); !bytes.Equal(again, first) {
		t.Error("written again within the hour")
	}
	r.clk.Advance(marksInterval)
	r.run(1)
	r.coll.flush(r.ctx)
	if later, _ := r.hist.Marks(r.ctx); bytes.Equal(later, first) {
		t.Error("not written after an hour")
	}
}

// A clean stop writes the marks, whenever the last write was.
func TestCleanStopWritesTheMarks(t *testing.T) {
	r := newRig(t)
	r.coll.marksAt = r.clk.Now() // as if just written
	ctx, cancel := context.WithCancel(r.ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.coll.Run(ctx)
	}()
	waitFor(t, "a first reading", func() bool { return r.coll.Latest().Offsets != nil })
	cancel()
	<-done
	if data, err := r.hist.Marks(r.ctx); err != nil || len(data) == 0 {
		t.Errorf("marks not written at the stop: %d bytes, %v", len(data), err)
	}
}

// behindSpec is a cluster with one topic and some groups, the topic created a second before the
// start so that the truth knows every message of it.
func behindSpec(t *testing.T, topic sim.TopicSpec, groups ...sim.GroupSpec) sim.Spec {
	t.Helper()
	spec, err := sim.Preset("small")
	if err != nil {
		t.Fatal(err)
	}
	topic.Name, topic.Age = "t", time.Second
	spec.Topics = []sim.TopicSpec{topic}
	spec.Groups = groups
	return spec
}

// A group stopped for longer than anything the series keep (3 h at 15 s, 72 h at 60 s) is still
// dated by the marks, which hold a fortnight: the true delay stays within the bounds, closed, over
// eighty hours and across a restart. It takes a long run: skipped with -short.
func TestStoppedBeyondTheWindows(t *testing.T) {
	if testing.Short() {
		t.Skip("80 simulated hours")
	}
	r := newTruthRig(t, behindSpec(t, sim.TopicSpec{Partitions: 3, RateMsgsPerSec: 30},
		sim.GroupSpec{Name: "up", Topics: []string{"t"}}, sim.GroupSpec{Name: "gone", Topics: []string{"t"}}), "t", 5*time.Second)
	r.advance(10*time.Minute, true, 15*time.Second)
	if err := r.src.SetGroupBehaviour("gone", sim.Stopped); err != nil {
		t.Fatal(err)
	}
	r.advance(80*time.Hour, true, time.Hour)
	b, _ := r.bounds("gone")
	if width := b.hi - b.lo; b.open || b.hi < 79*3600_000 || width > b.hi/2 {
		t.Fatalf("after 80 hours: %+v", b)
	}
	r.report("80h")

	// A clean restart keeps what was known: the same bounds, a reading later.
	r.restart()
	r.advance(15*time.Second, true, 15*time.Second)
	if after, _ := r.bounds("gone"); after.open || after.lo < b.lo {
		t.Errorf("after the restart: %+v, before %+v", after, b)
	}

	// Marks lost: the group has no known end, and the bounds say it. The lower one is what the
	// new run has seen, true and short; nothing claims an upper one.
	r.coll.marksAt = time.Time{}
	r.coll.flush(r.ctx)
	if err := r.hist.PutMarks(r.ctx, []byte{}); err != nil {
		t.Fatal(err)
	}
	r.hist.Close()
	r.open()
	r.advance(2*time.Minute, true, 15*time.Second)
	lost, _ := r.bounds("gone")
	if !lost.open || lost.lo > 3*60_000 {
		t.Errorf("marks lost: the bounds should be open and say only what the new run saw: %+v", lost)
	}
}

// Koncierge is down while a group stops and for days after: its first readings date the group
// across the gap, wide and true. After a crash the marks of the last write are what it has.
func TestStoppedWhileKonciergeIsDown(t *testing.T) {
	for _, crash := range []bool{false, true} {
		name := map[bool]string{false: "clean stop", true: "crash"}[crash]
		t.Run(name, func(t *testing.T) {
			r := newTruthRig(t, behindSpec(t, sim.TopicSpec{Partitions: 3, RateMsgsPerSec: 30},
				sim.GroupSpec{Name: "up", Topics: []string{"t"}}, sim.GroupSpec{Name: "gone", Topics: []string{"t"}}), "t", 5*time.Second)
			r.advance(30*time.Minute, true, 15*time.Second)
			r.coll.flush(r.ctx) // the marks of this hour
			r.advance(3*time.Hour, true, 15*time.Second)
			if err := r.src.SetGroupBehaviour("gone", sim.Stopped); err != nil {
				t.Fatal(err)
			}
			r.advance(20*time.Minute, true, 15*time.Second)
			if crash {
				r.hist.Close()
				r.open()
			} else {
				r.restart()
			}
			r.advance(5*24*time.Hour, false, 0) // nobody reads
			r.advance(30*time.Minute, true, 15*time.Second)
			// The bounds held at every reading (advance checks them). What a crash costs is the
			// lower one: the marks of the last write know nothing of where the group stopped, so
			// the group is dated from the first reading of the new run, and the upper bound is
			// the gap.
			b, ok := r.bounds("gone")
			if !ok || b.open || b.hi < 5*24*3600_000 || (!crash && b.lo < 5*24*3600_000) {
				t.Errorf("after the gap: %+v", b)
			}
			r.report("down/" + map[bool]string{false: "clean", true: "crash"}[crash])
		})
	}
}

// A topic that deletes after an hour has lost the message a stopped group was to read: the
// delay is still the age of that message, and the bounds still hold it, across a restart.
func TestStoppedBeyondAShortRetention(t *testing.T) {
	r := newTruthRig(t, behindSpec(t, sim.TopicSpec{Partitions: 2, RateMsgsPerSec: 20, Retention: time.Hour},
		sim.GroupSpec{Name: "up", Topics: []string{"t"}}, sim.GroupSpec{Name: "gone", Topics: []string{"t"}}), "t", time.Second)
	r.advance(10*time.Minute, true, 15*time.Second)
	if err := r.src.SetGroupBehaviour("gone", sim.Stopped); err != nil {
		t.Fatal(err)
	}
	r.advance(5*time.Hour, true, 15*time.Second)
	for _, g := range r.coll.Live().Lags {
		if g.Group == "gone" && !g.Lost {
			t.Errorf("a group beyond the retention is not said lost: %+v", g)
		}
	}
	r.restart()
	r.advance(5*time.Minute, true, 15*time.Second)
	r.report("ret1h")
}

// Koncierge down for a while and back: the first reading dates a group that has caught up from a
// mark the gap long, so its upper bound is the gap, true and wide; the second reading is tight
// again. The retention reads the upper bound, so the gap may name a healthy group at risk for
// that one reading: it is logged, the notes say it.
func TestACaughtUpGroupAfterAGap(t *testing.T) {
	const keep = time.Hour
	r := newTruthRig(t, behindSpec(t, sim.TopicSpec{Partitions: 3, RateMsgsPerSec: 30, Retention: keep},
		sim.GroupSpec{Name: "up", Topics: []string{"t"}}), "t", time.Second)
	r.advance(20*time.Minute, true, 15*time.Second)
	r.restart()
	r.advance(50*time.Minute, false, 0)
	age := func() (b boundsOf, atRisk bool) {
		for _, g := range r.coll.Live().Lags {
			if g.Group == "up" {
				return boundsOf{g.Behind.Lo, g.Behind.Hi, g.Behind.Open}, diag.AtRisk(g)
			}
		}
		t.Fatal("no lag")
		return
	}
	r.coll.CollectTopology(r.ctx)
	r.coll.CollectOffsets(r.ctx)
	r.verify()
	first, risk := age()
	t.Logf("first reading after 50 minutes down: bounds %+v, retention risk %v", first, risk)
	if first.hi < 49*60_000 {
		t.Errorf("the gap is not in the upper bound: %+v", first)
	}
	r.advance(15*time.Second, true, 15*time.Second)
	r.advance(15*time.Second, true, 15*time.Second)
	if second, risk := age(); second.open || second.hi > 60_000 || risk {
		t.Errorf("not tight again at the second reading: %+v, retention risk %v", second, risk)
	}
}
