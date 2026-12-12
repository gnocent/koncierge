package store

import (
	"context"
	"testing"
)

const dd = int64(24 * 3600 * 1000)

// The days of a channel: the alerts notified by the day of their first send, the boundaries of a day, and the days
// covered by a failure in progress, whatever the time it started (before the window, inside it, lifted).
func TestDeliveryDaysCountsNotifiedAlertsAndFailingDays(t *testing.T) {
	ctx := context.Background()
	st := digestStore(t)
	now := 100 * dd // an instant written here, not read
	start := now - 7*dd
	rec := func(id string, ch string, at int64, class string) {
		t.Helper()
		ep := openEpisode(t, st, "c1", id)
		if err := st.RecordDelivery(ctx, ep, ch, at, class); err != nil {
			t.Fatal(err)
		}
	}
	rec("a", "webhook", start, "")          // first instant of day 0
	rec("b", "webhook", start+dd-1, "")     // last ms of day 0
	rec("c", "webhook", start+dd, "")       // first ms of day 1
	rec("d", "webhook", now, "")            // now closes day 6
	rec("e", "webhook", start-1, "")        // before the window: not counted
	rec("f", "mail", start-3*dd, "status")  // failure begun before the window: every day
	rec("g", "team:x:mail", now-2*dd+5, "") // day 5
	rec("g2", "team:x:mail", now-2*dd+9, "status")
	rec("h", "slack", now-dd/2, "status") // failure begun today: day 6 only
	// a failure lifted: error_ms is 0, no day is covered
	ep := openEpisode(t, st, "c1", "i")
	if err := st.RecordDelivery(ctx, ep, "lifted", now-dd, "status"); err != nil {
		t.Fatal(err)
	}
	if err := st.RecordDelivery(ctx, ep, "lifted", now-dd+1, ""); err != nil {
		t.Fatal(err)
	}
	got, err := st.DeliveryDays(ctx, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	sent := func(ch string) [7]int {
		var o [7]int
		for i, d := range got[ch] {
			o[i] = d.Sent
		}
		return o
	}
	failing := func(ch string) [7]bool {
		var o [7]bool
		for i, d := range got[ch] {
			o[i] = d.Failing
		}
		return o
	}
	if s := sent("webhook"); s != [7]int{2, 1, 0, 0, 0, 0, 1} {
		t.Fatalf("webhook sent %v", s)
	}
	if f := failing("webhook"); f != [7]bool{} {
		t.Fatalf("webhook failing %v", f)
	}
	if f := failing("mail"); f != [7]bool{true, true, true, true, true, true, true} {
		t.Fatalf("mail failing %v", f)
	}
	if s := sent("mail"); s != [7]int{} {
		t.Fatalf("mail sent %v", s)
	}
	if f := failing("slack"); f != [7]bool{false, false, false, false, false, false, true} {
		t.Fatalf("slack failing %v", f)
	}
	if s, f := sent("team:x:mail"), failing("team:x:mail"); s != [7]int{0, 0, 0, 0, 0, 1, 0} || f != [7]bool{false, false, false, false, false, true, true} {
		t.Fatalf("team sent %v failing %v", s, f)
	}
	if f := failing("lifted"); f != [7]bool{} {
		t.Fatalf("lifted failing %v", f)
	}
	if _, ok := got["nothing"]; ok {
		t.Fatal("a channel with no send is absent")
	}
	if got, err := st.DeliveryDays(ctx, now, []string{"other"}); err != nil || len(got) != 0 {
		t.Fatalf("other cluster: %v %v", got, err)
	}
}
