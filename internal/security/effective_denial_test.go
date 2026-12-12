package security

import (
	"fmt"
	"slices"
	"testing"
)

// A denial wins across patterns, as in Authorize: what a principal may do on a
// single resource is the verdict of the authorizer, and the denial is named.
func TestADenialOfAnotherPatternWins(t *testing.T) {
	const any = "*"
	x := NewIndex([]ACL{
		acl(Topic, Literal, "orders.eu", "User:alice", any, Read, Allow),
		acl(Topic, Prefixed, "orders.", "User:*", any, Read, Deny),
	})
	names := Names{Topics: []string{"orders.eu"}}
	if v := x.Authorize("User:alice", "h", Topic, "orders.eu", Read, Settings{}); v.Result != Denied {
		t.Fatalf("Authorize: %s", words(v))
	}
	got := x.Principal("User:alice", names, Settings{})
	if len(got.Patterns) != 2 {
		t.Fatalf("patterns: %+v", got.Patterns)
	}
	var literal PatternAccess
	for _, p := range got.Patterns {
		if p.Pattern == Literal {
			literal = p
		}
	}
	// Read is denied by the prefix of everyone; Describe, which Read implies, is not.
	if r := render(literal.Rights); r != "Read=deny Describe=allow" {
		t.Errorf("orders.eu: %s", r)
	}
	if len(literal.Rights[0].ACLs) != 1 || literal.Rights[0].ACLs[0].Pattern != Prefixed || literal.Rights[0].ACLs[0].Principal != WildcardPrincipal {
		t.Errorf("the denial that decides: %+v", literal.Rights[0].ACLs)
	}
	if literal.DeniedTotal != 1 || len(literal.DeniedBy) != 1 || literal.DeniedBy[0].Name != "orders." || literal.DeniedBy[0].Permission != Deny {
		t.Errorf("denied by: %+v (%d)", literal.DeniedBy, literal.DeniedTotal)
	}
	if literal.Covers == nil || literal.Covers.Count != 1 {
		t.Errorf("a single resource covers itself: %+v", literal.Covers)
	}
	// The same ACLs seen from the resource.
	for _, p := range x.Resource(Topic, "orders.eu", Settings{}).Principals {
		if p.Principal == "User:alice" && render(p.Rights) != "Read=deny Describe=allow" {
			t.Errorf("from the resource: %s", render(p.Rights))
		}
	}
}

