package security

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// grants words a list of grants: Write, Describe@10.0.0.1.
func grants(gs []Grant) string {
	out := make([]string, len(gs))
	for i, g := range gs {
		out[i] = string(g.Operation)
		if g.Host != "" {
			out[i] += "@" + g.Host
		}
	}
	return strings.Join(out, ",")
}

// rowsOf words the rows of a preview: principal, resource, gains and losses.
func rowsOf(p Preview) []string {
	var out []string
	for _, r := range p.Rows {
		what := fmt.Sprintf("%s:%s", r.ResourceType, r.Name)
		if r.Count > 1 {
			what += fmt.Sprintf("(%d)", r.Count)
		} else if r.Count == 0 {
			what += "(to come)"
		}
		line := r.Principal + " " + what
		if len(r.Gains) > 0 {
			line += " +" + grants(r.Gains)
		}
		if len(r.Losses) > 0 {
			line += " -" + grants(r.Losses)
		}
		out = append(out, line)
	}
	return out
}

func TestTheProducerRecipeIsWhatKafkaACLsWrites(t *testing.T) {
	acls, code, detail := Recipe{Kind: Producer, Principal: "User:p", Topic: "orders"}.ACLs()
	if code != "" {
		t.Fatalf("%s %s", code, detail)
	}
	want := []ACL{
		acl(Topic, Literal, "orders", "User:p", "*", Write, Allow),
		acl(Topic, Literal, "orders", "User:p", "*", Describe, Allow),
		acl(Topic, Literal, "orders", "User:p", "*", Create, Allow),
	}
	if !slices.Equal(acls, want) {
		t.Errorf("producer: %+v", acls)
	}
	acls, code, _ = Recipe{Kind: Producer, Principal: "User:p", Host: "10.0.0.1", Topic: "sales.", TopicPattern: Prefixed, Idempotent: true, TransactionalID: "tx-", TransactionalIDPattern: Prefixed}.ACLs()
	if code != "" || len(acls) != 6 {
		t.Fatalf("producer with options: %s %+v", code, acls)
	}
	if acls[3] != acl(Cluster, Literal, ClusterName, "User:p", "10.0.0.1", IdempotentWrite, Allow) || acls[4] != acl(TransactionalID, Prefixed, "tx-", "User:p", "10.0.0.1", Write, Allow) {
		t.Errorf("options: %+v", acls[3:])
	}
	acls, code, _ = Recipe{Kind: Consumer, Principal: "User:c", Topic: "orders", Group: "billing", GroupPattern: Prefixed}.ACLs()
	want = []ACL{
		acl(Topic, Literal, "orders", "User:c", "*", Read, Allow),
		acl(Topic, Literal, "orders", "User:c", "*", Describe, Allow),
		acl(Group, Prefixed, "billing", "User:c", "*", Read, Allow),
	}
	if code != "" || !slices.Equal(acls, want) {
		t.Errorf("consumer: %s %+v", code, acls)
	}
	for _, bad := range []struct {
		r    Recipe
		code string
	}{
		{Recipe{Kind: "x", Principal: "User:p", Topic: "t"}, "recipe_kind"},
		{Recipe{Kind: Consumer, Principal: "User:c", Topic: "t"}, "recipe_group"},
		{Recipe{Kind: Producer, Principal: "alice", Topic: "t"}, "acl_principal"},
		{Recipe{Kind: Producer, Principal: "User:p"}, "acl_name"},
		{Recipe{Kind: Producer, Principal: "User:p", Topic: "t", Host: "a b"}, "acl_host"},
	} {
		if _, code, _ := bad.r.ACLs(); code != bad.code {
			t.Errorf("%+v: %q, want %q", bad.r, code, bad.code)
		}
	}
}

