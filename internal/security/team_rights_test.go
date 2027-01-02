package security

import (
	"maps"
	"math/rand/v2"
	"slices"
	"testing"
)

var (
	teamNames  = []string{"sales", "payments"}
	teamTopics = []string{"misc", "pay.in", "pay.out", "sales.a", "sales.b", "sales.c"}
	teamOfName = map[string]string{"pay.in": "payments", "pay.out": "payments", "sales.a": "sales", "sales.b": "sales", "sales.c": "sales"}
)

func teamsOf(accounts map[string]string) func(string) string {
	return func(p string) string { return accounts[p] }
}

func teamRights(x *Index, q TopicRightsQuery, accounts map[string]string) TeamRights {
	q.Topology, q.Topics = true, teamTopics
	team := make([]string, len(teamTopics))
	for i, n := range teamTopics {
		team[i] = teamOfName[n]
	}
	return x.TeamRights(q, teamNames, team, teamsOf(accounts))
}

// linkOf finds the link between two sides, by their kind and name.
func linkOf(t *testing.T, r TeamRights, from, to, right string) *TeamLink {
	t.Helper()
	at := func(kind TeamKind, name string) string {
		if kind == TeamTeam {
			return name
		}
		return string(kind)
	}
	for i := range r.Links {
		l := &r.Links[i]
		if at(r.From[l.From].Kind, r.From[l.From].Name) == from && at(r.To[l.To].Kind, r.To[l.To].Name) == to && l.Right == right {
			return l
		}
	}
	return nil
}

func TestTeamRightsCountsTopicsNotACLs(t *testing.T) {
	x := NewIndex([]ACL{
		acl(Topic, Prefixed, "sales.", "User:a", "*", Write, Allow),
		acl(Topic, Literal, "sales.a", "User:a", "*", Write, Allow),
		acl(Topic, Prefixed, "sales.", "User:b", "*", Write, Allow),
		acl(Topic, Literal, "pay.in", "User:a", "*", Read, Allow),
	})
	r := teamRights(x, TopicRightsQuery{}, map[string]string{"User:a": "sales", "User:b": "sales"})
	w := linkOf(t, r, "sales", "sales", "write")
	if w == nil || w.Topics != 3 || w.Accounts != 2 {
		t.Fatalf("sales writes sales: %+v", w)
	}
	if len(w.Who) != 2 || w.Who[0].Principal != "User:a" || w.Who[0].Name != "sales." || w.Who[0].Pattern != Prefixed {
		t.Errorf("who: %+v", w.Who)
	}
	if l := linkOf(t, r, "sales", "payments", "read"); l == nil || l.Topics != 1 || l.Accounts != 1 {
		t.Errorf("sales reads payments: %+v", l)
	}
	if r.From[0].Accounts != 2 || r.To[0].Topics != 3 || r.To[1].Topics != 2 || len(r.To) != 3 || r.To[2].Kind != TeamNone || r.To[2].Topics != 1 {
		t.Errorf("sides: %+v %+v", r.From, r.To)
	}
}