// A prefix or a wildcard keeps what it allows, with the denials of the other
// patterns that cut into it. It no longer counts a topic where they refuse
// everything it allows there, those operations that it implies included: here
// Read and Describe, which the allowed Read gives. A topic where one remains is
// still counted, the denial being named all the same.
func TestAPrefixLosesWhatAnotherPatternDenies(t *testing.T) {
	const any = "*"
	names := Names{Topics: []string{"audit", "orders.eu", "orders.secret", "orders.secret.old", "orders.us", "orders.zz", "payments"}}
	all := []string{"orders.eu", "orders.secret", "orders.secret.old", "orders.us", "orders.zz"}
	for name, tc := range map[string]struct {
		denials []ACL
		count   int
		sample  []string
		denied  int
		first   string // the name of the first denial given
	}{
		"nothing denied": {nil, 5, all, 0, ""},
		// Read is refused, Describe is not: the topic is still covered.
		"a literal denial of Read":    {[]ACL{acl(Topic, Literal, "orders.secret", "User:*", any, Read, Deny)}, 5, all, 1, "orders.secret"},
		"a denial of Read by prefix":  {[]ACL{acl(Topic, Prefixed, "orders.secret", "User:alice", any, Read, Deny)}, 5, all, 1, "orders.secret"},
		"a wider denial of Read":      {[]ACL{acl(Topic, Prefixed, "ord", "User:*", any, Read, Deny)}, 5, all, 1, "ord"},
		"the wildcard denies Read":    {[]ACL{acl(Topic, Literal, "*", "User:*", any, Read, Deny)}, 5, all, 1, "*"},
		"Describe alone is refused":   {[]ACL{acl(Topic, Literal, "orders.us", "User:*", any, Describe, Deny)}, 5, all, 1, "orders.us"},
		"two denials of Read overlap": {[]ACL{acl(Topic, Prefixed, "orders.secret", "User:alice", any, Read, Deny), acl(Topic, Literal, "orders.secret.old", "User:*", any, Read, Deny)}, 5, all, 2, "orders.secret"},
		// All refuses Read and Describe: the topic goes.
		"All":              {[]ACL{acl(Topic, Literal, "orders.us", "User:*", any, All, Deny)}, 4, []string{"orders.eu", "orders.secret", "orders.secret.old", "orders.zz"}, 1, "orders.us"},
		"All by prefix":    {[]ACL{acl(Topic, Prefixed, "orders.secret", "User:alice", any, All, Deny)}, 3, []string{"orders.eu", "orders.us", "orders.zz"}, 1, "orders.secret"},
		"a wider All":      {[]ACL{acl(Topic, Prefixed, "ord", "User:*", any, All, Deny)}, 0, []string{}, 1, "ord"},
		"the wildcard All": {[]ACL{acl(Topic, Literal, "*", "User:*", any, All, Deny)}, 0, []string{}, 1, "*"},
		// Two denials reach orders.secret.old: it is taken away once.
		"two denials of All overlap": {[]ACL{
			acl(Topic, Prefixed, "orders.secret", "User:alice", any, All, Deny),
			acl(Topic, Literal, "orders.secret.old", "User:*", any, All, Deny),
		}, 3, []string{"orders.eu", "orders.us", "orders.zz"}, 2, "orders.secret"},
		// Read and Describe refused together, by two denials of the same name or by two that overlap in part.
		"Read and Describe": {[]ACL{
			acl(Topic, Literal, "orders.us", "User:*", any, Read, Deny),
			acl(Topic, Literal, "orders.us", "User:alice", any, Describe, Deny),
		}, 4, []string{"orders.eu", "orders.secret", "orders.secret.old", "orders.zz"}, 2, "orders.us"},
		"Read and Describe overlapping in part": {[]ACL{
			acl(Topic, Prefixed, "orders.s", "User:*", any, Read, Deny),
			acl(Topic, Literal, "orders.secret", "User:alice", any, Describe, Deny),
		}, 4, []string{"orders.eu", "orders.secret.old", "orders.us", "orders.zz"}, 2, "orders.s"},
		// Read refused on one topic and Describe on another: no topic loses both.
		"Read and Describe apart": {[]ACL{
			acl(Topic, Literal, "orders.us", "User:*", any, Read, Deny),
			acl(Topic, Literal, "orders.zz", "User:*", any, Describe, Deny),
		}, 5, all, 2, "orders.us"},
		"another operation": {[]ACL{acl(Topic, Literal, "orders.us", "User:*", any, Write, Deny)}, 5, all, 0, ""},
		"another prefix":    {[]ACL{acl(Topic, Prefixed, "payments", "User:*", any, All, Deny)}, 5, all, 0, ""},
		"another type":      {[]ACL{acl(Group, Literal, "orders.us", "User:*", any, All, Deny)}, 5, all, 0, ""},
		"somebody else":     {[]ACL{acl(Topic, Literal, "orders.us", "User:bob", any, All, Deny)}, 5, all, 0, ""},
		// A denial from one host takes the topic from that host only: it is named, and the count stays.
		"a denial from one host": {[]ACL{acl(Topic, Literal, "orders.us", "User:*", "10.0.0.1", All, Deny)}, 5, all, 1, "orders.us"},
	} {
		t.Run(name, func(t *testing.T) {
			x := NewIndex(append([]ACL{acl(Topic, Prefixed, "orders.", "User:alice", any, Read, Allow)}, tc.denials...))
			var row *PatternAccess
			got := x.Principal("User:alice", names, Settings{})
			for i, p := range got.Patterns {
				if p.Pattern == Prefixed && p.Name == "orders." {
					row = &got.Patterns[i]
				}
			}
			if row == nil {
				t.Fatalf("no row for orders.: %+v", got.Patterns)
			}
			// It still allows.
			if r := render(row.Rights); r != "Read=allow Describe=allow" {
				t.Errorf("rights: %s", r)
			}
			if row.Covers.Count != tc.count || !slices.Equal(row.Covers.Sample, tc.sample[:min(len(tc.sample), SampleSize)]) {
				t.Errorf("covers %d %v, want %d %v", row.Covers.Count, row.Covers.Sample, tc.count, tc.sample)
			}
			if row.DeniedTotal != tc.denied || len(row.DeniedBy) != tc.denied || (tc.denied > 0 && row.DeniedBy[0].Name != tc.first) {
				t.Errorf("denied by %+v (%d), want %d first %q", row.DeniedBy, row.DeniedTotal, tc.denied, tc.first)
			}
		})
	}

	// The wildcard of resources, allowed Describe alone, loses the topic that a
	// literal denies it Describe; allowed Read, it keeps the topic that a literal
	// denies it Read, Describe being allowed there. Both name the denial.
	for op, covered := range map[Operation]int{Describe: len(names.Topics) - 1, Read: len(names.Topics)} {
		x := NewIndex([]ACL{
			acl(Topic, Literal, "*", "User:alice", any, op, Allow),
			acl(Topic, Literal, "payments", "User:*", any, op, Deny),
		})
		for _, p := range x.Principal("User:alice", names, Settings{}).Patterns {
			if p.Name == "*" && (p.Covers.Count != covered || p.DeniedTotal != 1) {
				t.Errorf("wildcard allowed %s: %+v", op, p)
			}
		}
	}

	// Many denials: the first ones are given, all are counted.
	acls := []ACL{acl(Topic, Prefixed, "orders.", "User:alice", any, Read, Allow)}
	var many []string
	for i := 0; i < MaxDenials+5; i++ {
		n := fmt.Sprintf("orders.%02d", i)
		many = append(many, n)
		acls = append(acls, acl(Topic, Literal, n, "User:*", any, All, Deny))
	}
	many = append(many, "orders.ok")
	slices.Sort(many)
	for _, p := range NewIndex(acls).Principal("User:alice", Names{Topics: many}, Settings{}).Patterns {
		if p.Pattern == Prefixed && (p.DeniedTotal != MaxDenials+5 || len(p.DeniedBy) != MaxDenials || p.Covers.Count != 1 || p.Covers.Sample[0] != "orders.ok") {
			t.Errorf("many denials: total %d, given %d, covers %+v", p.DeniedTotal, len(p.DeniedBy), p.Covers)
		}
	}
}

