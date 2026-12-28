package alerts

import (
	"testing"
	"time"

	"koncierge/internal/diag"
)

// An alert of a kind that a reading cannot judge is neither ended nor opened again, however long that lasts.
func TestAnAlertOfAKindNotJudgedIsLeftAsItIs(t *testing.T) {
	unread := diag.Issue{ID: diag.KindNoReader, Kind: diag.KindNoReader, Severity: diag.Info, Total: 1}
	r := newRig(t)
	r.e.cfg.Exclude = nil // no_reader is left out of the alerts unless asked
	r.opened(unread)
	episode, _ := r.st.EpisodeOf(r.ctx, "c", unread.ID)
	said := r.phases()
	for range 3 {
		r.clk.Advance(30 * time.Minute)
		if err := r.e.Observe(r.ctx, "c", nil, true, diag.KindNoReader); err != nil {
			t.Fatal(err)
		}
		r.e.Deliver(r.ctx)
	}
	r.tick(unread)
	if now, _ := r.st.EpisodeOf(r.ctx, "c", unread.ID); now != episode || r.phases() != said {
		t.Errorf("episode %d then %d, said %q then %q", episode, now, said, r.phases())
	}
	// Judged again and gone, it ends.
	r.tick()
	r.clk.Advance(30 * time.Minute)
	r.tick()
	if now, _ := r.st.EpisodeOf(r.ctx, "c", unread.ID); now != 0 {
		t.Errorf("still open: %d", now)
	}
}