// The ACL named beside an account is one that opens topics: a prefix that is refused whole gives none of them.
func TestTeamRightsNameTheACLThatOpens(t *testing.T) {
	x := NewIndex([]ACL{
		acl(Topic, Prefixed, "sales.", "User:a", "*", Write, Allow),
		acl(Topic, Prefixed, "sales.", "User:a", "*", Write, Deny),
		acl(Topic, Prefixed, "pay.", "User:a", "*", Write, Allow),
		acl(Topic, Literal, "pay.in", "User:a", "*", Write, Deny),
		acl(Topic, Literal, "pay.out", "User:a", "*", All, Allow),
		acl(Topic, Literal, "pay.in", "User:b", "*", Write, Allow),
	})
	r := teamRights(x, TopicRightsQuery{}, map[string]string{"User:a": "sales", "User:b": "sales"})
	if l := linkOf(t, r, "sales", "sales", "write"); l != nil {
		t.Errorf("all refused: %+v", l)
	}
	l := linkOf(t, r, "sales", "payments", "write")
	if l == nil || l.Topics != 2 || l.Accounts != 2 || l.Who[0] != (TeamWho{"User:a", Prefixed, "pay.", 1}) || l.Who[1] != (TeamWho{"User:b", Literal, "pay.in", 1}) {
		t.Errorf("payments: %+v", l)
	}
	x = NewIndex([]ACL{
		acl(Topic, Prefixed, "pay.", "User:a", "*", Write, Allow),
		acl(Topic, Prefixed, "pay.", "User:a", "10.0.0.1", Write, Deny),
		acl(Topic, Prefixed, "pay.", "User:a", "*", Write, Deny),
		acl(Topic, Prefixed, "sales.", "User:a", "*", Write, Allow),
		acl(Topic, Literal, "sales.a", "User:a", "*", Write, Deny),
		acl(Topic, Literal, "sales.b", "User:a", "*", Write, Deny),
	})
	r = teamRights(x, TopicRightsQuery{}, map[string]string{"User:a": "sales"})
	if l := linkOf(t, r, "sales", "sales", "write"); l == nil || l.Topics != 1 || l.Who[0].Name != "sales." {
		t.Errorf("sales: %+v", l)
	}
	// An ACL for a machine that a denial of this machine undoes opens nothing, though another ACL opens one of its topics.
	x = NewIndex([]ACL{
		acl(Topic, Prefixed, "pay.", "User:a", "10.0.0.1", Write, Allow),
		acl(Topic, Prefixed, "pay.", "User:*", "10.0.0.1", Write, Deny),
		acl(Topic, Literal, "pay.in", "User:a", "*", Write, Allow),
	})
	r = teamRights(x, TopicRightsQuery{}, map[string]string{"User:a": "sales"})
	if l := linkOf(t, r, "sales", "payments", "write"); l == nil || l.Topics != 1 || l.Who[0] != (TeamWho{"User:a", Literal, "pay.in", 1}) {
		t.Errorf("a machine that is denied: %+v", l)
	}
}

func TestTeamRightsDenialsTakeTopicsAway(t *testing.T) {
	x := NewIndex([]ACL{
		acl(Topic, Literal, "*", "User:a", "*", Write, Allow),
		acl(Topic, Prefixed, "pay.", "User:a", "*", Write, Deny),
		acl(Topic, Literal, "sales.b", "User:*", "*", Write, Deny),
		// Denied from a machine only: the account still writes from the others.
		acl(Topic, Literal, "pay.in", "User:a", "h1", Write, Deny),
	})
	r := teamRights(x, TopicRightsQuery{}, map[string]string{"User:a": "sales"})
	if l := linkOf(t, r, "sales", "payments", "write"); l != nil {
		t.Errorf("denied topics counted: %+v", l)
	}
	if l := linkOf(t, r, "sales", "sales", "write"); l == nil || l.Topics != 2 {
		t.Errorf("sales.b is refused to everyone: %+v", l)
	}
	only := NewIndex([]ACL{
		acl(Topic, Literal, "*", "User:a", "*", Write, Allow),
		acl(Topic, Literal, "pay.in", "User:a", "h1", Write, Deny),
	})
	r = teamRights(only, TopicRightsQuery{}, map[string]string{"User:a": "sales"})
	if l := linkOf(t, r, "sales", "payments", "write"); l == nil || l.Topics != 2 {
		t.Errorf("a denial from one machine takes nothing: %+v", l)
	}
}