func TestAnACLWithAProblemSaysWhich(t *testing.T) {
	ok := acl(Topic, Literal, "orders", "User:p", "*", Read, Allow)
	if code, _ := ok.Problem(); code != "" {
		t.Fatalf("a good ACL: %s", code)
	}
	for want, mutate := range map[string]func(*ACL){
		"acl_type":         func(a *ACL) { a.ResourceType = "queue" },
		"acl_pattern":      func(a *ACL) { a.Pattern = "match" },
		"acl_name":         func(a *ACL) { a.Name = "" },
		"acl_cluster_name": func(a *ACL) { a.ResourceType, a.Name = Cluster, "other" },
		"acl_principal":    func(a *ACL) { a.Principal = "User:" },
		"acl_host":         func(a *ACL) { a.Host = "" },
		"acl_operation":    func(a *ACL) { a.ResourceType, a.Operation = Group, Write },
		"acl_permission":   func(a *ACL) { a.Permission = "maybe" },
	} {
		a := ok
		mutate(&a)
		if code, _ := a.Problem(); code != want {
			t.Errorf("%s: got %q", want, code)
		}
	}
	if a := (ACL{ResourceType: Topic, Pattern: Literal, Name: "a\nb", Principal: "User:p", Host: "*", Operation: Read, Permission: Allow}); func() string { c, _ := a.Problem(); return c }() != "acl_name" {
		t.Error("a control character in a name")
	}
}

