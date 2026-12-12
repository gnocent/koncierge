package collector

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/offsetstream"
	"koncierge/internal/series"
	"koncierge/internal/sim"
)

// The series of the commits of a group (v9, point 5): the commits that the stream of
// __consumer_offsets read in each slice of 30 s, kept at 30 s for retention.fine and as the mean of each
// five minutes for retention.aggregates. The oracle is the number the fake stream is made to have read.

// total sets what the stream has read so far of a group: its count of commits, and whether the group has a
// commit of a version the reading does not know.
func (f *fakeStream) total(group string, n uint64, untracked bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	gi := f.groups[group]
	gi.Name, gi.CommitsTotal, gi.CommitsUntracked = group, n, untracked
	f.groups[group] = gi
}

// forgetGroup removes a group from the stream, as the sweep does with a group idle for the whole window.
func (f *fakeStream) forgetGroup(group string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.groups, group)
}

// commitsRig is a collector on a live fake stream, with a capture taken at the start (a Monday at noon, on a
// boundary of 30 s): the groups of the preset are known, and the clock is on a boundary.
type commitsRig struct {
	*rig
	fs *fakeStream
}

func newCommitsRig(t *testing.T) *commitsRig {
	t.Helper()
	r := newRig(t)
	fs := newFakeStream(offsetstream.Live)
	r.withStream(fs)
	r.coll.CollectTopology(r.ctx)
	return &commitsRig{r, fs}
}

// tick lets 30 s pass, sets what the stream has read by then, and takes the boundary.
func (c *commitsRig) tick(totals map[string]uint64) {
	c.t.Helper()
	for g, n := range totals {
		c.fs.total(g, n, false)
	}
	c.clk.Advance(30 * time.Second)
	c.coll.CollectCommits(c.ctx)
}

// at is the point of a slice of a group, in thousandths, at a step; ok is false where the series has none.
func (c *commitsRig) at(group string, step int32, slice time.Time) (int64, bool) {
	c.t.Helper()
	b, err := c.coll.Series(c.ctx, KindGroupCommits, group, step, slice.Unix()-int64(StepAgg), slice.Unix()+int64(StepAgg))
	if err != nil {
		c.t.Fatal(err)
	}
	return b.At(slice.Unix())
}

func (c *commitsRig) points(group string, step int32) []series.Point {
	c.t.Helper()
	b, err := c.coll.Series(c.ctx, KindGroupCommits, group, step, start.Unix()-3600, c.clk.Now().Unix()+3600)
	if err != nil {
		c.t.Fatal(err)
	}
	return b.Points(start.Unix()-3600, c.clk.Now().Unix()+3600)
}

// The commits of a group are counted by slice of 30 s, from the difference between two readings of what the
// stream has read: the first boundary gives the reference and no point, the slice that follows has its count,
// stamped at its beginning, and a slice without a commit read while the stream is live is a zero.
func TestCommitsSeriesIsWrittenBySliceOf30Seconds(t *testing.T) {
	r := newCommitsRig(t)
	r.fs.total("billing", 100, false)
	r.coll.CollectCommits(r.ctx) // 12:00:00, the reference
	if got := r.points("billing", StepCommits); len(got) != 0 {
		t.Fatalf("a point at the first boundary, which has nothing to compare with: %v", got)
	}
	r.tick(map[string]uint64{"billing": 136}) // 12:00:30
	r.tick(map[string]uint64{"billing": 136}) // 12:01:00
	r.tick(map[string]uint64{"billing": 150}) // 12:01:30
	want := []series.Point{{T: start.Unix(), V: 36_000}, {T: start.Unix() + 30, V: 0}, {T: start.Unix() + 60, V: 14_000}}
	got := r.points("billing", StepCommits)
	if len(got) != len(want) {
		t.Fatalf("points %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("point %d: %v, want %v", i, got[i], want[i])
		}
	}
	// The same slices at 5 minutes: the mean per slice of 30 s, in thousandths, in the slot of the five minutes.
	mean, ok := r.at("billing", StepAgg, start)
	if !ok || mean != 16_667 {
		t.Errorf("mean of the five minutes: %d %v, want 16667 (50 commits over 3 slices)", mean, ok)
	}
	// Another group of the capture that the stream does not hold has made no commit: a zero it read.
	if v, ok := r.at("analytics", StepCommits, start); !ok || v != 0 {
		t.Errorf("a group without a commit while the stream is live: %d %v, want a zero", v, ok)
	}
}