func TestTeamRightsWithoutTeamOnBothSides(t *testing.T) {
	x := NewIndex([]ACL{
		acl(Topic, Literal, "misc", "User:lone", "*", Write, Allow),
		acl(Topic, Literal, "sales.a", "User:lone", "*", Read, Allow),
		acl(Topic, Literal, "misc", "User:a", "*", Read, Allow),
		acl(Group, Literal, "g", "User:groups", "*", Read, Allow),
	})
	r := teamRights(x, TopicRightsQuery{}, map[string]string{"User:a": "sales"})
	if l := linkOf(t, r, "none", "none", "write"); l == nil || l.Topics != 1 || l.Accounts != 1 {
		t.Errorf("without a team to without a team: %+v", l)
	}
	if l := linkOf(t, r, "none", "sales", "read"); l == nil || l.Topics != 1 {
		t.Errorf("without a team reads a team: %+v", l)
	}
	if l := linkOf(t, r, "sales", "none", "read"); l == nil {
		t.Errorf("a team reads what has none")
	}
	// An account that holds a group only is counted in its box, without a ribbon.
	if none := r.From[slices.IndexFunc(r.From, func(f TeamFrom) bool { return f.Kind == TeamNone })]; none.Accounts != 2 {
		t.Errorf("accounts without a team: %+v", r.From)
	}
	for _, l := range r.Links {
		if r.From[l.From].Kind == TeamNone && l.Topics == 0 {
			t.Errorf("empty link %+v", l)
		}
	}
}

func TestTeamRightsEveryoneApart(t *testing.T) {
	x := NewIndex([]ACL{
		acl(Topic, Prefixed, "sales.", "User:*", "*", Write, Allow),
		acl(Topic, Literal, "sales.c", "User:*", "*", Write, Deny),
		acl(Topic, Literal, "pay.in", "User:a", "*", Read, Allow),
	})
	r := teamRights(x, TopicRightsQuery{}, map[string]string{"User:a": "sales"})
	if l := linkOf(t, r, "everyone", "sales", "write"); l == nil || l.Topics != 2 || l.Accounts != 1 || l.Who[0].Principal != "User:*" {
		t.Fatalf("everyone: %+v", l)
	}
	if l := linkOf(t, r, "sales", "sales", "write"); l != nil {
		t.Errorf("what User:* is given is not the team's own: %+v", l)
	}
	if n := r.From[len(r.From)-1]; n.Kind != TeamEveryone || n.Accounts != 1 {
		t.Errorf("last side: %+v", n)
	}
	// Only what User:* is refused weighs on an account.
	if l := linkOf(t, r, "sales", "payments", "read"); l == nil || l.Topics != 1 {
		t.Errorf("read: %+v", l)
	}
}

func TestTeamRightsLeavesSuperUsersOut(t *testing.T) {
	x := NewIndex([]ACL{
		acl(Topic, Literal, "*", "User:root", "*", All, Allow),
		acl(Topic, Literal, "sales.a", "User:a", "*", Write, Allow),
	})
	q := TopicRightsQuery{Settings: Settings{SuperUsersKnown: true, SuperUsers: []string{"User:root"}}}
	r := teamRights(x, q, map[string]string{"User:a": "sales", "User:root": "payments"})
	if len(r.Links) != 1 || r.From[1].Accounts != 0 || r.From[0].Accounts != 1 {
		t.Errorf("super user drawn: %+v", r)
	}
	// Unknown super users: the account is drawn like another.
	r = teamRights(x, TopicRightsQuery{}, map[string]string{"User:a": "sales", "User:root": "payments"})
	if r.From[1].Accounts != 1 || linkOf(t, r, "payments", "sales", "write") == nil {
		t.Errorf("account hidden: %+v", r)
	}
}

func TestTeamRightsKeepChoosesAccountsNotRights(t *testing.T) {
	x := NewIndex([]ACL{
		acl(Topic, Literal, "sales.a", "User:a", "*", Write, Allow),
		acl(Group, Literal, "g", "User:a", "*", Read, Allow),
		acl(Topic, Literal, "pay.in", "User:b", "*", Write, Allow),
	})
	keep := func(a ACL) bool { return a.ResourceType == Group }
	r := teamRights(x, TopicRightsQuery{Keep: keep}, map[string]string{"User:a": "sales", "User:b": "payments"})
	if l := linkOf(t, r, "sales", "sales", "write"); l == nil || l.Topics != 1 {
		t.Errorf("a kept account keeps its rights, whatever the ACL kept: %+v", l)
	}
	if linkOf(t, r, "payments", "payments", "write") != nil || r.From[1].Accounts != 0 {
		t.Errorf("an account without an ACL kept is drawn: %+v", r)
	}
}

