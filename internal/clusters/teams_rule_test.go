package clusters

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/config"
	"koncierge/internal/model"
)

func TestTheRuleProposedTakesNothing(t *testing.T) {
	teams := model.NewTeams([]config.Team{
		{Name: "early", Topics: []string{`^orders\.old$`}},
		{Name: "mine", Topics: []string{`^mine$`}},
		{Name: "late", Topics: []string{`^stock-late$`, `^orders\.late$`}},
	})
	clusters := []ruleObjects{
		{Cluster: "a", Topics: []string{"orders.old", "orders.created", "orders.paid", "stock-in", "alone", "a+b"}},
		{Cluster: "b", Topics: []string{"stock-late", "orders.late"}},
		{Cluster: "c", Unread: true},
	}
	// said gives each rule: kind, pattern, proposed, gained, taken, kept.
	said := func(name, team, pattern string) string {
		t.Helper()
		a, err := teamRuleEffects(teams, teamObjectRef{objTopic, name}, team, pattern, clusters)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range a.Rules {
			gained, taken := 0, []string{}
			for _, g := range r.Gains {
				gained += g.N
			}
			for _, k := range r.Takes {
				taken = append(taken, fmt.Sprintf("%s@%s:%d", k.Team, k.Cluster, k.N))
			}
			out = append(out, fmt.Sprintf("%s %s %v +%d -%v =%d", r.Kind, r.Pattern, r.Proposed, gained, taken, r.Kept))
		}
		if a.proposed() == nil != (pattern != "") || len(a.Unread) != 1 {
			t.Errorf("%s: %+v", name, a)
		}
		return strings.Join(out, " | ")
	}
	for _, c := range []struct{ name, team, want string }{
		// a dot; the team before keeps its topic, the one after loses one on another cluster: the name then.
		{"orders.created", "mine", `prefix ^orders\. false +2 -[late@b:1] =1 | name ^orders\.created$ true +1 -[] =0`},
		// a dash
		{"stock-in", "early", `prefix ^stock- false +1 -[late@b:1] =0 | name ^stock-in$ true +1 -[] =0`},
		// neither
		{"alone", "mine", `name ^alone$ true +1 -[] =0`},
		// a new team comes last and takes from nobody
		{"orders.paid", "new", `prefix ^orders\. true +2 -[] =2 | name ^orders\.paid$ false +1 -[] =0`},
		// without a team, whoever owns is taken from
		{"orders.paid", "", `prefix ^orders\. false +2 -[early@a:1 late@b:1] =0 | name ^orders\.paid$ true +1 -[] =0`},
		// a name to escape
		{"a+b", "mine", `name ^a\+b$ true +1 -[] =0`},
	} {
		if got := said(c.name, c.team, ""); got != c.want {
			t.Errorf("%s for %q:\n got %s\nwant %s", c.name, c.team, got, c.want)
		}
	}
	if got, want := said("alone", "mine", `^orders`), `given ^orders false +2 -[late@b:1] =1`; got != want {
		t.Errorf("a given pattern: %s", got)
	}
	a, err := teamRuleEffects(teams, teamObjectRef{objTopic, "alone"}, "new", `^x`, clusters)
	if err != nil || !a.NewTeam || a.Rules[0].Covers {
		t.Errorf("new team, a rule that misses the object: %v %+v", err, a)
	}
	if b, _ := json.Marshal(a.Rules[0]); !strings.Contains(string(b), `"gains":[],"takes":[]`) {
		t.Errorf("nothing is said as empty: %s", b)
	}
	for _, bad := range []string{`(`, strings.Repeat("a", rulePatternMax+1)} {
		if _, err := teamRuleEffects(teams, teamObjectRef{objTopic, "alone"}, "", bad, clusters); !errors.Is(err, errRulePattern) {
			t.Errorf("%.20q: %v", bad, err)
		}
	}
}

// ruleRig serves three clusters: a and b are read, down never is.
func ruleRig(t *testing.T) *rolesRig {
	t.Helper()
	teams, _, _ := strings.Cut(teamsYAML, "clusters:")
	r := serveGovernance(t, teams+"clusters:\n  - {id: a, sim: small}\n  - {id: b, sim: small}\n  - {id: down, bootstrap: ['127.0.0.1:1']}\n")
	r.addLocal("admin", auth.RoleOperator, nil)
	r.addLocal("carol", auth.RoleNone, map[string]auth.Role{"a": auth.RoleReader})
	return r
}