// The case seen on screen: a prefix allows Read and Write from one host and
// Describe from all, and a literal ACL denies Read on one topic of it. Write and
// Describe still are allowed there, so the topic stays among those that the
// prefix covers, and the denial is named.
func TestADeniedReadLeavesTheTopicCovered(t *testing.T) {
	const any = "*"
	const prefix, denied = "catalog.audit.", "catalog.audit.eu.00022"
	x := NewIndex([]ACL{
		acl(Topic, Prefixed, prefix, "User:alice", "10.1.2.3", Read, Allow),
		acl(Topic, Prefixed, prefix, "User:alice", "10.1.2.3", Write, Allow),
		acl(Topic, Prefixed, prefix, "User:alice", any, Describe, Allow),
		acl(Topic, Literal, denied, "User:alice", any, Read, Deny),
	})
	topics := []string{"catalog.audit.eu.00021", denied, "catalog.audit.eu.00023", "catalog.orders"}
	var row *PatternAccess
	got := x.Principal("User:alice", Names{Topics: topics}, Settings{})
	for i, p := range got.Patterns {
		if p.Pattern == Prefixed && p.Name == prefix {
			row = &got.Patterns[i]
		}
	}
	if row == nil {
		t.Fatalf("no row for %s: %+v", prefix, got.Patterns)
	}
	if row.Covers.Count != 3 || !slices.Equal(row.Covers.Sample, topics[:3]) {
		t.Errorf("covers %d %v, want the three topics of the prefix", row.Covers.Count, row.Covers.Sample)
	}
	if row.DeniedTotal != 1 || len(row.DeniedBy) != 1 || row.DeniedBy[0].Name != denied || row.DeniedBy[0].Operation != Read || row.DeniedBy[0].Permission != Deny {
		t.Errorf("denied by %+v (%d)", row.DeniedBy, row.DeniedTotal)
	}
	// What the authorizer says of the topic: Read is refused, Write and Describe are not.
	for op, want := range map[Operation]Result{Read: Denied, Write: Allowed, Describe: Allowed} {
		if v := x.Authorize("User:alice", "10.1.2.3", Topic, denied, op, Settings{}); v.Result != want {
			t.Errorf("%s on %s: %s, want %s", op, denied, words(v), want)
		}
	}
}

