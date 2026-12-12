package alerts

import (
	"testing"
	"time"

	"koncierge/internal/config"
)

// Whoever heard the start of an alert hears its end, whatever the objects left
// in it by then: a.1 recovers first, so that the last reading of the alert names
// b.1 only, and team a still hears the end. Also after a restart, which keeps
// who heard in the database.
func TestTheTeamsThatHeardAStartHearItsEnd(t *testing.T) {
	for name, restart := range map[string]bool{"in one process": false, "across a restart": true} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			a, b := newHook(t), newHook(t)
			teams := []config.Team{
				{Name: "a", Topics: []string{`^a\.`}, Webhook: config.AlertWebhook{URL: a.URL}},
				{Name: "b", Topics: []string{`^b\.`}, Webhook: config.AlertWebhook{URL: b.URL}},
			}
			r.e.SetTeams(teams)
			r.confirm(offline("a.1", "b.1"))
			if a.phases() != "partitions_offline:start" || b.phases() != "partitions_offline:start" {
				t.Fatalf("both teams hear the start: a %q, b %q", a.phases(), b.phases())
			}
			if restart {
				r.e = New(r.cfg, r.st, r.clk, quiet())
				r.e.SetTeams(teams)
			}
			// a.1 recovers, b.1 stays, then b.1 recovers too.
			r.clk.Advance(time.Minute)
			r.tick(offline("b.1"))
			r.clk.Advance(time.Minute)
			r.tick(offline("b.1"))
			r.clk.Advance(time.Minute)
			r.tick()
			r.clk.Advance(3 * time.Minute)
			r.tick()
			const both = "partitions_offline:start partitions_offline:end"
			if g, pa, pb := r.phases(), a.phases(), b.phases(); g != both || pa != both || pb != both {
				t.Errorf("global %q, team a %q, team b %q", g, pa, pb)
			}
		})
	}
}

// A team that has not heard the start does not hear the end.
func TestATeamThatNeverHeardDoesNotHearTheEnd(t *testing.T) {
	r := newRig(t)
	a, b := newHook(t), newHook(t)
	r.e.SetTeams([]config.Team{
		{Name: "a", Topics: []string{`^a\.`}, Webhook: config.AlertWebhook{URL: a.URL}},
		{Name: "b", Topics: []string{`^b\.`}, Webhook: config.AlertWebhook{URL: b.URL}},
	})
	r.confirm(offline("a.1"))
	r.clk.Advance(time.Minute)
	r.tick()
	r.clk.Advance(3 * time.Minute)
	r.tick()
	if pa, pb := a.phases(), b.phases(); pa != "partitions_offline:start partitions_offline:end" || pb != "" {
		t.Errorf("team a %q, team b %q", pa, pb)
	}
}

// The comment of the assistant goes to the teams that heard the alert, those
// that a later start reached too.
func TestTheCommentGoesToTheTeamsThatHeard(t *testing.T) {
	r := newRig(t)
	a, b := newHook(t), newHook(t)
	r.e.SetTeams([]config.Team{
		{Name: "a", Topics: []string{`^a\.`}, Webhook: config.AlertWebhook{URL: a.URL}},
		{Name: "b", Topics: []string{`^b\.`}, Webhook: config.AlertWebhook{URL: b.URL}},
	})
	f := &fakeCommenter{release: make(chan struct{})}
	r.commented(20, f)
	r.confirm(offline("a.1"))
	r.until("the model to be asked", func() bool { return f.count() == 1 })
	// While the model thinks, the alert reaches the topic of b, and rings again.
	r.clk.Advance(time.Minute)
	r.confirm(offline("a.1", "b.1"))
	if pa, pb := a.phases(), b.phases(); pa != "partitions_offline:start partitions_offline:start" || pb != "partitions_offline:start" {
		t.Fatalf("starts: team a %q, team b %q", pa, pb)
	}
	close(f.release)
	r.waitComment("partitions_offline")
	r.until("both teams to hear the comment", func() bool {
		r.e.Deliver(r.ctx)
		return a.phases() == "partitions_offline:start partitions_offline:start partitions_offline:comment" &&
			b.phases() == "partitions_offline:start partitions_offline:comment"
	})
}