func TestTheRuleSaysWhatItTakesOnEveryCluster(t *testing.T) {
	p := ruleRig(t).must("admin", localPassword)
	var out ruleAnswer
	if status := p.fetch("GET", "/api/v1/teams/rule?object=topic:audit-log&team=sales", nil, &out); status != 200 {
		t.Fatalf("rule: %d", status)
	}
	if len(out.Rules) != 2 || out.Rules[0].Starts != "audit-" || !out.Rules[0].Proposed || len(out.Rules[0].Gains) != 2 || out.Partial {
		t.Errorf("rules: %+v", out)
	}
	if status := p.fetch("GET", "/api/v1/teams/rule?object=topic:payments&team=sales&pattern=%5Epay", nil, &out); status != 200 || len(out.Rules) != 1 || out.Rules[0].Kind != "given" {
		t.Errorf("given: %d %+v", status, out)
	}
	for _, bad := range []string{"object=broker:1", "object=topic:", "object=topic:x&pattern=("} {
		if status := p.fetch("GET", "/api/v1/teams/rule?"+bad, nil, nil); status != 400 {
			t.Errorf("%s: %d", bad, status)
		}
	}
	var objects struct {
		Items []teamObject `json:"items"`
	}
	if status := p.fetch("GET", "/api/v1/clusters/a/teams/objects?team=-&type=topic&propose=true", nil, &objects); status != 200 || len(objects.Items) == 0 {
		t.Fatalf("objects: %d", status)
	}
	for _, o := range objects.Items {
		if o.Proposed == nil || o.Proposed.Pattern == "" {
			t.Errorf("no proposal: %+v", o)
		}
	}
	if status := p.fetch("GET", "/api/v1/clusters/a/teams/objects?propose=true&limit=101", nil, nil); status != 400 {
		t.Errorf("limit with propose: %d", status)
	}
}

func TestTheRuleNamesNoHiddenCluster(t *testing.T) {
	p := ruleRig(t).must("carol", localPassword)
	var out map[string]any
	if status := p.fetch("GET", "/api/v1/teams/rule?object=topic:audit-log", nil, &out); status != 200 {
		t.Fatalf("rule: %d", status)
	}
	b, _ := json.Marshal(out)
	if out["partial"] != true || strings.Contains(string(b), `"cluster":"b"`) || strings.Contains(string(b), "down") {
		t.Errorf("a hidden cluster: %s", b)
	}
}

func TestAClusterNotReadIsSaid(t *testing.T) {
	p := ruleRig(t).must("admin", localPassword)
	var out ruleAnswer
	p.fetch("GET", "/api/v1/teams/rule?object=topic:audit-log", nil, &out)
	if fmt.Sprint(out.Unread) != "[down]" {
		t.Errorf("unread: %+v", out)
	}
}

// A cluster whose consumer groups are not all listed is said, for the rule of a consumer group only.
func TestAClusterReadInPartIsSaid(t *testing.T) {
	clusters := []ruleObjects{{Cluster: "a", Groups: []string{"g-1"}}, {Cluster: "b", Groups: []string{}, GroupsIncomplete: true}}
	for kind, want := range map[string]string{objGroup: "[b]", objTopic: "[]"} {
		a, err := teamRuleEffects(flowTeams(), teamObjectRef{kind, "g-1"}, "sales", "", clusters)
		if err != nil || fmt.Sprint(a.GroupsIncomplete) != want || len(a.Unread) != 0 {
			t.Errorf("%s: %v %+v", kind, err, a)
		}
	}
}

// The proposals of the inventory say what their effect does not count.
func TestTheProposalsSayWhatTheyDoNotCount(t *testing.T) {
	r := ruleRig(t)
	var out struct {
		Partial bool     `json:"partial"`
		Unread  []string `json:"unread"`
	}
	path := "/api/v1/clusters/a/teams/objects?team=-&type=topic&propose=true"
	if status := r.must("admin", localPassword).fetch("GET", path, nil, &out); status != 200 || out.Partial || fmt.Sprint(out.Unread) != "[down]" {
		t.Errorf("admin: %d %+v", status, out)
	}
	out.Unread = nil
	if status := r.must("carol", localPassword).fetch("GET", path, nil, &out); status != 200 || !out.Partial || len(out.Unread) != 0 {
		t.Errorf("a hidden cluster: %d %+v", status, out)
	}
}
