package clusters

import (
	"net/url"
	"slices"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/security"
	"koncierge/internal/source"
)

func TestSecurityRights(t *testing.T) {
	r := rigWith(t, securitySim)
	r.run(2)
	const path = "/api/v1/clusters/demo/security/rights"
	var all rightsOut
	if status := r.get(path, &all); status != 200 || all.SecurityRightsBody == nil {
		t.Fatalf("rights: %d %+v", status, all.readState)
	}
	if !all.Topology || len(all.Rows) == 0 || len(all.Accounts) == 0 || all.AllTopics == nil || !*all.AllTopics || all.Beyond.Uncovered == nil || all.Summary.ACLs == 0 {
		t.Fatalf("%+v", all.SecurityRightsBody)
	}
	row := all.Rows[0]
	var one rightsOut
	r.get(path+"?row="+string(row.Pattern)+":"+row.Name, &one)
	if len(one.Rows) != 1 || one.Rows[0].Name != row.Name {
		t.Errorf("one row: %+v", one.Rows)
	}
	if status := r.get(path+"?row=nope", nil); status != 400 {
		t.Errorf("bad row: %d", status)
	}
}

func TestSecurityRightsFilterKeepsTheEffect(t *testing.T) {
	r := rigWith(t, securitySim)
	r.run(2)
	var all, denied rightsOut
	r.get("/api/v1/clusters/demo/security/rights", &all)
	r.get("/api/v1/clusters/demo/security/rights?permission=deny", &denied)
	if len(denied.Rows) == 0 || len(denied.Rows) >= len(all.Rows) || len(denied.Accounts) >= len(all.Accounts) {
		t.Fatalf("%d of %d rows, %d of %d accounts", len(denied.Rows), len(all.Rows), len(denied.Accounts), len(all.Accounts))
	}
	for _, row := range denied.Rows {
		i := slices.IndexFunc(all.Rows, func(o security.TopicRow) bool { return o.Pattern == row.Pattern && o.Name == row.Name })
		if i < 0 || len(all.Rows[i].Writers) != len(row.Writers) || len(all.Rows[i].Readers) != len(row.Readers) {
			t.Errorf("row %s changed", row.Name)
		}
	}
	if denied.Summary.ACLs != all.Summary.ACLs {
		t.Errorf("the summary follows the filters")
	}
}

// The largest set of the simulator: the time is told, only a far overrun fails.
func TestSecurityRightsOfALargeCluster(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: large\n")
	r.c.coll.CollectTopology(r.ctx)
	for range 2 {
		var out rightsOut
		begin := time.Now()
		if status := r.get("/api/v1/clusters/demo/security/rights", &out); status != 200 || out.SecurityRightsBody == nil {
			t.Fatalf("%d %+v", status, out.readState)
		}
		t.Logf("%s: %d ACLs, %d rows, %d accounts", time.Since(begin), out.Summary.ACLs, len(out.Rows), len(out.Accounts)+out.AccountsMore)
		if out.RowsMore != nil {
			t.Logf("%d rows more", out.RowsMore.Rows)
		}
	}
}

func TestSecurityRightsAllTopics(t *testing.T) {
	acl := func(name, who string, op security.Operation, perm security.Permission) security.ACL {
		return security.ACL{ResourceType: security.Topic, Pattern: security.Literal, Name: name, Principal: who, Host: "*", Operation: op, Permission: perm}
	}
	c := &Cluster{}
	c.Cfg.Principal = "User:k"
	see := func(s security.Settings, acls ...security.ACL) *bool {
		return c.describesAllTopics(security.NewIndex(acls), s)
	}
	open := true
	star := acl("*", "User:k", security.Describe, security.Allow)
	if v := see(security.Settings{}, star); v == nil || !*v {
		t.Errorf("Describe on *: %v", v)
	}
	if v := see(security.Settings{}, star, acl("hidden", "User:*", security.Describe, security.Deny)); v == nil || *v {
		t.Errorf("one topic refused: %v", v)
	}
	if v := see(security.Settings{AllowEveryone: &open}); v == nil || *v {
		t.Errorf("no ACL at all: %v", v)
	}
	if v := see(security.Settings{SuperUsersKnown: true, SuperUsers: []string{"User:k"}}); v == nil || !*v {
		t.Errorf("super user: %v", v)
	}
	c.Cfg.Principal = ""
	if v := see(security.Settings{}, star); v != nil {
		t.Errorf("account unknown: %v", *v)
	}
}