func TestTeamRightsWithoutTopology(t *testing.T) {
	x := NewIndex([]ACL{acl(Topic, Literal, "sales.a", "User:a", "*", Write, Allow)})
	r := x.TeamRights(TopicRightsQuery{}, teamNames, nil, teamsOf(nil))
	if r.Topology || len(r.Links) != 0 || r.Links == nil {
		t.Errorf("%+v", r)
	}
}

// Every link is what the authorizer says of its topics, one by one.
func TestTeamRightsAgreeWithAuthorize(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	topics := []string{"other", "sales.a", "sales.ab", "sales.b", "t1"}
	teamOf := []string{"", "T1", "T1", "T2", "T2"}
	accounts := map[string]string{"User:a": "T1"}
	settings := Settings{SuperUsersKnown: true, SuperUsers: []string{"User:c"}}
	type key struct{ from, to, right string }
	side := func(kind TeamKind, name string) string {
		if kind == TeamTeam {
			return name
		}
		return string(kind)
	}
	for round := range 3000 {
		acls := drawnACLs(r)
		x := NewIndex(acls)
		// What User:* is given is counted under "everyone", what it is refused weighs on every account.
		own := NewIndex(slices.DeleteFunc(slices.Clone(acls), func(a ACL) bool {
			return a.Principal == WildcardPrincipal && a.Permission == Allow
		}))
		got := x.TeamRights(TopicRightsQuery{Topology: true, Topics: topics, Settings: settings}, []string{"T1", "T2"}, teamOf, teamsOf(accounts))
		have := map[key]int{}
		for _, l := range got.Links {
			have[key{side(got.From[l.From].Kind, got.From[l.From].Name), side(got.To[l.To].Kind, got.To[l.To].Name), l.Right}] = l.Topics
		}
		// The topics that some account of a side may touch, each once, and those of each account.
		touched := map[key]map[int]bool{}
		by := map[key]map[string][]string{}
		for i := range topics {
			to := "none"
			if teamOf[i] != "" {
				to = teamOf[i]
			}
			for _, p := range []string{"User:a", "User:b", WildcardPrincipal} {
				from, index := accounts[p], own
				switch {
				case p == WildcardPrincipal:
					from, index = "everyone", x
				case from == "":
					from = "none"
				}
				for op, right := range map[Operation]string{Write: "write", Read: "read"} {
					// A right bound to a machine is asked from that machine: Authorize without a host refuses it.
					if slices.ContainsFunc(drawnHosts, func(h string) bool {
						return index.Authorize(p, h, Topic, topics[i], op, settings).Result == Allowed
					}) {
						k := key{from, to, right}
						if touched[k] == nil {
							touched[k], by[k] = map[int]bool{}, map[string][]string{}
						}
						touched[k][i] = true
						by[k][p] = append(by[k][p], topics[i])
					}
				}
			}
		}
		want := map[key]int{}
		for k, set := range touched {
			want[k] = len(set)
		}
		if !maps.Equal(have, want) {
			t.Fatalf("round %d: links %v, authorizer %v\n%v", round, have, want, acls)
		}
		// Each account of a link is counted with its own topics, and the ACL named beside it opens one of them.
		for _, l := range got.Links {
			reach := by[key{side(got.From[l.From].Kind, got.From[l.From].Name), side(got.To[l.To].Kind, got.To[l.To].Name), l.Right}]
			if l.Accounts != len(reach) || len(l.Who) != min(len(reach), MaxTeamWho) {
				t.Fatalf("round %d: %+v, the authorizer finds %v\n%v", round, l, reach, acls)
			}
			for _, w := range l.Who {
				opens := slices.ContainsFunc(reach[w.Principal], func(topic string) bool {
					lo, hi := span(topics, w.Pattern, w.Name)
					return slices.Contains(topics[lo:hi], topic)
				})
				if w.Topics != len(reach[w.Principal]) || !opens {
					t.Fatalf("round %d: %+v, the authorizer finds %v\n%v", round, w, reach[w.Principal], acls)
				}
			}
		}
	}
}

