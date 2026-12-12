package collector

import (
	"testing"

	"koncierge/internal/series"
)

// closeAnHour puts three measures of two keys of a topic and of a key of another one in the coarse buffer
// of the ends: two in the hour that is asked for, the third in the next hour, which closes the slice of the
// first two (its block waits for a flush) and opens a new one. It returns the Unix second of the measure at 10.
func closeAnHour(r *rig) (at int64) {
	hour := start.Unix() - start.Unix()%3600
	at = hour + 1800
	r.coll.bufMu.Lock()
	defer r.coll.bufMu.Unlock()
	for _, key := range []string{"t/0", "t/1", "u/0"} {
		r.coll.coarseEnd.Add(key, at-60, 8)
		r.coll.coarseEnd.Add(key, at, 10)
		r.coll.coarseEnd.Add(key, hour+3600+5, 14)
	}
	return at
}

// eachBlockUnder gathers, per key, the blocks EachBlockUnder gives, in the order it gives them.
func eachBlockUnder(t *testing.T, r *rig, prefix string, to int64) map[string][]series.Block {
	t.Helper()
	got := map[string][]series.Block{}
	err := r.coll.EachBlockUnder(r.ctx, KindEnd, prefix, StepCoarse, to-7200, to, func(key string, b series.Block) {
		b.Vals = append([]int64(nil), b.Vals...) // a stored block is valid until f returns
		got[key] = append(got[key], b)
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// wantTheClosedHour fails unless blocks of key hold the end 10 at date and, after it, the end 14 of the next hour.
func wantTheClosedHour(t *testing.T, when, key string, blocks []series.Block, at int64) {
	t.Helper()
	hasAt, hasNext := false, false
	for _, b := range blocks {
		if v, ok := b.At(at); ok && v == 10 {
			hasAt = true
		}
		if v, ok := b.At(at/3600*3600 + 3600 + 5); ok && v == 14 {
			hasNext = true
		}
	}
	if !hasAt || !hasNext {
		t.Errorf("%s, %s: the closed hour %v and the hour in progress %v are both wanted (%d blocks)", when, key, hasAt, hasNext, len(blocks))
	}
}

// The reads by block (the timeline of a topic, the throughput, the retention lane) found nothing of the hour that has just
// closed, until a flush stored it, up to a flush interval: its block is neither in the store nor behind Get.
func TestEachBlockUnderSeesTheSliceThatJustClosed(t *testing.T) {
	r := newRig(t)
	at := closeAnHour(r)
	check := func(when string) {
		got := eachBlockUnder(t, r, "t/", at+3600)
		if len(got) != 2 {
			t.Fatalf("%s: keys %v, want the two of the topic and not the other", when, got)
		}
		for _, key := range []string{"t/0", "t/1"} {
			wantTheClosedHour(t, when, key, got[key], at)
		}
	}
	check("before the flush")
	r.coll.flush(r.ctx)
	check("after the flush")
}

func TestEachBufferedBlockSeesTheSliceThatJustClosed(t *testing.T) {
	r := newRig(t)
	at := closeAnHour(r)
	check := func(when string) {
		got := map[string][]series.Block{}
		r.coll.EachBufferedBlock(KindEnd, StepCoarse, []string{"t/0", "u/0", "absent"}, func(key string, b series.Block) {
			got[key] = append(got[key], b)
		})
		if len(got) != 2 {
			t.Fatalf("%s: keys %v, want the two asked that have a block", when, got)
		}
		for _, key := range []string{"t/0", "u/0"} {
			hasNext := false
			for _, b := range got[key] {
				if v, ok := b.At(at/3600*3600 + 3600 + 5); ok && v == 14 {
					hasNext = true
				}
			}
			if !hasNext {
				t.Errorf("%s, %s: the hour in progress is not read", when, key)
			}
		}
		if when == "before the flush" {
			wantTheClosedHour(t, when, "t/0", got["t/0"], at)
		}
	}
	check("before the flush")
	r.coll.flush(r.ctx)
	check("after the flush")
}

// While a flush writes the block of the closed hour, the buffer has let go of it and the store does not have it
// yet: it must stay readable until the write is over, by the three reads.
func TestTheBlocksBeingWrittenStayReadable(t *testing.T) {
	r := newRig(t)
	at := closeAnHour(r)
	taken, release := make(chan struct{}), make(chan struct{})
	r.coll.beforePut = func() {
		close(taken)
		<-release
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.coll.flush(r.ctx)
	}()
	<-taken // the blocks are taken, nothing is written yet
	got := eachBlockUnder(t, r, "t/", at+3600)
	for _, key := range []string{"t/0", "t/1"} {
		wantTheClosedHour(t, "during the write", key, got[key], at)
	}
	one, err := r.coll.Series(r.ctx, KindEnd, "t/0", StepCoarse, at-3600, at+3600)
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := one.At(at); !ok || v != 10 {
		t.Errorf("Series during the write: %v %v", v, ok)
	}
	last, err := r.coll.LastValues(r.ctx, KindEnd, []string{"t/0"}, StepCoarse, at-3600, at)
	if err != nil {
		t.Fatal(err)
	}
	if v := last["t/0"]; v != 10 {
		t.Errorf("LastValues during the write: %v", last)
	}
	hasAt := false
	r.coll.EachBufferedBlock(KindEnd, StepCoarse, []string{"t/0"}, func(key string, b series.Block) {
		if v, ok := b.At(at); ok && v == 10 {
			hasAt = true
		}
	})
	if !hasAt {
		t.Error("EachBufferedBlock during the write does not read the closed hour")
	}
	close(release)
	<-done
	// The write is over: the store has the hour, and the buffer no longer holds it.
	got = eachBlockUnder(t, r, "t/", at+3600)
	for _, key := range []string{"t/0", "t/1"} {
		wantTheClosedHour(t, "after the write", key, got[key], at)
		n := 0
		for _, b := range got[key] {
			if v, ok := b.At(at); ok && v == 10 {
				n++
			}
		}
		if n != 1 { // the in-progress block may repeat what the flush stored of it, the closed one is read once
			t.Errorf("after the write, %s: the closed hour is read %d times, want once", key, n)
		}
	}
}

// A flush that stores the closed hour while a read is between the store and the buffer: the store was
// read before the commit, the buffer is read after the release. The hour is in neither, unless the read
// took the buffer first.
func TestAClosedHourStoredWhileAReadGoesByIsNotLost(t *testing.T) {
	r := newRig(t)
	at := closeAnHour(r)
	r.coll.afterStored = func() { r.coll.flush(r.ctx) }
	got := eachBlockUnder(t, r, "t/", at+3600)
	for _, key := range []string{"t/0", "t/1"} {
		wantTheClosedHour(t, "the flush during EachBlockUnder", key, got[key], at)
	}

	r = newRig(t)
	at = closeAnHour(r)
	r.coll.afterStored = func() { r.coll.flush(r.ctx) }
	one, err := r.coll.Series(r.ctx, KindEnd, "t/0", StepCoarse, at-3600, at+3600)
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := one.At(at); !ok || v != 10 {
		t.Errorf("Series with the flush in the course of the read: %v %v", v, ok)
	}
}

// A block that closes after the first look at the buffer and before the second is still read, once.
func TestAHourClosedDuringAReadIsReadOnce(t *testing.T) {
	r := newRig(t)
	at := closeAnHour(r)
	hour := at - at%3600
	r.coll.afterStored = func() {
		// "u/0" closes its second hour (and opens the third), "t/0" is read as before.
		r.coll.bufMu.Lock()
		r.coll.coarseEnd.Add("u/0", hour+3600+60, 15)
		r.coll.coarseEnd.Add("u/0", hour+7200+5, 16)
		r.coll.bufMu.Unlock()
	}
	got := eachBlockUnder(t, r, "", hour+7200+60)
	for _, key := range []string{"t/0", "t/1", "u/0"} {
		n := 0
		for _, b := range got[key] {
			if v, ok := b.At(at); ok && v == 10 {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%s: the closed hour is read %d times, want once", key, n)
		}
	}
	two := 0
	for _, b := range got["u/0"] {
		if v, ok := b.At(hour + 3600 + 60); ok && v == 15 {
			two++
		}
	}
	if two != 1 {
		t.Errorf("u/0: the hour that closed during the read is read %d times, want once", two)
	}
}

// LastValues and SlotValues, like the other reads: a flush that stores the closed slice while the read goes by
// must not leave it in neither the store (read before the commit) nor the buffer (read after the release).
func TestAClosedSliceStoredWhileLastValuesAndSlotValuesReadIsNotLost(t *testing.T) {
	r := newRig(t)
	at := closeAnHour(r)
	r.coll.afterStored = func() { r.coll.flush(r.ctx) }
	last, err := r.coll.LastValues(r.ctx, KindEnd, []string{"t/0", "t/1"}, StepCoarse, at-3600, at)
	if err != nil {
		t.Fatal(err)
	}
	if last["t/0"] != 10 || last["t/1"] != 10 {
		t.Errorf("LastValues with the flush in the course of the read: %v", last)
	}

	r = newRig(t)
	day := series.DayStart(start.Unix())
	r.coll.bufMu.Lock()
	r.coll.aggTopicBytes.Add("k", day+3600, 7)
	r.coll.aggTopicBytes.Add("k", day+86400+300, 9) // the next day: the slice of the first closes, its block waits for a flush
	r.coll.bufMu.Unlock()
	r.coll.afterStored = func() { r.coll.flush(r.ctx) }
	got, err := r.coll.SlotValues(r.ctx, KindTopicBytes, []string{"k"}, []int64{day + 3600})
	if err != nil {
		t.Fatal(err)
	}
	if row := got["k"]; len(row) != 1 || row[0] != 7 {
		t.Errorf("SlotValues with the flush in the course of the read: %v", got)
	}
}
