package security

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

func rowKeys(r TopicRights) []string {
	var out []string
	for _, row := range r.Rows {
		out = append(out, string(row.Pattern)+":"+row.Name)
	}
	slices.Sort(out)
	return out
}

func rowOf(t *testing.T, r TopicRights, p Pattern, name string) TopicRow {
	t.Helper()
	for _, row := range r.Rows {
		if row.Pattern == p && row.Name == name {
			return row
		}
	}
	t.Fatalf("no row %s:%s", p, name)
	return TopicRow{}
}

func rowsFixture() *Index {
	a := func(p Pattern, name string) ACL { return acl(Topic, p, name, "User:a", "*", Read, Allow) }
	return NewIndex([]ACL{
		a(Prefixed, "sales."), a(Prefixed, "sales.eu."), a(Literal, "sales.us"),
		a(Literal, "orders"), a(Literal, "vanished"), a(Literal, "__consumer_offsets"), a(Literal, "*"),
		acl(Group, Literal, "g", "User:a", "*", Read, Allow),
	})
}

var rowsTopics = []string{"billing", "orders", "sales.eu.a", "sales.us"}

func TestTopicRowsRoots(t *testing.T) {
	r := rowsFixture().TopicRights(TopicRightsQuery{Topology: true, Topics: rowsTopics, Internal: []string{"__consumer_offsets"}})
	if got, want := rowKeys(r), []string{"literal:*", "literal:orders", "literal:vanished", "prefixed:sales."}; !slices.Equal(got, want) {
		t.Fatalf("rows %v, want %v", got, want)
	}
	sales := rowOf(t, r, Prefixed, "sales.")
	if *sales.Topics != 2 || sales.ACLs != 3 || !slices.Equal(sales.Sample, []string{"sales.eu.a", "sales.us"}) {
		t.Errorf("sales. row: %d topics, %d ACLs, %v", *sales.Topics, sales.ACLs, sales.Sample)
	}
	if n := *rowOf(t, r, Literal, "*").Topics; n != 4 {
		t.Errorf("the * row covers %d topics, want 4", n)
	}
	if n := *rowOf(t, r, Literal, "vanished").Topics; n != 0 {
		t.Errorf("a name without a topic covers %d", n)
	}
}

func TestTopicRowsWithoutTopology(t *testing.T) {
	r := rowsFixture().TopicRights(TopicRightsQuery{AllTopics: true})
	if r.Topology || r.Uncovered != nil || r.StarOnly != nil || r.Gone != nil {
		t.Errorf("nothing is counted without the topics: %+v", r)
	}
	if row := rowOf(t, r, Prefixed, "sales."); row.Topics != nil || row.Sample != nil {
		t.Errorf("a row without the topics: %+v", row)
	}
}

func TestUncoveredIsNotStarOnly(t *testing.T) {
	named := acl(Topic, Literal, "orders", "User:a", "*", Read, Allow)
	q := TopicRightsQuery{Topology: true, Topics: rowsTopics}
	r := NewIndex([]ACL{named}).TopicRights(q)
	if r.Uncovered.Count != 3 || r.StarOnly.Count != 0 {
		t.Errorf("without *: uncovered %d, star only %d", r.Uncovered.Count, r.StarOnly.Count)
	}
	r = NewIndex([]ACL{named, acl(Topic, Literal, "*", "User:ops", "*", Read, Allow)}).TopicRights(q)
	if r.Uncovered.Count != 0 || r.StarOnly.Count != 3 || !slices.Equal(r.StarOnly.Sample, []string{"billing", "sales.eu.a", "sales.us"}) {
		t.Errorf("with *: uncovered %d, star only %+v", r.Uncovered.Count, r.StarOnly)
	}
}

func TestGoneNeedsAllTopics(t *testing.T) {
	q := TopicRightsQuery{Topology: true, Topics: rowsTopics, Internal: []string{"__consumer_offsets"}}
	if r := rowsFixture().TopicRights(q); r.Gone != nil {
		t.Errorf("gone %+v although topics may be hidden", r.Gone)
	}
	q.AllTopics = true
	// sales.us exists, the internal name is never named.
	if r := rowsFixture().TopicRights(q); r.Gone == nil || r.Gone.Count != 1 || !slices.Equal(r.Gone.Sample, []string{"vanished"}) {
		t.Errorf("gone %+v", r.Gone)
	}
}