// Teamed and Named count the accounts that an ACL names before the filter and before the super users are left out: what the advice "give the
// accounts a team" rests on.
func TestTeamRightsSaysHowManyHaveATeam(t *testing.T) {
	x := NewIndex([]ACL{
		acl(Topic, Literal, "*", "User:root", "*", All, Allow),
		acl(Topic, Literal, "sales.a", "User:a", "*", Write, Allow),
		acl(Topic, Literal, "pay.in", "User:b", "*", Write, Allow),
		acl(Topic, Literal, "pay.in", "User:*", "*", Read, Allow),
	})
	teams := map[string]string{"User:a": "sales", "User:root": "payments"}
	keep := func(a ACL) bool { return a.Principal == "User:b" }
	q := TopicRightsQuery{Keep: keep, Settings: Settings{SuperUsersKnown: true, SuperUsers: []string{"User:root"}}}
	r := teamRights(x, q, teams)
	if r.Named != 3 || r.Teamed != 2 {
		t.Errorf("a filter or a super user changed the count: named %d teamed %d", r.Named, r.Teamed)
	}
	// Without topics read the figures are still there.
	r = x.TeamRights(TopicRightsQuery{}, teamNames, nil, teamsOf(teams))
	if r.Named != 3 || r.Teamed != 2 {
		t.Errorf("without topology: named %d teamed %d", r.Named, r.Teamed)
	}
	if r = teamRights(NewIndex(nil), TopicRightsQuery{}, nil); r.Named != 0 || r.Teamed != 0 || r.Hint != nil {
		t.Errorf("no ACL: %+v", r)
	}
}

// The example is the first word of the names that the topics of one team and at least two accounts without a team share.
func TestTeamRightsHint(t *testing.T) {
	topics := []string{"billing.a", "orders-created", "orders-paid", "stock_in", "stock_out"}
	team := []string{"payments", "sales", "sales", "stock", "stock"}
	names := []string{"payments", "sales", "stock"}
	acls := func(principals ...string) *Index {
		var list []ACL
		for _, p := range principals {
			list = append(list, acl(Topic, Literal, "orders-created", p, "*", Write, Allow))
		}
		return NewIndex(list)
	}
	hint := func(x *Index, of map[string]string) *TeamHint {
		return x.TeamRights(TopicRightsQuery{Topology: true, Topics: topics}, names, team, teamsOf(of)).Hint
	}
	x := acls("User:orders-1", "User:orders-2", "User:orders-3", "User:stock-1", "User:stock-2", "User:billing-1", "User:alone")
	// orders: three accounts, topics of sales only; stock: two accounts, topics of stock only; billing: one account.
	if h := hint(x, nil); h == nil || *h != (TeamHint{Prefix: "orders-", Accounts: 3, Team: "sales"}) {
		t.Errorf("hint: %+v", h)
	}
	// Two teams sharing the word give no example.
	shared := append(slices.Clone(topics), "orders.x")
	shareTeam := append(slices.Clone(team), "payments")
	r := x.TeamRights(TopicRightsQuery{Topology: true, Topics: shared}, names, shareTeam, teamsOf(nil))
	if r.Hint == nil || r.Hint.Prefix != "stock-" || r.Hint.Accounts != 2 {
		t.Errorf("a word of two teams is not offered, the next is: %+v", r.Hint)
	}
	// The most accounts first, then the alphabet.
	y := acls("User:stock-1", "User:stock-2", "User:orders-1", "User:orders-2")
	if h := hint(y, nil); h == nil || h.Prefix != "orders-" {
		t.Errorf("tie: %+v", h)
	}
	// One account that has a team: no example, the advice is no longer to give teams to all.
	if h := hint(x, map[string]string{"User:alone": "sales"}); h != nil {
		t.Errorf("an account has a team: %+v", h)
	}
	// Topics not read: no example.
	if h := x.TeamRights(TopicRightsQuery{}, names, nil, teamsOf(nil)).Hint; h != nil {
		t.Errorf("without topics: %+v", h)
	}
}