// A stream above the ceiling of the commits gives up the offsets and keeps counting the commits, by group: the
// slices that it spans are as right as the others, with no hole at either end of the cap.
func TestCommitsSeriesGoesOnWhileTheStreamIsCapped(t *testing.T) {
	r := newCommitsRig(t)
	r.fs.total("billing", 0, false)
	r.coll.CollectCommits(r.ctx)
	r.tick(map[string]uint64{"billing": 10})
	r.fs.mu.Lock()
	r.fs.capped = r.clk.Now()
	r.fs.mu.Unlock()
	r.tick(map[string]uint64{"billing": 40})
	r.tick(map[string]uint64{"billing": 90})
	r.fs.mu.Lock()
	r.fs.capped = time.Time{}
	r.fs.mu.Unlock()
	r.tick(map[string]uint64{"billing": 95})
	for k, want := range []int64{10_000, 30_000, 50_000, 5_000} {
		if v, ok := r.at("billing", StepCommits, start.Add(time.Duration(k)*30*time.Second)); !ok || v != want {
			t.Errorf("slice %d: %d %v, want %d", k, v, ok, want)
		}
	}
}

// A boundary taken twice (a timer that fires a hair early) is taken once: what was read between the two calls
// belongs to the slice that follows.
func TestCommitsSeriesTakesABoundaryOnce(t *testing.T) {
	r := newCommitsRig(t)
	r.fs.total("billing", 0, false)
	r.coll.CollectCommits(r.ctx)             // b0
	r.tick(map[string]uint64{"billing": 10}) // b1: slice 0 has 10
	r.fs.total("billing", 14, false)         // read a moment after the boundary
	r.coll.CollectCommits(r.ctx)             // b1 again: nothing
	r.tick(map[string]uint64{"billing": 20}) // b2: slice 1 has the 10 that follow the 10 of b1
	for k, want := range []int64{10_000, 10_000} {
		if v, ok := r.at("billing", StepCommits, start.Add(time.Duration(k)*30*time.Second)); !ok || v != want {
			t.Errorf("slice %d: %d %v, want %d", k, v, ok, want)
		}
	}
}

// The slices go to the store with the others, and a restart takes up where the store stopped.
func TestCommitsSeriesIsPersisted(t *testing.T) {
	r := newCommitsRig(t)
	r.fs.total("billing", 0, false)
	r.coll.CollectCommits(r.ctx)
	for i := range 4 {
		r.tick(map[string]uint64{"billing": uint64(10 * (i + 1))})
	}
	r.coll.flush(r.ctx)
	blocks, err := r.hist.GetSeries(r.ctx, KindGroupCommits, "billing", start.Unix(), r.clk.Now().Unix())
	if err != nil {
		t.Fatal(err)
	}
	steps := map[int32]int{}
	for _, b := range blocks {
		steps[b.Step]++
	}
	if steps[StepCommits] != 1 || steps[StepAgg] != 1 {
		t.Fatalf("blocks by step: %v, want one at 30 s and one at 5 min", steps)
	}
	r.hist.Close()
	r.open()
	if got := r.points("billing", StepCommits); len(got) != 4 || got[3].V != 10_000 {
		t.Errorf("after a restart: %v", got)
	}
}

// A slice that was not read is not a slice without commits: while the stream is not live, or when it is not
// the same reading from one boundary to the next, there is no point. Nor is there one for the slices of the
// time Koncierge was stopped.
func TestCommitsSeriesHasNoPointForASliceNotRead(t *testing.T) {
	r := newCommitsRig(t)
	n := uint64(0)
	step := func(by uint64) { n += by; r.tick(map[string]uint64{"billing": n}) }
	slice := func(k int) time.Time { return start.Add(time.Duration(k) * 30 * time.Second) }
	present := func(k int) bool { _, ok := r.at("billing", StepCommits, slice(k)); return ok }

	r.fs.total("billing", 0, false)
	r.coll.CollectCommits(r.ctx) // b0, the reference
	step(5)                      // b1: slice 0 read
	r.fs.setState(offsetstream.Failing)
	step(0) // b2: failing, nothing
	r.fs.setState(offsetstream.Live)
	step(7) // b3: live again, a new reference
	step(7) // b4: slice 3 read
	// Koncierge is stopped for three boundaries.
	r.clk.Advance(90 * time.Second)
	n += 20 // commits written meanwhile, which nobody counted by slice
	r.fs.total("billing", n, false)
	r.coll.CollectCommits(r.ctx) // b7, a new reference
	step(3)                      // b8: slice 7 read
	// A loss of data reported by the stream: what it read before is not what follows.
	r.fs.mu.Lock()
	r.fs.gaps++
	r.fs.mu.Unlock()
	step(9) // b9: new reference
	step(2) // b10: slice 9 read
	// Another stream (it was opened again): its counts begin over.
	r.fs.mu.Lock()
	r.fs.started = r.fs.started.Add(time.Minute)
	r.fs.mu.Unlock()
	n = 0
	step(4) // b11: new reference
	step(6) // b12: slice 11 read
	// The stream failed and recovered between two boundaries, live at both: the commits it caught up on are in
	// the slice, which says nothing of the commits of a slice of 30 s.
	r.fs.mu.Lock()
	r.fs.errs++
	r.fs.mu.Unlock()
	step(40) // b13: slice 12 not read, a new reference
	step(8)  // b14: slice 13 read

	want := map[int]bool{0: true, 1: false, 2: false, 3: true, 4: false, 5: false, 6: false, 7: true, 8: false, 9: true, 10: false, 11: true, 12: false, 13: true}
	for k, w := range want {
		if present(k) != w {
			t.Errorf("slice %d (%s): present %v, want %v", k, slice(k).Format("15:04:05"), present(k), w)
		}
	}
	for k, w := range map[int]int64{0: 5_000, 3: 7_000, 7: 3_000, 9: 2_000, 11: 6_000, 13: 8_000} {
		if v, _ := r.at("billing", StepCommits, slice(k)); v != w {
			t.Errorf("slice %d: %d, want %d", k, v, w)
		}
	}
}

