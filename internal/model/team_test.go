package model

import (
	"testing"

	"koncierge/internal/config"
)

func TestTeamsFirstMatchWins(t *testing.T) {
	ts := NewTeams([]config.Team{
		{Name: "payments", Topics: []string{`^payments\.`, `^billing$`}, Groups: []string{`^payments-`}, Principals: []string{`^User:payments-`}},
		{Name: "sales", Topics: []string{`^sales\.`, `payments\.refunds`}, Groups: []string{`^sales-`}},
		{Name: "catch", Topics: []string{`orders`}},
	})
	if got := ts.Names(); len(got) != 3 || got[0] != "payments" || got[2] != "catch" {
		t.Errorf("names in the order of the file: %v", got)
	}
	for name, want := range map[string]string{
		"payments.in":       "payments",
		"billing":           "payments",
		"sales.eu":          "sales",
		"payments.refunds":  "payments", // the first team that matches, not the most specific
		"sales.orders":      "sales",    // sales comes before catch
		"orders":            "catch",
		"clickstream":       "",
		"preorders":         "catch", // found anywhere, as the families are
		"__consumer_offset": "",
	} {
		if got := ts.Topic(name); got != want {
			t.Errorf("Topic(%q) = %q, want %q", name, got, want)
		}
	}
	// Each kind of object has its own patterns: a topic pattern says nothing of a group.
	if got := ts.Group("payments-svc"); got != "payments" {
		t.Errorf("Group(payments-svc) = %q", got)
	}
	if got := ts.Group("payments.in"); got != "" {
		t.Errorf("a group is not claimed by a topic pattern: %q", got)
	}
	if got := ts.Principal("User:payments-app"); got != "payments" {
		t.Errorf("Principal = %q", got)
	}
	if got := ts.Principal("User:sales-app"); got != "" {
		t.Errorf("a principal no team claims: %q", got)
	}
}

func TestNoTeamsOwnNothing(t *testing.T) {
	for _, ts := range []*Teams{nil, {}, NewTeams(nil)} {
		if ts.Topic("orders") != "" || ts.Group("billing") != "" || ts.Principal("User:alice") != "" || len(ts.Names()) != 0 {
			t.Errorf("%+v owns something", ts)
		}
	}
}

func TestTheRuleThatTakesAnObjectIsTheFirst(t *testing.T) {
	ts := NewTeams([]config.Team{
		{Name: "payments", Topics: []string{`^billing$`, `^payments\.`, `refunds`}, Groups: []string{`^payments-`}, Principals: []string{`^User:payments-`}},
		{Name: "sales", Topics: []string{`^sales\.`, `payments\.`}},
	})
	for _, c := range []struct {
		rule          func(string) (string, string)
		name          string
		team, pattern string
	}{
		{ts.TopicRule, "payments.refunds", "payments", `^payments\.`},
		{ts.TopicRule, "sales.eu", "sales", `^sales\.`},
		{ts.TopicRule, "clicks", "", ""},
		{ts.GroupRule, "payments-svc", "payments", `^payments-`},
		{ts.GroupRule, "billing", "", ""},
		{ts.PrincipalRule, "User:payments-app", "payments", `^User:payments-`},
		{(*Teams)(nil).TopicRule, "billing", "", ""},
	} {
		if team, pattern := c.rule(c.name); team != c.team || pattern != c.pattern {
			t.Errorf("%q: %q by %q, want %q by %q", c.name, team, pattern, c.team, c.pattern)
		}
	}
}