func TestThePreviewSaysWhoGainsAndWhoLoses(t *testing.T) {
	closed := Settings{AllowEveryone: yes(false), SuperUsersKnown: true, SuperUsers: []string{"User:root"}}
	names := Names{Topics: []string{"orders", "sales.eu", "sales.us", "sales.us.audit", "tail"}, Groups: []string{"billing", "billing-eu"}}
	base := []ACL{
		acl(Topic, Literal, "orders", "User:alice", "*", Read, Allow),
		acl(Topic, Prefixed, "sales.", "User:bob", "*", Read, Allow),
		acl(Topic, Literal, "sales.us.audit", "User:bob", "*", Read, Deny),
	}
	before := NewIndex(base)
	preview := func(add []ACL, remove []ACL, also ...string) Preview {
		var left []ACL
		for _, a := range base {
			if !slices.Contains(remove, a) {
				left = append(left, a)
			}
		}
		after := NewIndex(append(left, add...))
		return Compute(before, after, slices.Concat(add, remove), names, closed, also...)
	}

	t.Run("a producer gains its three operations on a topic", func(t *testing.T) {
		acls, _, _ := Recipe{Kind: Producer, Principal: "User:p", Topic: "orders"}.ACLs()
		got := rowsOf(preview(acls, nil))
		if !slices.Equal(got, []string{"User:p topic:orders +Write,Create,Describe"}) {
			t.Errorf("%v", got)
		}
	})
	t.Run("an implied right is a gain too, and it is not counted twice", func(t *testing.T) {
		got := rowsOf(preview([]ACL{acl(Topic, Literal, "tail", "User:q", "*", Write, Allow)}, nil))
		if !slices.Equal(got, []string{"User:q topic:tail +Write,Describe"}) {
			t.Errorf("%v", got)
		}
	})
	t.Run("a prefix covers the topics that exist, those that fare the same way in one row", func(t *testing.T) {
		got := rowsOf(preview([]ACL{acl(Topic, Prefixed, "sales.", "User:carol", "*", Read, Allow)}, nil))
		if !slices.Equal(got, []string{"User:carol topic:sales.(3) +Read,Describe"}) {
			t.Errorf("%v", got)
		}
	})
	t.Run("a prefix that covers nothing yet is for names to come", func(t *testing.T) {
		got := rowsOf(preview([]ACL{acl(Topic, Prefixed, "ghost.", "User:carol", "*", Read, Allow)}, nil))
		if !slices.Equal(got, []string{"User:carol topic:ghost.(to come) +Read,Describe"}) {
			t.Errorf("%v", got)
		}
	})
	t.Run("a group that does not exist yet is named", func(t *testing.T) {
		got := rowsOf(preview([]ACL{acl(Group, Literal, "new-group", "User:c", "*", Read, Allow)}, nil))
		if !slices.Equal(got, []string{"User:c group:new-group +Read,Describe"}) {
			t.Errorf("%v", got)
		}
	})
	t.Run("removing the only ACL takes the rights away", func(t *testing.T) {
		got := rowsOf(preview(nil, []ACL{base[0]}))
		if !slices.Equal(got, []string{"User:alice topic:orders -Read,Describe"}) {
			t.Errorf("%v", got)
		}
	})
	t.Run("a denial takes a right away from the topic it names only", func(t *testing.T) {
		got := rowsOf(preview([]ACL{acl(Topic, Literal, "sales.eu", "User:bob", "*", Read, Deny)}, nil))
		if !slices.Equal(got, []string{"User:bob topic:sales.eu -Read"}) {
			t.Errorf("%v", got)
		}
	})
	t.Run("lifting a denial gives the right back", func(t *testing.T) {
		got := rowsOf(preview(nil, []ACL{base[2]}))
		if !slices.Equal(got, []string{"User:bob topic:sales.us.audit +Read"}) {
			t.Errorf("%v", got)
		}
	})
	t.Run("a right from one host is a gain from that host", func(t *testing.T) {
		got := rowsOf(preview([]ACL{acl(Topic, Literal, "tail", "User:q", "10.0.0.1", Read, Allow)}, nil))
		if !slices.Equal(got, []string{"User:q topic:tail +Read@10.0.0.1,Describe@10.0.0.1"}) {
			t.Errorf("%v", got)
		}
	})
	t.Run("a denial limited to one host is a loss from that host, not nobody losing", func(t *testing.T) {
		// alice has Read from every host on orders: a Deny from 10.0.0.1 takes it away from that host only.
		got := rowsOf(preview([]ACL{acl(Topic, Literal, "orders", "User:alice", "10.0.0.1", Read, Deny)}, nil))
		if !slices.Equal(got, []string{"User:alice topic:orders -Read@10.0.0.1"}) {
			t.Errorf("host denial: %v", got)
		}
		// Witness: the same denial from every host is a loss without a host.
		got = rowsOf(preview([]ACL{acl(Topic, Literal, "orders", "User:alice", "*", Read, Deny)}, nil))
		if !slices.Equal(got, []string{"User:alice topic:orders -Read"}) {
			t.Errorf("wildcard denial: %v", got)
		}
	})
	t.Run("everyone drags in the principals the ACLs of the resource name", func(t *testing.T) {
		got := rowsOf(preview([]ACL{acl(Topic, Literal, "orders", "User:*", "*", Write, Allow)}, nil))
		want := []string{"User:* topic:orders +Write,Describe", "User:alice topic:orders +Write"}
		if !slices.Equal(got, want) {
			t.Errorf("%v", got)
		}
	})
	t.Run("a super user is not changed", func(t *testing.T) {
		got := rowsOf(preview([]ACL{acl(Topic, Literal, "tail", "User:root", "*", Read, Allow)}, nil))
		if len(got) != 0 {
			t.Errorf("%v", got)
		}
	})
	t.Run("the principal asked for shows when it loses, and only then", func(t *testing.T) {
		deny := []ACL{acl(Topic, Literal, "orders", "User:*", "*", Read, Deny)}
		p := preview(deny, nil, "User:alice")
		lost := p.Lost("User:alice")
		if len(lost) != 1 || grants(lost[0].Losses) != "Read" {
			t.Errorf("%v", rowsOf(p))
		}
		if got := preview([]ACL{acl(Topic, Literal, "tail", "User:q", "*", Read, Allow)}, nil, "User:alice").Lost("User:alice"); len(got) != 0 {
			t.Errorf("another resource: %v", got)
		}
	})
}