// The commits of a group whose commits are those of the captures have no series: the stream is not read, is
// refused or fails, the group has a commit of a version the reading does not know, or the stream has no room
// for every group and this one may be among those it left.
func TestCommitsSeriesHasNothingForAGroupOfTheCaptures(t *testing.T) {
	t.Run("no stream", func(t *testing.T) {
		r := newRig(t)
		r.coll.CollectTopology(r.ctx)
		r.coll.CollectCommits(r.ctx)
		r.clk.Advance(30 * time.Second)
		r.coll.CollectCommits(r.ctx)
		if keys := bufferKeys(r.coll); keys != 0 {
			t.Errorf("%d series without a stream", keys)
		}
	})
	for _, state := range []offsetstream.State{offsetstream.Starting, offsetstream.Denied, offsetstream.Failing, offsetstream.Closed} {
		t.Run(state.String(), func(t *testing.T) {
			r := newCommitsRig(t)
			r.fs.setState(state)
			r.coll.CollectCommits(r.ctx)
			r.tick(map[string]uint64{"billing": 10})
			r.tick(map[string]uint64{"billing": 20})
			if keys := bufferKeys(r.coll); keys != 0 {
				t.Errorf("%d series on a stream that is %s", keys, state)
			}
		})
	}
	t.Run("untracked group", func(t *testing.T) {
		r := newCommitsRig(t)
		r.fs.total("billing", 0, true)
		r.fs.total("payments-svc", 0, false)
		r.coll.CollectCommits(r.ctx)
		r.fs.total("billing", 30, true)
		r.fs.total("payments-svc", 30, false)
		r.clk.Advance(30 * time.Second)
		r.coll.CollectCommits(r.ctx)
		if _, ok := r.at("billing", StepCommits, start); ok {
			t.Error("a point for a group whose commits are those of the captures")
		}
		if v, ok := r.at("payments-svc", StepCommits, start); !ok || v != 30_000 {
			t.Errorf("the other group: %d %v", v, ok)
		}
	})
	t.Run("no room for every group", func(t *testing.T) {
		r := newCommitsRig(t)
		r.fs.mu.Lock()
		r.fs.dropped.Groups = 3
		r.fs.mu.Unlock()
		r.fs.forgetGroup("analytics") // the captures seeded it, the stream had no room for it
		r.fs.total("billing", 0, false)
		r.coll.CollectCommits(r.ctx)
		r.tick(map[string]uint64{"billing": 12})
		if v, ok := r.at("billing", StepCommits, start); !ok || v != 12_000 {
			t.Errorf("a group the stream holds: %d %v", v, ok)
		}
		if _, ok := r.at("analytics", StepCommits, start); ok {
			t.Error("a zero for a group the stream may have left out, with no commit counted")
		}
	})
}

// bufferKeys counts the series of the commits that the collector holds.
func bufferKeys(c *Cluster) int {
	c.bufMu.RLock()
	defer c.bufMu.RUnlock()
	return c.gc30.Len() + c.gc300.Len()
}

// A group that left the stream (idle for the whole window) and comes back is counted from nothing, not from
// what it had.
func TestCommitsSeriesCountsAGroupThatComesBackFromNothing(t *testing.T) {
	r := newCommitsRig(t)
	r.fs.total("billing", 500, false)
	r.coll.CollectCommits(r.ctx)
	r.fs.forgetGroup("billing")
	r.tick(nil) // the stream no longer holds it: no commit
	r.tick(map[string]uint64{"billing": 4})
	if v, ok := r.at("billing", StepCommits, start); !ok || v != 0 {
		t.Errorf("first slice: %d %v, want 0", v, ok)
	}
	if v, ok := r.at("billing", StepCommits, start.Add(30*time.Second)); !ok || v != 4_000 {
		t.Errorf("second slice: %d %v, want 4", v, ok)
	}
}

