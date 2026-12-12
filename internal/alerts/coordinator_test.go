package alerts

import (
	"strings"
	"testing"
	"time"

	"koncierge/internal/diag"
)

var coordLost = diag.Issue{ID: diag.KindGroupCoordinatorLost, Kind: diag.KindGroupCoordinatorLost, Severity: diag.Warn, Total: 3, Focus: diag.Focus{Brokers: []int32{4}},
	Link: &diag.LinkTo{Root: rack.ID, Touching: diag.Touching{Touch: 1, Of: 1, Complete: true}}}

// group_coordinator_lost makes the groups it names unreadable: their other alerts leave and come back as a new episode (decision 20).
// The new episode is judged like any opening: inside the window of the root it is linked and its start held, after it, it rings.
func TestAnAlertThatComesBackAfterTheCoordinatorLossIsANewEpisode(t *testing.T) {
	for _, c := range []struct {
		name  string
		later time.Duration // between the loss of the lag alert and its return
		link  bool
	}{{"in the window", 5 * time.Minute, true}, {"after the window", 40 * time.Minute, false}} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t)
			r.opened(rack)
			r.opened(rack, lag)
			first, _ := r.st.EpisodeOf(r.ctx, "c", lag.ID)
			if first == 0 || r.stored(lag.ID).Link.Root != rack.ID {
				t.Fatalf("the first episode is not linked: %d %+v", first, r.stored(lag.ID).Link)
			}
			// The coordinator is lost: the groups are unreadable, the alert of the lag is no longer in the reading.
			r.tick(rack, coordLost)
			r.clk.Advance(3 * time.Minute)
			r.tick(rack, coordLost)
			if ep, _ := r.st.EpisodeOf(r.ctx, "c", lag.ID); ep != 0 {
				t.Fatalf("the episode of the lag is still open: %d", ep)
			}
			// It comes back.
			r.clk.Advance(c.later)
			r.tick(rack, coordLost, lag)
			r.clk.Advance(3 * time.Minute)
			r.tick(rack, coordLost, lag)
			second, _ := r.st.EpisodeOf(r.ctx, "c", lag.ID)
			if second == 0 || second == first {
				t.Fatalf("not a new episode: %d then %d", first, second)
			}
			rootEp, _ := r.st.EpisodeOf(r.ctx, "c", rack.ID)
			l, rang := r.stored(lag.ID).Link, strings.Count(r.phases(), "growing_lag:start")
			if c.link && (l.Root != rack.ID || l.Episode != rootEp || len(l.Held) == 0 || rang != 0) {
				t.Errorf("in the window it is linked and held: %+v, rang %d", l, rang)
			}
			if !c.link && (l.Root != "" || rang != 1) {
				t.Errorf("after the window it rings: %+v, rang %d", l, rang)
			}
		})
	}
}
