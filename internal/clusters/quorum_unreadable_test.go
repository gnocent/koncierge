package clusters

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/alerts"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// unreadQuorum plays the cycles of a KRaft cluster whose quorum is not read: the topology says it as the real source does.
type unreadQuorum struct {
	source.Source
	unreadable *source.QuorumUnreadable
}

func (u *unreadQuorum) Topology(ctx context.Context) (*source.Topology, error) {
	t, err := u.Source.Topology(ctx)
	if err == nil {
		t.QuorumUnreadable = u.unreadable
		if u.unreadable != nil {
			t.Quorum = nil // what the source gives when the quorum is not read
		}
	}
	return t, err
}

func (r *rig) quorumProblem() *diag.Issue {
	r.t.Helper()
	issues, _, err := r.c.liveIssues(r.ctx)
	if err != nil {
		r.t.Fatal(err)
	}
	return issue(issuesOut{Items: issues}, diag.KindQuorumUnreadable)
}

// A quorum that cannot be read is a problem (a warning: Koncierge goes on with the captures), told by webhook once it
// lasts as long as the alerts want, naming the right that is missing; it ends when the quorum is read again, and the end is
// told once it has been gone as long as the alerts want. Alerts exclude nothing of it by default.
func TestAnUnreadableQuorumIsAProblemAndAnAlertThatEnds(t *testing.T) {
	r := newRig(t)
	src := &unreadQuorum{Source: r.c.src}
	r.c.coll.SetSource(src)
	eng, hook := r.alerting()
	told := func() []alerts.Notification {
		hook.mu.Lock()
		defer hook.mu.Unlock()
		var out []alerts.Notification
		for _, n := range hook.got {
			if n.Kind == diag.KindQuorumUnreadable {
				out = append(out, n)
			}
		}
		return out
	}
	r.run(4)
	if iss := r.quorumProblem(); iss != nil {
		t.Fatalf("a problem on a quorum that is read: %+v", iss)
	}

	src.unreadable = &source.QuorumUnreadable{Cycles: 3, Denied: true}
	r.run(1)
	iss := r.quorumProblem()
	if iss == nil || iss.ID != "quorum_unreadable" || iss.Severity != diag.Warn || iss.Subject != "Describe" || iss.Total != 1 {
		t.Fatalf("the problem: %+v", iss)
	}
	r.observe(eng)
	if got := told(); len(got) != 0 {
		t.Fatalf("told before the alerts want it: %+v", got)
	}
	r.clk.Advance(11 * time.Minute)
	r.observe(eng)
	got := told()
	if len(got) != 1 || got[0].Phase != alerts.PhaseStart || got[0].Severity != diag.Warn || got[0].Subject != "Describe" || got[0].Cluster != "demo" {
		t.Fatalf("the webhook: %+v", got)
	}

	// Another cause, none to name.
	src.unreadable = &source.QuorumUnreadable{Cycles: 5}
	r.run(1)
	if iss := r.quorumProblem(); iss == nil || iss.Subject != "" {
		t.Errorf("a quorum that does not answer: %+v", iss)
	}

	// The quorum is read: the problem is gone at once, the end is told later.
	src.unreadable = nil
	r.run(1)
	if iss := r.quorumProblem(); iss != nil {
		t.Fatalf("a problem on a quorum that is read again: %+v", iss)
	}
	r.observe(eng)
	if got := told(); len(got) != 1 {
		t.Fatalf("over too soon: %+v", got)
	}
	r.clk.Advance(11 * time.Minute)
	r.observe(eng)
	if got := told(); len(got) != 2 || got[1].Phase != alerts.PhaseEnd {
		t.Fatalf("the webhook: %+v", got)
	}
}

// A quorum that was read and is lost is the problem controller_lost, not this one: the two do not come together.
func TestAnUnreadableQuorumGivesWayToALostOne(t *testing.T) {
	r := newRig(t)
	src := &unreadQuorum{Source: r.c.src, unreadable: &source.QuorumUnreadable{Cycles: 3}}
	r.c.coll.SetSource(src)
	r.run(2)
	if r.quorumProblem() == nil {
		t.Fatal("no problem on a quorum not read")
	}
	q := &source.Quorum{LeaderID: 3000, Voters: []int32{3000, 3001, 3002}}
	lost := &lostQuorum{Source: src, lost: &source.QuorumLost{Last: q, Cycles: 3}}
	r.c.coll.SetSource(lost)
	r.run(1)
	if r.quorumProblem() != nil {
		t.Error("the problem stands on a quorum that is lost")
	}
}

type lostQuorum struct {
	source.Source
	lost *source.QuorumLost
}

func (l *lostQuorum) Topology(ctx context.Context) (*source.Topology, error) {
	t, err := l.Source.Topology(ctx)
	if err == nil {
		t.QuorumLost, t.Quorum = l.lost, nil
	}
	return t, err
}