// What a principal may do agrees with the authorizer, resource by resource,
// over ACLs that mix literal names, prefixes, the wildcard, hosts, denials and
// All, from the principal and from everyone: a pattern that names one resource
// gives the verdict of Authorize on it, and a prefix or a wildcard counts the
// topics of the cluster where at least one operation it allows still is allowed
// (all of them, when it allows none: it has nothing to lose).
func TestAPrincipalIsWhatAuthorizeSaysResourceByResource(t *testing.T) {
	pool := []struct {
		p Pattern
		n string
	}{
		{Literal, "a"}, {Literal, "a.b"}, {Literal, "a.b.c"}, {Literal, "b"}, {Literal, "*"},
		{Prefixed, "a"}, {Prefixed, "a."}, {Prefixed, "a.b."}, {Prefixed, "b"}, {Prefixed, "c"},
	}
	topics := []string{"a", "a.b", "a.b.c", "a.b.d", "a.c", "ab", "b", "b.x", "c1", "d"}
	principals := []string{"User:alice", "User:bob", WildcardPrincipal}
	ops := []Operation{Read, Write, Describe, All}
	for _, hosts := range [][]string{{"*"}, {"*", "10.0.0.1", "10.0.0.2"}} {
		seed := uint64(7)
		next := func(n int) int { // a small deterministic generator
			seed = seed*6364136223846793005 + 1442695040888963407
			return int(seed>>33) % n
		}
		checked, cut, lost := 0, 0, 0
		for round := 0; round < 60; round++ {
			var acls []ACL
			for i := 0; i < 8+next(10); i++ {
				pt := pool[next(len(pool))]
				perm := Allow
				if next(3) == 0 {
					perm = Deny
				}
				acls = append(acls, acl(Topic, pt.p, pt.n, principals[next(len(principals))], hosts[next(len(hosts))], ops[next(len(ops))], perm))
			}
			x := NewIndex(acls)
			for _, who := range append(slices.Clone(principals), "User:stranger") {
				for _, pa := range x.Principal(who, Names{Topics: topics}, Settings{}).Patterns {
					if pa.Pattern != Prefixed && pa.Name != Wildcard {
						for _, r := range pa.Rights {
							checked++
							// From a host that no ACL names, then from each host that an ACL names.
							at := map[string]Effect{"": r.Effect}
							for _, h := range r.Hosts {
								at[h.Host] = h.Effect
							}
							for host, want := range at {
								v := x.Authorize(who, host, Topic, pa.Name, r.Operation, Settings{})
								if (v.Result == Allowed) != (want == EffectAllow) {
									t.Fatalf("round %d, %s, %s %s from %q: the report says %s, Authorize %s\nACLs: %+v", round, who, r.Operation, pa.Name, host, want, words(v), acls)
								}
							}
						}
						continue
					}
					if len(hosts) > 1 {
						continue // a denial from one host takes nothing from the others
					}
					// The topics the pattern reaches where an operation it allows still is allowed.
					want := 0
					for _, name := range topics {
						if !overlaps(pa.Pattern, pa.Name, Literal, name) {
							continue
						}
						allows, remains := 0, false
						for _, r := range pa.Rights {
							if r.Effect == EffectAllow {
								allows++
								remains = remains || x.Authorize(who, "", Topic, name, r.Operation, Settings{}).Result == Allowed
							}
						}
						if allows == 0 || remains {
							want++
						} else {
							lost++
						}
					}
					if pa.Covers.Count != want {
						t.Fatalf("round %d, %s, %s %q covers %d, want %d\nACLs: %+v", round, who, pa.Pattern, pa.Name, pa.Covers.Count, want, acls)
					}
					if pa.DeniedTotal > 0 {
						cut++
					}
				}
			}
		}
		// An oracle that is never asked anything hard proves nothing.
		if checked < 500 || (len(hosts) == 1 && (cut < 20 || lost < 20)) {
			t.Errorf("hosts %v: %d single rights compared, %d prefixes cut into, %d topics lost", hosts, checked, cut, lost)
		}
	}
}