func allowedFrom(s HostScope, host string) bool {
	if s.OnlyFrom != nil {
		return slices.Contains(s.OnlyFrom, host)
	}
	return !slices.Contains(s.ExceptFrom, host)
}

var drawnHosts = []string{"h1", "h2", "elsewhere"}

// drawnACLs draws a set of ACLs where patterns, hosts and denials cross.
func drawnACLs(r *rand.Rand) []ACL {
	pick := func(l ...string) string { return l[r.IntN(len(l))] }
	var out []ACL
	for range 2 + r.IntN(14) {
		a := acl(Topic, Literal, pick("t1", "sales.a", "sales.b", "*", "gone"), pick("User:a", "User:b", "User:c", "User:*"),
			pick("*", "*", "h1", "h2"), []Operation{All, Read, Write, Delete}[r.IntN(4)], Allow)
		if r.IntN(3) == 0 {
			a.Pattern, a.Name = Prefixed, pick("sales.", "sales.a", "t")
		}
		if r.IntN(3) == 0 {
			a.Permission = Deny
		}
		out = append(out, a)
	}
	return out
}

func TestTopicRightsAgreeWithAuthorize(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	topics := []string{"other", "sales.a", "sales.ab", "sales.b", "t1"}
	settings := Settings{SuperUsersKnown: true, SuperUsers: []string{"User:c"}}
	for round := range 500 {
		acls := drawnACLs(r)
		x := NewIndex(acls)
		permitted := func(p, topic string, op Operation) bool {
			return slices.ContainsFunc(drawnHosts, func(h string) bool {
				return x.Authorize(p, h, Topic, topic, op, settings).Result == Allowed
			})
		}
		rows := x.topicRows()
		whole := x.TopicRights(TopicRightsQuery{Topology: true, Topics: topics, Settings: settings})
		for _, row := range whole.Rows {
			lo, hi := span(topics, row.Pattern, row.Name)
			for _, side := range []struct {
				op      Operation
				parties []Party
			}{{Write, row.Writers}, {Read, row.Readers}} {
				var named []string
				for _, a := range rows[RowKey{row.Pattern, row.Name}] {
					if a.Principal != WildcardPrincipal && applies(a, side.op) && !slices.Contains(named, a.Principal) {
						named = append(named, a.Principal)
					}
				}
				if len(named) != len(side.parties) {
					t.Fatalf("round %d, %s %s: %d named, %d listed\n%v", round, side.op, row.Name, len(named), len(side.parties), acls)
				}
				for _, party := range side.parties {
					count := 0
					for _, topic := range topics[lo:hi] {
						one := x.TopicRights(TopicRightsQuery{Topology: true, Topics: []string{topic}, Settings: settings})
						alone := rowOf(t, one, row.Pattern, row.Name)
						list := alone.Writers
						if side.op == Read {
							list = alone.Readers
						}
						got := list[slices.IndexFunc(list, func(o Party) bool { return o.Principal == party.Principal })]
						for _, h := range drawnHosts {
							want := x.Authorize(party.Principal, h, Topic, topic, side.op, settings).Result == Allowed
							if (got.Effect == EffectAllow && allowedFrom(got.HostScope, h)) != want {
								t.Fatalf("round %d: %s %s %s from %s: %+v, authorizer %v\n%v", round, party.Principal, side.op, topic, h, got, want, acls)
							}
						}
						if permitted(party.Principal, topic, side.op) {
							count++
						}
					}
					if *party.Topics != count || (hi > lo && (party.Effect == EffectAllow) != (count > 0)) {
						t.Fatalf("round %d: %s %s on %s: %s on %d topics, authorizer %d\n%v", round, party.Principal, side.op, row.Name, party.Effect, *party.Topics, count, acls)
					}
				}
			}
		}
	}
}

