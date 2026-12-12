package main

import (
	"bytes"
	"strings"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/source"
)

// A team pattern is found anywhere in a name, so orders also takes preorders: the check says it for
// a pattern that matches a name beyond its start, and says nothing of an anchored one.
func TestCheckWarnsOfTeamPatternsFoundBeyondTheStartOfAName(t *testing.T) {
	topo := &source.Topology{
		Topics: []source.Topic{{Name: "orders"}, {Name: "orders-dlq"}, {Name: "preorders"}, {Name: "reorders"}},
		Groups: []source.Group{{Name: "billing"}},
	}
	teams := []config.Team{
		{Name: "sales", Topics: []string{"orders"}, Groups: []string{"^billing$"}},
		{Name: "ops", Topics: []string{"^orders", ".*dlq$"}},
	}
	var out bytes.Buffer
	checkTeams(teams, topo, &out)
	got := out.String()
	if !strings.Contains(got, `warn    teams`) || !strings.Contains(got, `team sales, topics pattern "orders"`) || !strings.Contains(got, "preorders") || !strings.Contains(got, "1 more") {
		t.Errorf("an unanchored pattern:\n%s", got)
	}
	if strings.Count(got, "warn") != 1 {
		t.Errorf("only that one:\n%s", got)
	}

	out.Reset()
	checkTeams(nil, topo, &out)
	checkTeams(teams[1:], nil, &out)
	if out.Len() != 0 {
		t.Errorf("no team, or no topology: %q", out.String())
	}
}
