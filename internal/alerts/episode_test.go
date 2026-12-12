package alerts

import (
	"testing"
	"time"

	"koncierge/internal/store"
)

func (r *rig) episodes(state string) []store.Episode {
	r.t.Helper()
	to := r.clk.Now().Add(time.Hour).UnixMilli()
	all, err := r.st.EpisodesBetween(r.ctx, []string{"c"}, 0, to)
	if err != nil {
		r.t.Fatal(err)
	}
	var out []store.Episode
	for _, e := range all {
		if (state == "open") == (e.Closed == 0) {
			out = append(out, e)
		}
	}
	return out
}

// A problem that lasts and then goes by itself is in the history, closed, with nobody having taken it:
// the criterion of the frame ("an alert that cleared by itself is found in the history").
func TestEpisodeOfAProblemThatClearsBySelf(t *testing.T) {
	r := newRig(t)
	r.tick(lost)
	r.clk.Advance(3 * time.Minute)
	r.tick(lost)
	if got := r.episodes("open"); len(got) != 1 || got[0].Notified == 0 || got[0].Alert != lost.ID {
		t.Fatalf("open: %+v", got)
	}
	r.clk.Advance(30 * time.Second)
	r.tick()
	r.clk.Advance(3 * time.Minute)
	r.tick()
	if got := r.episodes("open"); len(got) != 0 {
		t.Fatalf("still open: %+v", got)
	}
	got := r.episodes("closed")
	if len(got) != 1 || got[0].TakenBy != "" || got[0].Closed == 0 || got[0].Severity != "severe" {
		t.Fatalf("closed: %+v", got)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.got) != 2 || r.got[0].Episode != got[0].ID || r.got[1].Episode != got[0].ID {
		t.Errorf("the messages carry the episode %d: %+v", got[0].ID, r.got)
	}
}

// Under a silence the page has its episode, no message was sent.
func TestEpisodeUnderASilence(t *testing.T) {
	r := newRig(t)
	if _, err := r.st.AddSilence(r.ctx, store.Silence{Cluster: "c", Until: r.clk.Now().Add(time.Hour).UnixMilli(), Author: "x"}); err != nil {
		t.Fatal(err)
	}
	r.tick(lost)
	r.clk.Advance(3 * time.Minute)
	r.tick(lost)
	got := r.episodes("open")
	if len(got) != 1 || got[0].Notified != 0 {
		t.Fatalf("%+v", got)
	}
	if r.phases() != "" {
		t.Errorf("sent: %s", r.phases())
	}
}

// A problem shorter than the minimal duration is not an alert: no episode.
func TestEpisodeShortProblem(t *testing.T) {
	r := newRig(t)
	r.tick(lost)
	r.clk.Advance(time.Minute)
	r.tick(lost)
	r.clk.Advance(time.Minute)
	r.tick()
	if len(r.episodes("open"))+len(r.episodes("closed")) != 0 {
		t.Errorf("an episode for a short problem")
	}
}

// An alert row of before the update gets its episode at the first cycle, opened when it was first seen.
func TestEpisodeOfAnOlderAlert(t *testing.T) {
	r := newRig(t)
	since := r.clk.Now().Add(-time.Hour).UnixMilli()
	old := store.Alert{Cluster: "c", ID: lost.ID, Kind: lost.Kind, Severity: lost.Severity, Subject: lost.Subject, Total: 1, Since: since, Notified: since + 1000,
		Told: store.Told{Severity: lost.Severity, Total: 1}}
	if err := r.st.PutAlert(r.ctx, old); err != nil {
		t.Fatal(err)
	}
	r.tick(lost)
	got := r.episodes("open")
	if len(got) != 1 || got[0].Opened != since || got[0].Notified != since+1000 {
		t.Fatalf("%+v", got)
	}
}

// The problem comes back after its end: a second episode, the first one stays closed.
func TestEpisodeReopens(t *testing.T) {
	r := newRig(t)
	for range 2 {
		r.tick(lost)
		r.clk.Advance(3 * time.Minute)
		r.tick(lost)
		r.clk.Advance(30 * time.Second)
		r.tick()
		r.clk.Advance(3 * time.Minute)
		r.tick()
	}
	if n := len(r.episodes("closed")); n != 2 {
		t.Errorf("%d closed episodes", n)
	}
}
