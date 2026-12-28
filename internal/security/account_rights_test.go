package security

import (
	"cmp"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

func accountOf(t *testing.T, all []Account, name string) Account {
	t.Helper()
	i := slices.IndexFunc(all, func(a Account) bool { return a.Principal == "User:"+name })
	if i < 0 {
		t.Fatalf("no account %s", name)
	}
	return all[i]
}

func TestAccountKinds(t *testing.T) {
	a := func(rt ResourceType, name, who string, op Operation, perm Permission) ACL {
		return acl(rt, Literal, name, "User:"+who, "*", op, perm)
	}
	x := NewIndex([]ACL{
		a(Cluster, ClusterName, "ops", Alter, Allow),
		a(Cluster, ClusterName, "former", Alter, Allow), a(Cluster, ClusterName, "former", Alter, Deny),
		a(Topic, "*", "etl", Read, Allow),
		a(Topic, "orders", "app", Write, Allow), a(Topic, "orders", "app", Read, Allow),
		a(Topic, "orders", "reader", Read, Allow),
		a(Group, "g", "grouper", Read, Allow),
		a(Topic, "orders", "looker", Describe, Allow),
		a(Topic, "orders", "refused", Read, Deny),
		a(Topic, "locked", "shut", Read, Allow), a(Topic, "locked", "*", Read, Deny),
		a(Topic, "open", "*", Read, Allow),
	})
	q := AccountRightsQuery{UsersRead: true, Users: []SCRAMUser{{Name: "idle", Mechanisms: []SCRAMMechanism{{Mechanism: "SCRAM-SHA-512"}}}}}
	all := x.AccountRights(q)
	for name, want := range map[string]AccountKind{"ops": KindAdmin, "former": KindOther, "etl": KindEverywhere, "app": KindWrite,
		"reader": KindRead, "grouper": KindGroup, "looker": KindOther, "refused": KindDenied, "shut": KindOther, "idle": KindNone} {
		if got := accountOf(t, all, name); got.Kind != want {
			t.Errorf("%s: %s, want %s (%+v)", name, got.Kind, want, got)
		}
	}
	if len(all) != 10 {
		t.Errorf("%d accounts: everyone is not one", len(all))
	}
	idle := accountOf(t, all, "idle")
	if idle.SuperUser != nil || !slices.Equal(idle.SCRAM, []string{"SCRAM-SHA-512"}) {
		t.Errorf("idle: %+v", idle)
	}
	// The grant of everyone on open is not one of reader.
	if r := accountOf(t, all, "reader"); !slices.Equal(r.Reads, []RowKey{{Literal, "orders"}}) || len(r.SCRAM) != 0 || r.SCRAM == nil {
		t.Errorf("reader: %+v", r)
	}
	q.UsersRead, q.Users = false, nil
	q.Settings = Settings{SuperUsersKnown: true, SuperUsers: []string{"User:root"}}
	all = x.AccountRights(q)
	if root := accountOf(t, all, "root"); root.Kind != KindAdmin || root.SCRAM != nil || !*root.SuperUser {
		t.Errorf("root: %+v", root)
	}
	q.Keep = func(c ACL) bool { return c.Operation == Write }
	if shown, _ := ShownAccounts(x.AccountRights(q), true); len(shown) != 1 || shown[0].ACLsKept != 1 || shown[0].ACLs != 2 {
		t.Errorf("kept: %+v", shown)
	}
}

func TestEverywhereLessTheDenials(t *testing.T) {
	x := NewIndex([]ACL{
		acl(Topic, Literal, "*", "User:etl", "*", Read, Allow),
		acl(Topic, Literal, "*", "User:etl", "*", Write, Allow),
		acl(Topic, Literal, "*", "User:*", "*", Write, Deny),
		acl(Topic, Prefixed, "secret.", "User:*", "*", Read, Deny),
	})
	q := AccountRightsQuery{TopicRightsQuery: TopicRightsQuery{Topology: true, Topics: []string{"a", "secret.x", "z"}}}
	e := accountOf(t, x.AccountRights(q), "etl").Everywhere
	if e == nil || e.Write != nil || e.Read == nil || *e.Read.Topics != 2 || e.Read.Except.Count != 1 || e.Read.Except.Sample[0] != "secret.x" {
		t.Fatalf("%+v", e)
	}
	// Nothing left of the topics: gone only when none can be hidden.
	q.Topics = []string{"secret.x"}
	if e := accountOf(t, x.AccountRights(q), "etl").Everywhere; e == nil || *e.Read.Topics != 0 {
		t.Errorf("hidden topics may remain: %+v", e)
	}
	q.AllTopics = true
	if a := accountOf(t, x.AccountRights(q), "etl"); a.Everywhere != nil || a.Kind != KindRead {
		t.Errorf("all seen: %+v", a)
	}
}

// Every account of drawn ACLs holds what the authorizer gives it once the grants of everyone are taken out.
func TestAccountRightsAgreeWithAuthorize(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	topics := []string{"other", "sales.a", "sales.ab", "sales.b", "t1"}
	// One name for each way the patterns can cover one, existing or not.
	names := append([]string{"\x00", "gone", "sales.\x00", "sales.a\x00", "t\x00"}, topics...)
	settings := Settings{SuperUsersKnown: true, SuperUsers: []string{"User:c"}}
	for round := range 3000 {
		acls := drawnACLs(r)
		var internal []string
		if round%2 == 1 {
			internal = []string{"t1"}
		}
		q := AccountRightsQuery{TopicRightsQuery: TopicRightsQuery{Settings: settings, Internal: internal}}
		if round%3 > 0 {
			q.Topology, q.Topics, q.AllTopics = true, topics, round%3 == 1
		}
		x := NewIndex(acls)
		own := NewIndex(slices.DeleteFunc(slices.Clone(acls), func(a ACL) bool {
			return a.Principal == WildcardPrincipal && a.Permission == Allow
		}))
		for _, got := range x.AccountRights(q) {
			p, super := got.Principal, got.Principal == "User:c"
			permitted := func(x *Index, op Operation, name string) bool {
				return slices.ContainsFunc(drawnHosts, func(h string) bool {
					return x.Authorize(p, h, Topic, name, op, settings).Result == Allowed
				})
			}
			somewhere := func(op Operation) bool {
				return slices.ContainsFunc(names, func(n string) bool { return permitted(own, op, n) })
			}
			gives := func(a ACL, op Operation) bool { return a.Principal == p && a.Permission == Allow && applies(a, op) }
			rowsOf := func(op Operation) []RowKey {
				out := []RowKey{}
				for k, row := range x.topicRows() {
					internalRow := k.Pattern == Literal && slices.Contains(internal, k.Name)
					covers := func(n string) bool {
						switch {
						case k.Pattern == Prefixed:
							return strings.HasPrefix(n, k.Name)
						case k.Name == Wildcard:
							return true
						}
						return n == k.Name
					}
					if !internalRow && slices.ContainsFunc(row, func(a ACL) bool { return gives(a, op) }) &&
						slices.ContainsFunc(names, func(n string) bool { return covers(n) && permitted(own, op, n) }) {
						out = append(out, k)
					}
				}
				slices.SortFunc(out, func(a, b RowKey) int { return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Pattern, b.Pattern)) })
				return out
			}
			for _, side := range []struct {
				op   Operation
				rows []RowKey
			}{{Write, got.allWrites}, {Read, got.allReads}} {
				if want := rowsOf(side.op); !slices.Equal(side.rows, want) {
					t.Fatalf("round %d: %s %s rows %v, authorizer %v\n%v", round, p, side.op, side.rows, want, acls)
				}
			}

			// The grant of * alone, with every denial: what it leaves some name.
			star := NewIndex(slices.DeleteFunc(slices.Clone(acls), func(a ACL) bool {
				return a.Permission == Allow && (a.Principal != p || a.Pattern != Literal || a.Name != Wildcard)
			}))
			var reaches [2]bool
			for i, op := range []Operation{Read, Write} {
				var reach *Reach
				if e := got.Everywhere; e != nil {
					reach = []*Reach{e.Read, e.Write}[i]
				}
				count := 0
				for _, n := range q.Topics {
					if permitted(own, op, n) {
						count++
					}
				}
				want := slices.ContainsFunc(acls, func(a ACL) bool {
					return a.Pattern == Literal && a.Name == Wildcard && gives(a, op)
				}) && permitted(star, op, "\x00") && !(q.Topology && q.AllTopics && count == 0)
				if want != (reach != nil) || (want && q.Topology && *reach.Topics != count) {
					t.Fatalf("round %d: %s %s everywhere %+v, authorizer %v on %d topics\n%v", round, p, op, reach, want, count, acls)
				}
				reaches[i] = want
			}

			held := slices.ContainsFunc(Supported(Topic), somewhere)
			kind := KindNone
			switch {
			case super:
				kind = KindAdmin
			case reaches[0] || reaches[1]:
				kind = KindEverywhere
			case len(rowsOf(Write)) > 0:
				kind = KindWrite
			case len(rowsOf(Read)) > 0:
				kind = KindRead
			case held:
				kind = KindOther
			case got.ACLs > 0:
				kind = KindDenied
			}
			if got.Kind != kind {
				t.Fatalf("round %d: %s is %s, authorizer %s\n%v", round, p, got.Kind, kind, acls)
			}

			all := slices.Contains(got.Other, All)
			for _, op := range Supported(Topic) {
				listed := slices.Contains(got.Other, op)
				switch {
				case all && !somewhere(op):
					t.Fatalf("round %d: %s holds all and is refused %s\n%v", round, p, op, acls)
				case listed && !somewhere(op):
					t.Fatalf("round %d: %s holds no %s\n%v", round, p, op, acls)
				case op == Delete && !super && !all && !listed && somewhere(op):
					t.Fatalf("round %d: %s holds %s, not listed: %v\n%v", round, p, op, got.Other, acls)
				}
			}
		}
	}
}
