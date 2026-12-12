package alerts

import (
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/diag"
)

// group_no_position takes the usual way of the alerts: it is not among the kinds left out by default, it is confirmed,
// told to the global webhook, and to the one of the team that owns one of its groups (diag.ItemsOf says its objects are
// groups).
func TestAGroupWithoutPositionIsNotifiedLikeAnyProblemOfAGroup(t *testing.T) {
	if diag.ItemsOf(diag.KindGroupNoPosition) != diag.ItemsGroups {
		t.Fatalf("the objects of the kind: %q", diag.ItemsOf(diag.KindGroupNoPosition))
	}
	cfg, err := config.Parse([]byte("clusters:\n  - id: prod\n    sim: small\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range cfg.Alerts.Exclude {
		if k == diag.KindGroupNoPosition {
			t.Fatalf("%s is left out of the alerts by default: %v", k, cfg.Alerts.Exclude)
		}
	}
	noPosition := func(names ...string) diag.Issue {
		iss := diag.Issue{ID: diag.KindGroupNoPosition, Kind: diag.KindGroupNoPosition, Severity: diag.Warn, Total: len(names)}
		for _, name := range names {
			topics := []string{"orders"}
			iss.Items = append(iss.Items, diag.Item{Name: name, Value: 1, Since: 1, Topics: &topics})
		}
		return iss
	}
	r := newRig(t)
	team := newHook(t)
	tm := payments
	tm.Webhook.URL = team.URL
	r.e.SetTeams([]config.Team{tm})
	r.confirm(noPosition("billing"))
	if g, p := r.phases(), team.phases(); g != "group_no_position:start" || p != "" {
		t.Fatalf("a group of nobody: global %q, team %q", g, p)
	}
	r.confirm(noPosition("billing", "payments-svc"))
	if p := team.phases(); p != "group_no_position:start" {
		t.Errorf("team: %q", p)
	}
}