func TestTheFirstACLOfAnOpenResourceClosesIt(t *testing.T) {
	names := Names{Topics: []string{"a", "b"}}
	open := Settings{AllowEveryone: yes(true)}
	before := NewIndex(nil)
	add := []ACL{acl(Topic, Literal, "a", "User:p", "*", Write, Allow)}
	p := Compute(before, NewIndex(add), add, names, open, "User:k")
	if p.Closes.Count != 1 || p.Closes.Sample[0] != "a" {
		t.Errorf("closes: %+v", p.Closes)
	}
	// While everyone was allowed, the one named gains nothing it did not have, and loses the rest;
	// Koncierge, not named, loses everything.
	got := rowsOf(p)
	if len(got) != 2 || !strings.HasPrefix(got[0], "User:k topic:a -") || !strings.HasPrefix(got[1], "User:p topic:a -") {
		t.Errorf("%v", got)
	}
	if strings.Contains(got[1], "+") {
		t.Errorf("gains where all was allowed: %v", got)
	}
	// With the fallback closed, nothing was open.
	if got := rowsOf(Compute(before, NewIndex(add), add, names, Settings{AllowEveryone: yes(false)})); !slices.Equal(got, []string{"User:p topic:a +Write,Describe"}) {
		t.Errorf("closed: %v", got)
	}
}

func TestThePreviewOfAPrefixOnALargeClusterIsFast(t *testing.T) {
	var topics []string
	var base []ACL
	for i := range 25000 {
		topics = append(topics, fmt.Sprintf("team%02d.topic-%05d", i%50, i))
		if i%3 == 0 {
			base = append(base, acl(Topic, Literal, topics[i], fmt.Sprintf("User:app-%d", i%200), "*", Read, Allow))
		}
	}
	slices.Sort(topics)
	add := []ACL{acl(Topic, Prefixed, "team", "User:*", "*", Read, Allow)}
	start := time.Now()
	before, after := NewIndex(base), NewIndex(append(slices.Clone(base), add...))
	p := Compute(before, after, add, Names{Topics: topics}, Settings{AllowEveryone: yes(false)})
	took := time.Since(start)
	// Everyone gains Read and Describe on every topic of the prefix: one row.
	if len(p.Rows) != 1 || p.Rows[0].Count != 25000 || took > 3*time.Second {
		t.Errorf("%d rows (%+v) in %v", p.Total, p.Rows, took)
	}
}

// A literal ACL and a prefix that reach the same single topic say one line, not two.
func TestPreviewSaysARowOnce(t *testing.T) {
	names := Names{Topics: []string{"audit.v1", "other"}}
	add := []ACL{
		acl(Topic, Literal, "audit.v1", "User:p", "*", Read, Allow),
		acl(Topic, Prefixed, "audit.", "User:p", "*", Read, Allow),
	}
	got := rowsOf(Compute(NewIndex(nil), NewIndex(add), add, names, Settings{}))
	if !slices.Equal(got, []string{"User:p topic:audit.v1 +Read,Describe"}) {
		t.Errorf("%v", got)
	}
}

// A change that concerns everyone names the accounts that the ACLs name, or says that it did not look at all of them.
func TestPreviewSaysWhenAccountsAreNotCompared(t *testing.T) {
	topics := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf("logs.%03d", i)
		}
		return out
	}
	deny := acl(Topic, Prefixed, "logs.", WildcardPrincipal, "*", Read, Deny)
	for _, c := range []struct {
		topics, accounts int
		unnamed          bool
	}{{50, 1, false}, {51, 1, true}, {1, 49, false}, {1, 60, true}} {
		var acls []ACL
		for i := range c.accounts {
			acls = append(acls, acl(Topic, Prefixed, "logs.", fmt.Sprintf("User:a%02d", i), "*", Read, Allow))
		}
		before, after := NewIndex(append([]ACL{deny}, acls...)), NewIndex(acls)
		pv := Compute(before, after, []ACL{deny}, Names{Topics: topics(c.topics)}, Settings{})
		if pv.Unnamed != c.unnamed {
			t.Errorf("%d topics, %d accounts: unnamed %v, %d rows", c.topics, c.accounts, pv.Unnamed, len(pv.Rows))
		}
	}
	one := acl(Topic, Prefixed, "logs.", "User:a", "*", Read, Deny)
	if pv := Compute(NewIndex([]ACL{one}), NewIndex(nil), []ACL{one}, Names{Topics: topics(60)}, Settings{}); pv.Unnamed {
		t.Error("a change for one account compares it, whatever the topics")
	}
}