// A group seen for the first time at a boundary has no reference: its first slice is not guessed.
func TestCommitsSeriesHasNoFirstSliceForAGroupFirstSeen(t *testing.T) {
	r := newCommitsRig(t)
	r.fs.total("billing", 5, false)
	r.coll.CollectCommits(r.ctx) // b0
	// The group "late" is in the capture only from now on, with commits already read.
	if err := r.sim.CreateGroup(sim.GroupSpec{Name: "late", Topics: []string{"orders"}, Members: 1}); err != nil {
		t.Fatal(err)
	}
	r.coll.CollectTopology(r.ctx)
	r.fs.total("late", 80, false)
	r.tick(map[string]uint64{"billing": 9, "late": 90}) // b1
	if _, ok := r.at("late", StepCommits, start); ok {
		t.Error("a count for a slice that began before the group was known")
	}
	r.tick(map[string]uint64{"billing": 9, "late": 95}) // b2
	if v, ok := r.at("late", StepCommits, start.Add(30*time.Second)); !ok || v != 5_000 {
		t.Errorf("the slice after: %d %v", v, ok)
	}
	if v, ok := r.at("billing", StepCommits, start); !ok || v != 4_000 {
		t.Errorf("the group that was known: %d %v", v, ok)
	}
}

// The 30 s are kept for retention.coarse (72 h) and the five minutes for retention.aggregates (15 days), like
// the other series: at 5 h both remain, after 73 h only the five minutes, after 16 days nothing.
func TestCommitsSeriesRetentionFollowsTheOthers(t *testing.T) {
	r := newCommitsRig(t)
	r.fs.total("billing", 0, false)
	r.coll.CollectCommits(r.ctx)
	for i := range 20 {
		r.tick(map[string]uint64{"billing": uint64(10 * (i + 1))})
	}
	r.coll.flush(r.ctx)
	now := r.clk.Now()
	r.coll.prune(r.ctx, now.Add(5*time.Hour))
	blocks, err := r.hist.GetSeries(r.ctx, KindGroupCommits, "billing", start.Unix(), now.Unix())
	if err != nil {
		t.Fatal(err)
	}
	steps := map[int32]int{}
	for _, b := range blocks {
		steps[b.Step]++
	}
	if steps[StepCommits] != 1 || steps[StepAgg] != 1 {
		t.Errorf("blocks by step after 5 h: %v, want the 30 s and the 5 minutes", steps)
	}
	r.coll.prune(r.ctx, now.Add(73*time.Hour))
	if blocks, err = r.hist.GetSeries(r.ctx, KindGroupCommits, "billing", start.Unix(), now.Unix()); err != nil {
		t.Fatal(err)
	}
	steps = map[int32]int{}
	for _, b := range blocks {
		steps[b.Step]++
	}
	if steps[StepCommits] != 0 || steps[StepAgg] != 1 {
		t.Errorf("blocks by step after 73 h: %v, want the 5 minutes only", steps)
	}
	r.coll.prune(r.ctx, now.Add(16*24*time.Hour))
	if blocks, _ = r.hist.GetSeries(r.ctx, KindGroupCommits, "billing", start.Unix(), now.Unix()); len(blocks) != 0 {
		t.Errorf("%d blocks after 16 days", len(blocks))
	}
}

// Run takes the boundaries on its own where a stream is read: the loops of the capture, of the offsets, of
// the flush, of the retention, of the newest records, of the features, of the versions, of the ACLs and of the commits wait on the clock, and a slice of 30 s ends at each boundary.
func TestCommitsSeriesIsTakenByRun(t *testing.T) {
	r := newRig(t)
	fs := newFakeStream(offsetstream.Live)
	r.withStream(fs)
	cr := &commitsRig{r, fs}
	ctx, cancel := context.WithCancel(r.ctx)
	done := make(chan struct{})
	go func() { r.coll.Run(ctx); close(done) }()
	const loops = 9
	parked := func() {
		t.Helper()
		ok := make(chan struct{})
		go func() { r.clk.BlockUntil(loops); close(ok) }()
		select {
		case <-ok:
		case <-time.After(20 * time.Second):
			t.Fatal("the loops of the collection are not all waiting on the clock")
		}
	}
	parked()
	n := uint64(0)
	for range 4 {
		n += 6 // 6 commits in each slice of 30 s
		fs.total("billing", n, false)
		r.clk.Advance(30 * time.Second)
		parked() // the commits loop waits again: it has taken the boundary
	}
	// The first boundary gave the reference: three slices, six commits each.
	got := cr.points("billing", StepCommits)
	if len(got) != 3 {
		t.Fatalf("points %v, want 3", got)
	}
	for _, p := range got {
		if p.V != 6_000 {
			t.Errorf("point %v, want 6 commits a slice", p)
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("Run does not stop")
	}
}
