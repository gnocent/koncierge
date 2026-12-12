package collector

import "testing"

// LastValues finds the last point before a date in a slice that has just closed: when the first measure of the next hour
// arrives, the block of the hour before leaves its key (its slice is no longer the one in progress) and waits among the
// finished ones until a flush stores it, up to a flush interval. In that wait it is neither in the store nor behind Get:
// a view at a date of that hour (the bench of the cluster id read one, at 19:58, at 20:00:0x) lost its offsets.
func TestLastValuesSeesTheSliceThatJustClosed(t *testing.T) {
	r := newRig(t)
	hour := start.Unix() - start.Unix()%3600
	at := hour + 1800 // the date asked, in the hour that closes
	r.coll.bufMu.Lock()
	r.coll.coarseEnd.Add("t/0", at-60, 8)
	r.coll.coarseEnd.Add("t/0", at, 10)
	r.coll.coarseEnd.Add("t/0", hour+3600+5, 14) // the next hour: the block of the one before is closed, not stored
	r.coll.bufMu.Unlock()

	got, err := r.coll.LastValues(r.ctx, KindEnd, []string{"t/0"}, StepCoarse, at-3600, at)
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := got["t/0"]; !ok || v != 10 {
		t.Fatalf("before the flush: %v, want the end 10 of the date", got)
	}

	r.coll.flush(r.ctx)
	got, err = r.coll.LastValues(r.ctx, KindEnd, []string{"t/0"}, StepCoarse, at-3600, at)
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := got["t/0"]; !ok || v != 10 {
		t.Fatalf("after the flush: %v, want the end 10 of the date", got)
	}
}
