package alerts

import (
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/diag"
)

// group_stuck takes the usual way of the alerts: confirmed, told to the global webhook, and to the one of
// the team that owns one of its groups (diag.ItemsOf says its objects are groups).
func TestAStuckGroupIsNotifiedLikeAnyProblemOfAGroup(t *testing.T) {
	stuck := func(names ...string) diag.Issue {
		iss := diag.Issue{ID: diag.KindGroupStuck, Kind: diag.KindGroupStuck, Severity: diag.Warn, Total: len(names)}
		for _, name := range names {
			iss.Items = append(iss.Items, diag.Item{Name: name, Value: 42310, Stalled: 4, Of: 6, Since: 1})
		}
		return iss
	}
	r := newRig(t)
	team := newHook(t)
	tm := payments
	tm.Webhook.URL = team.URL
	r.e.SetTeams([]config.Team{tm})
	r.confirm(stuck("billing"))
	if g, p := r.phases(), team.phases(); g != "group_stuck:start" || p != "" {
		t.Fatalf("a group of nobody: global %q, team %q", g, p)
	}
	r.confirm(stuck("billing", "payments-svc"))
	if p := team.phases(); p != "group_stuck:start" {
		t.Errorf("team: %q", p)
	}
}