func TestOnlyFromAndExceptFrom(t *testing.T) {
	x := NewIndex([]ACL{
		acl(Topic, Literal, "orders", "User:only", "10.0.0.1", Read, Allow),
		acl(Topic, Literal, "orders", "User:except", "*", Read, Allow),
		acl(Topic, Literal, "orders", "User:except", "10.0.0.2", Read, Deny),
		acl(Topic, Prefixed, "sales.", "User:mixed", "*", Write, Allow),
		acl(Topic, Literal, "sales.a", "User:mixed", "10.0.0.3", Write, Deny),
		acl(Topic, Literal, "orders", "User:only", "*", Delete, Deny),
		acl(Topic, Literal, "orders", "User:only", "10.0.0.9", Delete, Deny),
	})
	r := x.TopicRights(TopicRightsQuery{Topology: true, Topics: []string{"orders", "sales.a", "sales.b"}})
	orders := rowOf(t, r, Literal, "orders")
	for _, p := range orders.Readers {
		switch p.Principal {
		case "User:only":
			if !slices.Equal(p.OnlyFrom, []string{"10.0.0.1"}) || p.ExceptFrom != nil || p.ByHost {
				t.Errorf("only: %+v", p)
			}
		case "User:except":
			if !slices.Equal(p.ExceptFrom, []string{"10.0.0.2"}) || p.OnlyFrom != nil || len(p.ACLs) != 2 {
				t.Errorf("except: %+v", p)
			}
		}
	}
	if len(orders.Refused) != 1 || orders.Refused[0].Operation != Delete || orders.Refused[0].Hosts != nil {
		t.Errorf("refused %+v", orders.Refused)
	}
	sales := rowOf(t, r, Prefixed, "sales.")
	if p := sales.Writers[0]; !p.ByHost || p.OnlyFrom != nil || p.ExceptFrom != nil || *p.Topics != 2 {
		t.Errorf("mixed: %+v", p)
	}
	// Without the topics the effect is still told, on the patterns.
	bare := x.TopicRights(TopicRightsQuery{})
	if p := rowOf(t, bare, Prefixed, "sales.").Writers[0]; p.Effect != EffectAllow || p.Topics != nil || !p.ByHost {
		t.Errorf("without topics: %+v", p)
	}
}

func TestStarHoldersStandOnTheStarRow(t *testing.T) {
	x := NewIndex([]ACL{
		acl(Topic, Literal, "*", "User:ops", "*", Write, Allow),
		acl(Topic, Literal, "orders", "User:app", "*", Write, Allow),
		acl(Topic, Literal, "orders", "User:*", "10.0.0.1", Read, Allow),
		acl(Topic, Literal, "orders", "User:refused", "*", Read, Deny),
	})
	r := x.TopicRights(TopicRightsQuery{Topology: true, Topics: []string{"billing", "orders"}})
	orders, star := rowOf(t, r, Literal, "orders"), rowOf(t, r, Literal, "*")
	if len(orders.Writers) != 1 || orders.Writers[0].Principal != "User:app" || len(star.Writers) != 1 || star.Writers[0].Principal != "User:ops" {
		t.Errorf("writers: orders %+v, * %+v", orders.Writers, star.Writers)
	}
	e := orders.Everyone
	if e == nil || e.Write != nil || e.Read == nil || *e.Read.Topics != 1 || !slices.Equal(e.Read.OnlyFrom, []string{"10.0.0.1"}) {
		t.Errorf("everyone: %+v", e)
	}
	if star.Everyone != nil {
		t.Errorf("everyone on *: %+v", star.Everyone)
	}
	if len(orders.Readers) != 1 || orders.Readers[0].Effect != EffectDeny {
		t.Errorf("refused in spite of everyone: %+v", orders.Readers)
	}
}

