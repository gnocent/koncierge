package clusters

import (
	"testing"
)

const teamsRoute = "/api/v1/clusters/demo/security/teams"

func TestSecurityTeamsRoute(t *testing.T) {
	r := filtersRig(t, 2)
	var out teamsOut
	if status := r.get(teamsRoute, &out); status != 200 || out.SecurityTeamsBody == nil {
		t.Fatalf("teams: %d %+v", status, out.readState)
	}
	if !out.Topology || out.AllTopics == nil || !*out.AllTopics || out.TopologyAt == 0 {
		t.Fatalf("the envelope: %+v", out.SecurityTeamsBody)
	}
	// The two teams, then without a team; from has one more, for everyone.
	if len(out.To) != 3 || out.To[0].Name != "sales" || out.To[1].Name != "payments" || out.To[2].Kind != "none" {
		t.Fatalf("to: %+v", out.To)
	}
	if len(out.From) != 4 || out.From[3].Kind != "everyone" || out.From[2].Kind != "none" {
		t.Fatalf("from: %+v", out.From)
	}
	if len(out.Links) == 0 {
		t.Fatalf("no link: %+v", out.SecurityTeamsBody)
	}
	for _, l := range out.Links {
		if l.From < 0 || l.From >= len(out.From) || l.To < 0 || l.To >= len(out.To) || l.Topics == 0 || l.Accounts == 0 || len(l.Who) == 0 || len(l.Who) > 3 {
			t.Errorf("link %+v", l)
		}
	}

	// A filter keeps the accounts that have an ACL it keeps, whose rights stay whole.
	var some teamsOut
	r.get(teamsRoute+"?principal=User:orders-producer", &some)
	if len(some.Links) == 0 || len(some.Links) > len(out.Links) {
		t.Errorf("filtered: %d of %d links", len(some.Links), len(out.Links))
	}
	for _, l := range some.Links {
		if l.Accounts != 1 || l.From != 0 {
			t.Errorf("one account is kept: %+v", l)
		}
	}
	// The contractor is kept for its one denial; what another ACL lets it write is told too, and what it is denied is not.
	var denied teamsOut
	r.get(teamsRoute+"?permission=deny", &denied)
	rights := map[string]bool{}
	for _, l := range denied.Links {
		for _, w := range l.Who {
			rights[l.Right] = rights[l.Right] || w.Principal == "User:contractor"
		}
	}
	if rights["read"] || !rights["write"] {
		t.Errorf("the rights of an account kept by a filter: %+v", denied.Links)
	}
	var byTeam teamsOut
	if status := r.get(teamsRoute+"?team=payments", &byTeam); status != 200 || len(byTeam.Links) == 0 {
		t.Errorf("team=payments: %d, %d links", status, len(byTeam.Links))
	}
	for _, l := range byTeam.Links {
		if l.From != 1 {
			t.Errorf("team=payments keeps the accounts of others: %+v", l)
		}
	}
	if status := r.get(teamsRoute+"?permission=nope", nil); status != 400 {
		t.Errorf("bad filter: %d", status)
	}
}

func TestSecurityTeamsRouteWithoutTopology(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	var out teamsOut
	if status := r.get(teamsRoute, &out); status != 200 {
		t.Fatalf("%d", status)
	}
	if out.State != "ok" || out.SecurityTeamsBody == nil || out.Topology || out.TopologyAt != 0 || len(out.Links) > 0 {
		t.Errorf("topics not read: %+v %+v", out.readState, out.SecurityTeamsBody)
	}
}

func TestSecurityTeamsRouteWithoutTeams(t *testing.T) {
	r := rigWith(t, securitySim)
	r.run(2)
	var out teamsOut
	if status := r.get(teamsRoute, &out); status != 200 || out.SecurityTeamsBody == nil {
		t.Fatalf("%d %+v", status, out.readState)
	}
	for _, s := range out.To {
		if s.Kind == "team" {
			t.Errorf("a team of topics without any team: %+v", out.To)
		}
	}
}
