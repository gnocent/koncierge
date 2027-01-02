package security

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func acl(t ResourceType, p Pattern, name, principal, host string, op Operation, perm Permission) ACL {
	return ACL{ResourceType: t, Pattern: p, Name: name, Principal: principal, Host: host, Operation: op, Permission: perm}
}

func yes(b bool) *bool { return &b }

// A verdict is worded "allow", "deny", "unknown", with its reason after a colon.
func words(v Verdict) string { return string(v.Result) + ":" + string(v.Reason) }

func TestAuthorize(t *testing.T) {
	const any = "*"
	tp, gp := Topic, Group
	acls := []ACL{
		acl(tp, Literal, "orders", "User:alice", any, Read, Allow),
		acl(tp, Prefixed, "sales.", "User:bob", any, Write, Allow),
		acl(gp, Literal, "*", "User:viewer", any, Describe, Allow),
		acl(tp, Prefixed, "pub.", "User:*", any, Read, Allow),
		acl(tp, Literal, "from-ten", "User:carol", "10.0.0.1", Read, Allow),
		// A prefix allows, a literal inside it denies; a denial of everyone beats an allowance.
		acl(tp, Prefixed, "team.", "User:dave", any, Read, Allow),
		acl(tp, Literal, "team.secret", "User:dave", any, Read, Deny),
		acl(tp, Literal, "locked", "User:erin", any, Read, Allow),
		acl(tp, Literal, "locked", "User:*", any, Read, Deny),
		// Implications.
		acl(tp, Literal, "imp-read", "User:frank", any, Read, Allow),
		acl(tp, Literal, "imp-write", "User:frank", any, Write, Allow),
		acl(tp, Literal, "imp-delete", "User:frank", any, Delete, Allow),
		acl(tp, Literal, "imp-alter", "User:frank", any, Alter, Allow),
		acl(tp, Literal, "imp-altercfg", "User:frank", any, AlterConfigs, Allow),
		acl(tp, Literal, "imp-describe", "User:frank", any, Describe, Allow),
		acl(tp, Literal, "imp-create", "User:frank", any, Create, Allow),
		// A denial implies nothing; a denied Describe stays denied under an allowed Read.
		acl(tp, Literal, "deny-read", "User:gina", any, Read, Deny),
		acl(tp, Literal, "deny-read", "User:gina", any, Describe, Allow),
		acl(tp, Literal, "deny-describe", "User:gina", any, Describe, Deny),
		acl(tp, Literal, "deny-describe", "User:gina", any, Read, Allow),
		// All.
		acl(tp, Literal, "everything", "User:hank", any, All, Allow),
		acl(tp, Literal, "nothing", "User:hank", any, All, Deny),
		acl(tp, Literal, "nothing", "User:hank", any, Read, Allow),
		// Other types do not mix.
		acl(gp, Literal, "orders", "User:ivy", any, Read, Allow),
		acl(gp, Prefixed, "billing-", "User:ivy", any, Delete, Allow),
		acl(Cluster, Literal, ClusterName, "User:ivy", any, IdempotentWrite, Allow),
		acl(TransactionalID, Prefixed, "tx-", "User:ivy", any, Write, Allow),
		// Names that look alike.
		acl(tp, Literal, "alike", "User:alice2", any, Read, Allow),
	}
	x := NewIndex(acls)
	open := Settings{AllowEveryone: yes(true)}
	closed := Settings{AllowEveryone: yes(false)}
	unknown := Settings{}
	supers := Settings{SuperUsersKnown: true, SuperUsers: []string{"User:root"}, AllowEveryone: yes(false)}

	for _, tc := range []struct {
		name      string
		principal string
		host      string
		rt        ResourceType
		resource  string
		op        Operation
		settings  Settings
		want      string
	}{
		{"literal name", "User:alice", "h", tp, "orders", Read, closed, "allow:acl"},
		{"literal: another operation", "User:alice", "h", tp, "orders", Write, closed, "deny:unnamed"},
		{"literal: another name is not covered", "User:alice", "h", tp, "orders2", Read, closed, "deny:no_acl"},
		{"literal: a prefix of the name is not it", "User:alice", "h", tp, "order", Read, closed, "deny:no_acl"},
		{"literal: another principal", "User:bob", "h", tp, "orders", Read, closed, "deny:unnamed"},
		{"principal names that look alike", "User:alice", "h", tp, "alike", Read, closed, "deny:unnamed"},
		{"prefix: below it", "User:bob", "h", tp, "sales.eu.orders", Write, closed, "allow:acl"},
		{"prefix: the prefix itself", "User:bob", "h", tp, "sales.", Write, closed, "allow:acl"},
		{"prefix: not under it", "User:bob", "h", tp, "sales", Write, closed, "deny:no_acl"},
		{"prefix: another operation", "User:bob", "h", tp, "sales.eu", Read, closed, "deny:unnamed"},
		{"resource wildcard", "User:viewer", "h", gp, "anything-at-all", Describe, closed, "allow:acl"},
		{"resource wildcard: another operation", "User:viewer", "h", gp, "anything-at-all", Read, closed, "deny:unnamed"},
		{"resource wildcard asked by its name", "User:viewer", "h", gp, "*", Describe, closed, "allow:acl"},
		{"resource wildcard: not for another type", "User:viewer", "h", tp, "anything-at-all", Describe, closed, "deny:no_acl"},
		{"principal wildcard", "User:whoever", "h", tp, "pub.news", Read, closed, "allow:acl"},
		{"principal wildcard: a principal of another type", "Group:ops", "h", tp, "pub.news", Read, closed, "allow:acl"},
		{"principal wildcard: not outside its prefix", "User:whoever", "h", tp, "private", Read, closed, "deny:no_acl"},
		{"host named: from it", "User:carol", "10.0.0.1", tp, "from-ten", Read, closed, "allow:acl"},
		{"host named: from another", "User:carol", "10.0.0.2", tp, "from-ten", Read, closed, "deny:unnamed"},
		{"host wildcard", "User:alice", "203.0.113.9", tp, "orders", Read, closed, "allow:acl"},
		{"a denial beats the allowance of its prefix", "User:dave", "h", tp, "team.secret", Read, closed, "deny:acl"},
		{"the prefix allows the rest", "User:dave", "h", tp, "team.public", Read, closed, "allow:acl"},
		{"a denial of everyone beats a named allowance", "User:erin", "h", tp, "locked", Read, closed, "deny:acl"},
		{"implied: Read gives Describe", "User:frank", "h", tp, "imp-read", Describe, closed, "allow:acl"},
		{"implied: Write gives Describe", "User:frank", "h", tp, "imp-write", Describe, closed, "allow:acl"},
		{"implied: Delete gives Describe", "User:frank", "h", tp, "imp-delete", Describe, closed, "allow:acl"},
		{"implied: Alter gives Describe", "User:frank", "h", tp, "imp-alter", Describe, closed, "allow:acl"},
		{"implied: AlterConfigs gives DescribeConfigs", "User:frank", "h", tp, "imp-altercfg", DescribeConfigs, closed, "allow:acl"},
		{"implied: AlterConfigs does not give Describe", "User:frank", "h", tp, "imp-altercfg", Describe, closed, "deny:unnamed"},
		{"implied: Describe does not give Read", "User:frank", "h", tp, "imp-describe", Read, closed, "deny:unnamed"},
		{"implied: Create gives nothing else", "User:frank", "h", tp, "imp-create", Describe, closed, "deny:unnamed"},
		{"implied: Read does not give Write", "User:frank", "h", tp, "imp-read", Write, closed, "deny:unnamed"},
		{"a denied Read does not deny Describe", "User:gina", "h", tp, "deny-read", Describe, closed, "allow:acl"},
		{"a denied Read denies Read", "User:gina", "h", tp, "deny-read", Read, closed, "deny:acl"},
		{"a denied Describe beats the Describe an allowed Read gives", "User:gina", "h", tp, "deny-describe", Describe, closed, "deny:acl"},
		{"All allows any operation", "User:hank", "h", tp, "everything", Delete, closed, "allow:acl"},
		{"All allows Describe", "User:hank", "h", tp, "everything", Describe, closed, "allow:acl"},
		{"a denied All beats an allowed Read", "User:hank", "h", tp, "nothing", Read, closed, "deny:acl"},
		{"a denied All denies Describe", "User:hank", "h", tp, "nothing", Describe, closed, "deny:acl"},
		{"group is not topic", "User:ivy", "h", tp, "orders", Read, closed, "deny:unnamed"},
		{"group literal", "User:ivy", "h", gp, "orders", Read, closed, "allow:acl"},
		{"group prefix", "User:ivy", "h", gp, "billing-eu", Delete, closed, "allow:acl"},
		{"cluster", "User:ivy", "h", Cluster, ClusterName, IdempotentWrite, closed, "allow:acl"},
		{"transactional ID prefix", "User:ivy", "h", TransactionalID, "tx-42", Write, closed, "allow:acl"},
		{"no ACL on the resource, everyone allowed", "User:alice", "h", tp, "uncovered", Read, open, "allow:no_acl"},
		{"no ACL on the resource, nobody allowed", "User:alice", "h", tp, "uncovered", Read, closed, "deny:no_acl"},
		{"no ACL on the resource, not known", "User:alice", "h", tp, "uncovered", Read, unknown, "unknown:no_acl"},
		{"ACLs on the resource, even for others: refused, whatever the key says", "User:bob", "h", tp, "orders", Read, open, "deny:unnamed"},
		{"super user", "User:root", "h", tp, "locked", Read, supers, "allow:super_user"},
		{"super user beats a denial", "User:root", "h", tp, "uncovered", Delete, supers, "allow:super_user"},
		{"not a super user", "User:alice", "h", tp, "locked", Read, supers, "deny:acl"},
		{"super.users not known gives nothing", "User:root", "h", tp, "locked", Read, closed, "deny:acl"},
	} {
		got := words(x.Authorize(tc.principal, tc.host, tc.rt, tc.resource, tc.op, tc.settings))
		if got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
}

// render words rights: Read=allow, a host that differs in braces.
func render(rs []Right) string {
	var out []string
	for _, r := range rs {
		s := string(r.Operation) + "=" + string(r.Effect)
		if len(r.Hosts) > 0 {
			var hs []string
			for _, h := range r.Hosts {
				hs = append(hs, h.Host+":"+string(h.Effect))
			}
			s += "{" + strings.Join(hs, ",") + "}"
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

func TestWhoCanDoWhatOnAResource(t *testing.T) {
	const any = "*"
	x := NewIndex([]ACL{
		acl(Topic, Prefixed, "orders.", "User:alice", any, Read, Allow),
		acl(Topic, Prefixed, "orders.", "User:bob", any, Write, Allow),
		acl(Topic, Literal, "orders.eu", "User:bob", "10.0.0.1", Read, Allow),
		acl(Topic, Literal, "orders.eu", "User:carol", any, All, Allow),
		acl(Topic, Literal, "orders.eu", "User:carol", any, Delete, Deny),
		acl(Topic, Literal, "*", "User:*", any, Describe, Allow),
		acl(Topic, Literal, "orders.eu", "User:*", any, AlterConfigs, Deny),
		acl(Topic, Literal, "orders.us", "User:zed", any, Read, Allow),
		acl(Topic, Prefixed, "other.", "User:yan", any, Read, Allow),
		acl(Group, Literal, "orders.eu", "User:xia", any, Read, Allow),
	})
	got := x.Resource(Topic, "orders.eu", Settings{})
	if got.NoACL || got.ACLs != 7 {
		t.Errorf("%d ACLs cover it, no ACL = %v", got.ACLs, got.NoACL)
	}
	var lines []string
	for _, p := range got.Principals {
		lines = append(lines, p.Principal+": "+render(p.Rights))
	}
	want := []string{
		// Everyone: Describe allowed, AlterConfigs denied (which implies nothing on DescribeConfigs).
		"User:*: Describe=allow AlterConfigs=deny",
		// Alice: Read from her prefix, Describe from it and from everyone, AlterConfigs denied by everyone.
		"User:alice: Read=allow Describe=allow AlterConfigs=deny",
		// Bob: Write, and Read from one host only; Describe because of Write and of everyone.
		"User:bob: Read=none{10.0.0.1:allow} Write=allow Describe=allow AlterConfigs=deny",
		// Carol: All, but Delete denied and AlterConfigs denied by everyone.
		"User:carol: Read=allow Write=allow Create=allow Delete=deny Alter=allow Describe=allow DescribeConfigs=allow AlterConfigs=deny",
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Errorf("principals:\n%s\nwant:\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	for _, p := range got.Principals {
		if p.Principal != "User:alice" {
			continue
		}
		for _, r := range p.Rights {
			if r.Operation == AlterConfigs && (len(r.ACLs) != 1 || r.ACLs[0].Principal != "User:*" || r.ACLs[0].Permission != Deny) {
				t.Errorf("AlterConfigs of alice is decided by %+v", r.ACLs)
			}
		}
	}

	// The wildcard name covers every topic: no topic is without an ACL.
	if wild := x.Resource(Topic, "nobody.here", Settings{AllowEveryone: yes(true)}); wild.NoACL || wild.ACLs != 1 || len(wild.Principals) != 1 || wild.Principals[0].Principal != WildcardPrincipal {
		t.Errorf("covered only by the wildcard: %+v", wild)
	}
	if none := x.Resource(Group, "nothing", Settings{AllowEveryone: yes(true)}); !none.NoACL || none.Fallback != FallbackAllow || len(none.Principals) != 0 {
		t.Errorf("no ACL: %+v", none)
	}
	if none := x.Resource(Cluster, ClusterName, Settings{}); !none.NoACL || none.Fallback != FallbackUnknown {
		t.Errorf("cluster: %+v", none)
	}
}

func TestWhatAPrincipalCanDo(t *testing.T) {
	const any = "*"
	x := NewIndex([]ACL{
		acl(Topic, Prefixed, "orders.", "User:alice", any, Read, Allow),
		acl(Topic, Literal, "orders.secret", "User:alice", any, Read, Deny),
		acl(Topic, Literal, "payments", "User:alice", any, Write, Allow),
		acl(Topic, Literal, "gone", "User:alice", any, Write, Allow),
		acl(Group, Prefixed, "billing-", "User:alice", any, Read, Allow),
		acl(Cluster, Literal, ClusterName, "User:alice", any, IdempotentWrite, Allow),
		acl(Topic, Literal, "*", "User:*", any, Describe, Allow),
		acl(Topic, Prefixed, "pub.", "User:*", any, Read, Allow),
		acl(Topic, Literal, "payments", "User:bob", any, Read, Allow),
	})
	names := Names{
		Topics: []string{"audit", "orders.eu", "orders.secret", "orders.us", "orders.zz", "payments", "pub.a", "pub.b"},
		Groups: []string{"billing-a", "billing-b", "other"},
	}
	got := x.Principal("User:alice", names, Settings{SuperUsersKnown: true, SuperUsers: []string{"User:root"}})
	if got.SuperUser == nil || *got.SuperUser {
		t.Errorf("super user: %v", got.SuperUser)
	}
	var rows []string
	covers := map[string]int{}
	for _, p := range got.Patterns {
		key := fmt.Sprintf("%s %s %q", p.ResourceType, p.Pattern, p.Name)
		rows = append(rows, key+": "+render(p.Rights))
		if p.Covers != nil {
			covers[key] = p.Covers.Count
		}
	}
	want := []string{
		`topic literal "*": Describe=allow`,
		`topic prefixed "orders.": Read=allow Describe=allow`,
		`topic prefixed "pub.": Read=allow Describe=allow`,
		`topic literal "gone": Write=allow Describe=allow`,
		`topic literal "orders.secret": Read=deny`,
		`topic literal "payments": Write=allow Describe=allow`,
		`group prefixed "billing-": Read=allow Describe=allow`,
		`cluster literal "kafka-cluster": IdempotentWrite=allow`,
	}
	if !slices.Equal(slices.Sorted(slices.Values(rows)), slices.Sorted(slices.Values(want))) {
		t.Errorf("patterns:\n%s\nwant:\n%s", strings.Join(rows, "\n"), strings.Join(want, "\n"))
	}
	// Four topics start with orders. and the prefix covers the four: orders.secret
	// is denied Read, a denial wins, but Describe, which the allowed Read implies,
	// stays allowed there, and the denial is named in DeniedBy (see
	// TestADenialOfAnotherPatternWins). A denial takes a topic from a prefix only
	// when it refuses everything the prefix allows there.
	for key, n := range map[string]int{
		`topic literal "*"`:             8, // the wildcard covers every topic
		`topic prefixed "orders."`:      4,
		`topic prefixed "pub."`:         2,
		`topic literal "gone"`:          0, // an ACL on a topic that does not exist
		`topic literal "orders.secret"`: 1,
		`group prefixed "billing-"`:     2,
	} {
		if covers[key] != n {
			t.Errorf("%s covers %d, want %d", key, covers[key], n)
		}
	}
	for _, p := range got.Patterns {
		if p.ResourceType == Topic && p.Pattern == Prefixed && p.Name == "orders." && (len(p.Covers.Sample) != 4 || p.Covers.Sample[0] != "orders.eu" || p.Covers.Sample[1] != "orders.secret") {
			t.Errorf("sample %v", p.Covers.Sample)
		}
		if p.ResourceType == Cluster && p.Covers != nil {
			t.Errorf("a cluster covers no list")
		}
	}
	// Everyone alone.
	all := x.Principal(WildcardPrincipal, names, Settings{})
	if all.SuperUser != nil || len(all.Patterns) != 2 {
		t.Errorf("User:*: %+v", all)
	}
	// Nothing for a stranger but what everyone has.
	stranger := x.Principal("User:stranger", names, Settings{})
	if len(stranger.Patterns) != 2 {
		t.Errorf("stranger: %+v", stranger.Patterns)
	}
}

func TestSelect(t *testing.T) {
	const any = "*"
	x := NewIndex([]ACL{
		acl(Topic, Prefixed, "orders.", "User:alice", any, Read, Allow),
		acl(Topic, Literal, "orders.eu", "User:bob", any, Write, Deny),
		acl(Topic, Literal, "*", "User:viewer", any, Describe, Allow),
		acl(Group, Literal, "orders.eu", "User:alice", any, Read, Allow),
		acl(Cluster, Literal, ClusterName, "User:Alice", any, Describe, Allow),
	})
	count := func(f Filter) int { return len(x.Select(f)) }
	for name, tc := range map[string]struct {
		f    Filter
		want int
	}{
		"all":                          {Filter{}, 5},
		"principal text, case aside":   {Filter{Principal: "alice"}, 3},
		"a type":                       {Filter{Types: []ResourceType{Group}}, 1},
		"two types":                    {Filter{Types: []ResourceType{Group, Cluster}}, 2},
		"name text":                    {Filter{Name: "ORDERS"}, 3},
		"covering a topic":             {Filter{Name: "orders.eu", Covering: true, Types: []ResourceType{Topic}}, 3},
		"covering, any type":           {Filter{Name: "orders.eu", Covering: true}, 4},
		"covering, with a principal":   {Filter{Name: "orders.eu", Covering: true, Principal: "alice"}, 2},
		"an operation":                 {Filter{Operations: []Operation{Read}}, 2},
		"a permission":                 {Filter{Permission: Deny}, 1},
		"permission and type":          {Filter{Permission: Allow, Types: []ResourceType{Topic}}, 2},
		"covering something unmatched": {Filter{Name: "zzz", Covering: true, Types: []ResourceType{Group}}, 0},
	} {
		if got := count(tc.f); got != tc.want {
			t.Errorf("%s: %d, want %d", name, got, tc.want)
		}
	}
	// An exact resource keeps that name and that pattern alone, to the letter.
	for f, want := range map[*RowKey]int{{Literal, "orders.eu"}: 2, {Prefixed, "orders."}: 1, {Literal, "orders."}: 0, {Literal, "Orders.eu"}: 0} {
		if n := count(Filter{Exact: f}); n != want {
			t.Errorf("exact %v: %d, want %d", *f, n, want)
		}
	}
	if n := count(Filter{Exact: &RowKey{Literal, "orders.eu"}, Types: []ResourceType{Topic}}); n != 1 {
		t.Errorf("exact topic: %d", n)
	}
	// The list is in the order of the index: by type, then by name.
	first := x.ACL(x.Select(Filter{})[0])
	if first.ResourceType != Topic || first.Name != "*" {
		t.Errorf("first: %+v", first)
	}
}

func TestParseResource(t *testing.T) {
	for in, want := range map[string]string{
		"topic:orders":       "topic/orders",
		"group:a:b":          "group/a:b",
		"cluster":            "cluster/kafka-cluster",
		"transactional_id:x": "transactional_id/x",
	} {
		rt, name, err := ParseResource(in)
		if err != nil || string(rt)+"/"+name != want {
			t.Errorf("%s: %s/%s, %v", in, rt, name, err)
		}
	}
	for _, in := range []string{"", "topic", "topic:", "queue:q", ":x"} {
		if _, _, err := ParseResource(in); err == nil {
			t.Errorf("%q is accepted", in)
		}
	}
}

// Tens of thousands of ACLs and 25,000 topics answer the questions at once:
// the index looks names up, it never crosses the ACLs with the topics.
func TestAScaleOfTensOfThousandsOfACLs(t *testing.T) {
	var acls []ACL
	var topics []string
	for i := 0; i < 25_000; i++ {
		name := fmt.Sprintf("dom%02d.ent%d.eu.%05d", i%40, (i/40)%5, i)
		topics = append(topics, name)
		acls = append(acls, acl(Topic, Literal, name, fmt.Sprintf("User:app-%d", i%500), "*", Read, Allow))
		if i%2 == 0 {
			acls = append(acls, acl(Topic, Literal, name, fmt.Sprintf("User:app-%d", i%500), "*", Describe, Allow))
		}
	}
	for d := 0; d < 40; d++ {
		for e := 0; e < 5; e++ {
			acls = append(acls, acl(Topic, Prefixed, fmt.Sprintf("dom%02d.ent%d.", d, e), fmt.Sprintf("User:svc-%d", d), "*", Write, Allow))
		}
	}
	acls = append(acls, acl(Topic, Literal, "*", "User:*", "*", Describe, Allow))
	for i := 0; len(acls) < 60_000; i++ {
		acls = append(acls, acl(Group, Literal, fmt.Sprintf("g%05d", i), fmt.Sprintf("User:app-%d", i%500), "*", Read, Allow))
	}
	slices.Sort(topics)
	start := time.Now()
	x := NewIndex(acls)
	built := time.Since(start)
	start = time.Now()
	res := x.Resource(Topic, topics[12345], Settings{})
	byResource := time.Since(start)
	start = time.Now()
	pr := x.Principal("User:svc-7", Names{Topics: topics}, Settings{})
	byPrincipal := time.Since(start)
	start = time.Now()
	hits := x.Select(Filter{Principal: "app-42", Types: []ResourceType{Topic}, Operations: []Operation{Read}})
	listed := time.Since(start)
	if len(res.Principals) < 3 || len(pr.Patterns) != 5+1 || len(hits) == 0 {
		t.Errorf("answers: %d principals, %d patterns, %d listed", len(res.Principals), len(pr.Patterns), len(hits))
	}
	for _, p := range pr.Patterns {
		if p.Covers != nil && p.Name != Wildcard && p.Covers.Count != 125 {
			t.Errorf("%s covers %d", p.Name, p.Covers.Count)
		}
	}
	t.Logf("%d ACLs: index %s, resource %s, principal %s, filtered list %s", x.Len(), built, byResource, byPrincipal, listed)
	if total := built + byResource + byPrincipal + listed; total > 3*time.Second {
		t.Errorf("%s for all of it", total)
	}
}

func TestACLsOfExactlyOneAccount(t *testing.T) {
	x := NewIndex([]ACL{
		acl(Topic, Literal, "orders", "User:app-1", "*", Read, Allow),
		acl(Topic, Literal, "payments", "User:app-10", "*", Read, Allow),
		acl(Topic, Literal, "app-1.events", "User:*", "*", Write, Allow),
	})
	for _, c := range []struct {
		f    Filter
		want int
	}{
		{Filter{Principal: "app-1"}, 2},
		{Filter{Account: "User:app-1"}, 1},
		{Filter{Account: "app-1"}, 0},
		{Filter{Account: "User:app-1", Text: "payments"}, 0},
		{Filter{Text: "APP-1"}, 3},
		{Filter{Text: "payments"}, 1},
		{Filter{Everyone: true}, 1},
		{Filter{Everyone: true, Text: "orders"}, 0},
		{Filter{Text: "orders", Name: "orders", Covering: true}, 1},
	} {
		if got := len(x.Select(c.f)); got != c.want {
			t.Errorf("%+v: %d ACLs, expected %d", c.f, got, c.want)
		}
		if !c.f.Choosy() {
			t.Errorf("%+v leaves nothing out", c.f)
		}
	}
}

func TestAResourceMarksASuperUser(t *testing.T) {
	x := NewIndex([]ACL{
		acl(Topic, Literal, "orders", "User:root", "*", Read, Deny),
		acl(Topic, Literal, "orders", "User:app", "*", Read, Allow),
	})
	got := x.Resource(Topic, "orders", Settings{SuperUsersKnown: true, SuperUsers: []string{"User:root"}})
	for _, p := range got.Principals {
		if p.Super != (p.Principal == "User:root") {
			t.Errorf("%s: super = %v", p.Principal, p.Super)
		}
	}
	for _, p := range x.Resource(Topic, "orders", Settings{}).Principals {
		if p.Super {
			t.Errorf("%s is marked while super.users is not read", p.Principal)
		}
	}
}

func TestFilterByHost(t *testing.T) {
	x := NewIndex([]ACL{
		acl(Topic, Literal, "a", "User:x", "*", Read, Allow),
		acl(Topic, Literal, "b", "User:x", "10.1.2.3", Read, Allow),
		acl(Topic, Literal, "c", "User:x", "10.1.2.30", Read, Allow),
		acl(Topic, Literal, "d", "User:x", "Batch-01", Read, Allow),
	})
	for _, c := range []struct {
		f    Filter
		want int
	}{
		{Filter{Host: "10.1.2.3"}, 1},
		{Filter{Host: "*"}, 1},
		{Filter{Host: "batch"}, 0},
		{Filter{HostText: "10.1.2.3"}, 2},
		{Filter{HostText: "BATCH"}, 1},
		{Filter{Host: "10.1.2.3", HostText: "10.1.2.30"}, 0},
	} {
		if got := len(x.Select(c.f)); got != c.want || !c.f.Choosy() {
			t.Errorf("%+v: %d ACLs, expected %d", c.f, got, c.want)
		}
	}
}

func TestHostCountsMostFrequentFirst(t *testing.T) {
	var acls []ACL
	add := func(h string, n int) {
		for i := 0; i < n; i++ {
			acls = append(acls, acl(Topic, Literal, fmt.Sprint(h, i), "User:x", h, Read, Allow))
		}
	}
	add("*", 3)
	add("m-b", 2)
	add("m-a", 2)
	for i := 0; i < 8; i++ {
		add(fmt.Sprintf("n-%d", i), 1+(i%2)*2)
	}
	x := NewIndex(acls)
	hosts, total := x.HostCounts("")
	if total != 10 || len(hosts) != 9 || hosts[0] != (HostCount{"*", 3}) {
		t.Fatalf("%d machines, %v", total, hosts)
	}
	if hosts[1].Count != 3 || hosts[4].Count != 3 || hosts[5] != (HostCount{"m-a", 2}) || hosts[6] != (HostCount{"m-b", 2}) {
		t.Errorf("order: %v", hosts)
	}
	// A machine asked for that is not among them is added.
	hosts, _ = x.HostCounts("n-6")
	if len(hosts) != 10 || hosts[9] != (HostCount{"n-6", 1}) {
		t.Errorf("asked: %v", hosts)
	}
	if h, _ := x.HostCounts("nowhere"); len(h) != 9 {
		t.Errorf("unknown asked: %v", h)
	}
}