func TestRowsAreCappedProblemsFirst(t *testing.T) {
	var acls []ACL
	topics := []string{}
	for i := range MaxTopicRows + 5 {
		name := fmt.Sprintf("t%03d", i)
		topics = append(topics, name)
		acls = append(acls, acl(Topic, Literal, name, "User:app", "*", Read, Allow))
	}
	for i := range MaxParties + 3 {
		acls = append(acls, acl(Topic, Literal, "t052", fmt.Sprintf("User:w%02d", i), "*", Write, Allow))
	}
	acls = append(acls, acl(Topic, Literal, "t052", "User:zz", "*", Write, Deny), acl(Topic, Prefixed, "wide.", "User:app", "*", Read, Allow))
	topics = append(topics, "wide.a", "wide.b")
	x := NewIndex(acls)
	q := TopicRightsQuery{Topology: true, Topics: topics}
	r := x.TopicRights(q)
	if len(r.Rows) != MaxTopicRows || r.Rows[0].Name != "t052" || r.Rows[1].Name != "wide." {
		t.Fatalf("%d rows, first %s then %s", len(r.Rows), r.Rows[0].Name, r.Rows[1].Name)
	}
	if r.RowsMore == nil || r.RowsMore.Rows != 6 || *r.RowsMore.Topics != 6 {
		t.Errorf("more: %+v", r.RowsMore)
	}
	if first := r.Rows[0]; len(first.Writers) != MaxParties || first.WritersMore != 4 || first.Writers[0].Principal != "User:zz" {
		t.Errorf("writers: %d and %d more, first %s", len(first.Writers), first.WritersMore, first.Writers[0].Principal)
	}
	q.Row = &RowKey{Literal, "t052"}
	if one := x.TopicRights(q); len(one.Rows) != 1 || len(one.Rows[0].Writers) != MaxParties+4 || one.Rows[0].WritersMore != 0 || one.RowsMore != nil {
		t.Errorf("one row: %+v", one)
	}
	q.Row, q.Keep = nil, func(a ACL) bool { return a.Permission == Deny }
	kept := x.TopicRights(q)
	if len(kept.Rows) != 1 || kept.Rows[0].Name != "t052" || len(kept.Rows[0].Writers) != MaxParties {
		t.Errorf("kept: %v", rowKeys(kept))
	}
}

// The size of the large simulated cluster.
func BenchmarkTopicRights(b *testing.B) {
	var topics []string
	var acls []ACL
	for i := range 2506 {
		topics = append(topics, fmt.Sprintf("team%02d.topic%04d", i%40, i))
	}
	slices.Sort(topics)
	for i := range 2946 {
		a := acl(Topic, Literal, topics[i%len(topics)], fmt.Sprintf("User:app%03d", i%300), "*", []Operation{Read, Write}[i%2], Allow)
		switch {
		case i%20 == 0:
			a.Pattern, a.Name = Prefixed, fmt.Sprintf("team%02d.", i/20%10)
		case i%97 == 0:
			a.Name = Wildcard
		case i%101 == 0:
			a.Principal = WildcardPrincipal
		}
		acls = append(acls, a)
	}
	x := NewIndex(acls)
	q := TopicRightsQuery{Topology: true, Topics: topics, AllTopics: true}
	for b.Loop() {
		x.TopicRights(q)
	}
}

func TestADenialOfEveryoneIsTold(t *testing.T) {
	x := NewIndex([]ACL{acl(Topic, Literal, "orders", "User:*", "*", Write, Deny)})
	row := rowOf(t, x.TopicRights(TopicRightsQuery{Topology: true, Topics: []string{"orders"}}), Literal, "orders")
	if len(row.Refused) != 1 || row.Refused[0].Operation != Write || row.Refused[0].Principal != WildcardPrincipal {
		t.Errorf("refused: %+v", row.Refused)
	}
}

func TestADeniedAccountRanksItsRowFirst(t *testing.T) {
	x := NewIndex([]ACL{
		acl(Topic, Literal, "orders", "User:app", "*", Read, Allow),
		acl(Topic, Literal, "*", "User:app", "*", Read, Deny),
		acl(Topic, Prefixed, "big.", "User:app2", "*", Read, Allow),
	})
	for _, q := range []TopicRightsQuery{{Topology: true, Topics: []string{"big.a", "big.b", "orders"}}, {}} {
		rows := x.TopicRights(q).Rows
		at := func(name string) int { return slices.IndexFunc(rows, func(r TopicRow) bool { return r.Name == name }) }
		if at("orders") > at("big.") {
			t.Errorf("topology %v: the denied row comes after: %d, %d", q.Topology, at("orders"), at("big."))
		}
	}
}

