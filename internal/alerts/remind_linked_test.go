package alerts

import (
	"strings"
	"testing"
	"time"
)

// The reminder of a root says how many linked alerts the channel never heard of; the linked alerts have no reminder of
// their own, and a root that is taken is not repeated, nor are they.
func TestReminderOfARootCountsTheLinkedAlertsHeldBack(t *testing.T) {
	r := newRig(t)
	r.setNotify(every(10 * time.Minute))
	r.rootThen(rack, lag)
	r.clk.Advance(11 * time.Minute)
	r.tick(rack, lag)
	r.remind()
	r.remind()
	r.mu.Lock()
	var got *Notification
	for i := range r.got {
		if r.got[i].Phase == PhaseReminder {
			got = &r.got[i]
		}
	}
	r.mu.Unlock()
	if got == nil || len(got.Alerts) != 1 || got.Alerts[0].ID != rack.ID || got.Alerts[0].Linked != 1 {
		t.Fatalf("reminder: %+v", got)
	}
	if !strings.Contains(got.Text(), "and 1 linked alert") {
		t.Errorf("text: %s", got.Text())
	}
	// The root taken: nothing is repeated, for the root or for the linked alert.
	ep, _ := r.st.EpisodeOf(r.ctx, "c", rack.ID)
	if _, err := r.st.TakeEpisodes(r.ctx, "c", []int64{ep}, "ann", "on it", r.clk.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(11 * time.Minute)
	r.tick(rack, lag)
	r.remind()
	if n := r.count(PhaseReminder); n != 1 {
		t.Errorf("reminders after the take: %d", n)
	}
}