// The list of ACLs and the rights take the same filters, so that both show the same.
func TestSecurityRightsSearchAccountAndEveryone(t *testing.T) {
	r := rigWith(t, securitySim)
	r.run(2)
	const base = "/api/v1/clusters/demo/security/"
	var all rightsOut
	r.get(base+"rights", &all)
	i := slices.IndexFunc(all.Accounts, func(a security.Account) bool { return a.ACLsKept > 1 })
	if i < 0 {
		t.Fatal("no account with ACLs")
	}
	name := all.Accounts[i].Principal
	for _, query := range []string{"account=" + url.QueryEscape(name), "q=" + url.QueryEscape(name[:len(name)-1]), "everyone=1", "account=nobody"} {
		var list aclPage
		var out rightsOut
		r.get(base+"acls?limit=1000&"+query, &list)
		r.get(base+"rights?"+query, &out)
		if out.SecurityRightsBody == nil || out.Summary.ACLs != all.Summary.ACLs {
			t.Fatalf("%s: %+v", query, out.SecurityRightsBody)
		}
		kept := 0
		for _, a := range out.Accounts {
			kept += a.ACLsKept
		}
		named := 0
		for _, a := range list.Items {
			if a.Principal != security.WildcardPrincipal {
				named++
			}
		}
		if kept != named {
			t.Errorf("%s: %d ACLs in the list, %d on the accounts, %d rows", query, list.Total, kept, len(out.Rows))
		}
		if query == "account=nobody" && (list.Total != 0 || len(out.Rows) != 0) {
			t.Errorf("%s: %d ACLs, %d rows", query, list.Total, len(out.Rows))
		}
	}
}

func TestSecurityEveryoneIsOneOrRefused(t *testing.T) {
	r := rigWith(t, securitySim)
	r.run(2)
	for _, route := range []string{"acls", "rights", "flow"} {
		if status := r.get("/api/v1/clusters/demo/security/"+route+"?everyone=true", nil); status != 400 {
			t.Errorf("%s: %d", route, status)
		}
	}
}

// A name is said gone only by topics that are those of the cluster: read by a collection that came, and not long before the ACLs.
func TestTopicsTooOldTellNothingGone(t *testing.T) {
	topo := &source.Topology{At: t0.UnixMilli()}
	ok := collector.Health{LastTopologyOK: true, TopologyDuration: 2000}
	for name, c := range map[string]struct {
		hl   collector.Health
		t    *source.Topology
		age  time.Duration
		want bool
	}{
		"fresh":           {ok, topo, time.Second, true},
		"one period old":  {ok, topo, 32 * time.Second, true},
		"a period missed": {ok, topo, 33 * time.Second, false},
		"failed since":    {collector.Health{}, topo, time.Second, false},
		"never read":      {ok, nil, 0, false},
	} {
		if got := topicsCurrent(c.hl, c.t, t0.Add(c.age), 30*time.Second); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestSecurityGoneNeedsCurrentTopics(t *testing.T) {
	r := rigWith(t, securitySim)
	r.run(2)
	get := func() (rightsOut, usersOut) {
		var rights rightsOut
		var users usersOut
		r.get("/api/v1/clusters/demo/security/rights", &rights)
		r.get("/api/v1/clusters/demo/security/users", &users)
		return rights, users
	}
	at := r.c.coll.Latest().Topology.At
	rights, users := get()
	if rights.Beyond.Gone == nil || users.Summary.Review.GoneTopic == nil || rights.TopologyAt != at || users.TopologyAt != at {
		t.Fatalf("current: %+v %+v", rights.Beyond.Gone, users.Summary.Review)
	}
	r.clk.Advance(5 * time.Minute)
	rights, users = get()
	if rights.Beyond.Gone != nil || users.Summary.Review.GoneTopic != nil || rights.TopologyAt != at || users.TopologyAt != at || rights.Beyond.Uncovered == nil {
		t.Errorf("old: %+v %+v", rights.Beyond.Gone, users.Summary.Review)
	}
}

// The state and the date of the ACLs are told apart from those of the accounts, which the review rests on.
func TestUsersSayTheReadingOfTheACLs(t *testing.T) {
	r := rigWith(t, securitySim)
	r.run(2)
	for _, query := range []string{"", "?no_acl=1"} {
		var out usersOut
		r.get("/api/v1/clusters/demo/security/users"+query, &out)
		if out.ACLs == nil || out.ACLs.State != security.StateOK || out.ACLs.At == 0 {
			t.Errorf("%q: %+v", query, out.ACLs)
		}
	}
}