// A super user passes every denial; without super.users nobody is known to be one or not.
func TestASuperUserOnARow(t *testing.T) {
	x := NewIndex([]ACL{
		acl(Topic, Literal, "orders", "User:root", "*", Read, Allow),
		acl(Topic, Literal, "orders", "User:root", "*", Read, Deny),
		acl(Topic, Literal, "orders", "User:root", "*", Delete, Deny),
		acl(Topic, Literal, "orders", "User:app", "*", Read, Allow),
		acl(Group, Literal, "g", "User:root", "*", Read, Allow),
		acl(Group, Literal, "g", "User:*", "*", Read, Deny),
	})
	q := TopicRightsQuery{Topology: true, Topics: []string{"orders"}, Settings: Settings{SuperUsersKnown: true, SuperUsers: []string{"User:root"}}}
	row := rowOf(t, x.TopicRights(q), Literal, "orders")
	of := func(row TopicRow, name string) Party {
		return row.Readers[slices.IndexFunc(row.Readers, func(p Party) bool { return p.Principal == name })]
	}
	root, app := of(row, "User:root"), of(row, "User:app")
	if root.Effect != EffectAllow || root.SuperUser == nil || !*root.SuperUser || len(root.ACLs) != 0 || app.SuperUser == nil || *app.SuperUser || len(app.ACLs) != 1 {
		t.Errorf("root %+v, app %+v", root, app)
	}
	if len(row.Refused) != 0 || urgency(row, x.topicRows()[RowKey{Literal, "orders"}], q.Settings) != 2 {
		t.Errorf("a denial against a super user refuses nothing: %+v", row.Refused)
	}
	all := x.AccountRights(AccountRightsQuery{TopicRightsQuery: q})
	if a := accountOf(t, all, "root"); !slices.Equal(a.Reads, []RowKey{{Literal, "orders"}}) || len(a.Refused) != 0 {
		t.Errorf("account: %+v", a)
	}
	if b, _ := x.RightsSummary(q, x.TopicRights(q), all); !slices.Contains(b.Groups.Accounts.Sample, "User:root") {
		t.Errorf("groups: %+v", b.Groups)
	}
	q.Settings = Settings{}
	row = rowOf(t, x.TopicRights(q), Literal, "orders")
	if p := of(row, "User:root"); p.Effect != EffectDeny || p.SuperUser != nil {
		t.Errorf("unknown: %+v", p)
	}
	b, err := json.Marshal([]any{of(row, "User:root"), accountOf(t, x.AccountRights(AccountRightsQuery{TopicRightsQuery: q}), "app")})
	if err != nil || strings.Contains(string(b), "super_user") {
		t.Errorf("not known is absent: %s %v", b, err)
	}
}

func TestTheACLsOfAPartyAreBounded(t *testing.T) {
	acls := []ACL{acl(Topic, Literal, "*", "User:app", "*", Read, Allow)}
	for i := range MaxPartyACLs + 4 {
		acls = append(acls, acl(Topic, Literal, fmt.Sprintf("t%02d", i), "User:*", "*", Read, Allow))
	}
	// Sorts after every other: a cut must not hide it.
	acls = append(acls, acl(Topic, Literal, "zz", "User:app", "*", Read, Deny))
	x := NewIndex(acls)
	var topics []string
	for _, a := range acls[1:] {
		topics = append(topics, a.Name)
	}
	q := TopicRightsQuery{Topology: true, Topics: topics}
	p := rowOf(t, x.TopicRights(q), Literal, "*").Readers[0]
	if len(p.ACLs) != MaxPartyACLs || p.ACLsTotal != MaxPartyACLs+6 || p.ACLs[0].Permission != Deny {
		t.Errorf("%d of %d, first %+v", len(p.ACLs), p.ACLsTotal, p.ACLs[0])
	}
	q.Row = &RowKey{Literal, Wildcard}
	if p := x.TopicRights(q).Rows[0].Readers[0]; len(p.ACLs) != MaxPartyACLs+6 || p.ACLsTotal != len(p.ACLs) {
		t.Errorf("one row: %d of %d", len(p.ACLs), p.ACLsTotal)
	}
}

// * covers the topics of the other rows: they are not counted twice.
func TestRowsMoreCountsEachTopicOnce(t *testing.T) {
	acls := []ACL{acl(Topic, Literal, "*", "User:ops", "*", Read, Allow)}
	var topics []string
	for i := range MaxTopicRows + 2 {
		name := fmt.Sprintf("t%02d", i)
		topics = append(topics, name)
		acls = append(acls, acl(Topic, Literal, name, "User:app", "*", Read, Deny))
	}
	r := NewIndex(acls).TopicRights(TopicRightsQuery{Topology: true, Topics: topics})
	if r.RowsMore == nil || r.RowsMore.Rows != 3 || *r.RowsMore.Topics != len(topics) {
		t.Errorf("more: %+v, %d topics", r.RowsMore, *r.RowsMore.Topics)
	}
}
