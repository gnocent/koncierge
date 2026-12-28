package cleanup

import (
	"slices"
	"testing"
	"time"

	"koncierge/internal/security"
)

// Only an ACL that allows something on topics that are all gone is proposed, once the latest of them is gone for the
// whole delay.
func TestOrphanACLs(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	ago := func(days int) time.Time { return now.Add(-time.Duration(days) * day) }
	acl := func(rt security.ResourceType, p security.Pattern, name string, perm security.Permission) security.ACL {
		return security.ACL{ResourceType: rt, Pattern: p, Name: name, Principal: "User:etl", Host: "*", Operation: security.Read, Permission: perm}
	}
	topic := func(p security.Pattern, name string) security.ACL {
		return acl(security.Topic, p, name, security.Allow)
	}
	deleted := map[string]time.Time{"gone": ago(40), "fresh": ago(3), "old.a": ago(90), "old.b": ago(40), "mix.a": ago(90), "mix.b": ago(2), "back": ago(90), "live.gone": ago(90)}
	acls := []security.ACL{
		topic(security.Literal, "gone"),
		topic(security.Literal, "fresh"),
		topic(security.Prefixed, "old."),
		topic(security.Prefixed, "mix."),
		topic(security.Literal, "back"),     // created again
		topic(security.Prefixed, "live."),   // still covers a topic
		topic(security.Literal, "not.yet"),  // set before its topic
		topic(security.Literal, "*"),        // every topic
		topic(security.Prefixed, "go.away"), // covers no deleted topic
		acl(security.Topic, security.Literal, "gone", security.Deny),
		acl(security.Group, security.Literal, "gone", security.Allow),
		acl(security.TransactionalID, security.Literal, "gone", security.Allow),
		acl(security.Cluster, security.Literal, "gone", security.Allow),
	}
	topics := []string{"back", "live.orders", "orders"}

	got := OrphanACLs(acls, topics, deleted, now, 30*day)
	var names []string
	for _, o := range got {
		names = append(names, o.ACL.Name+" "+o.Used.State+" "+o.Topic)
	}
	want := []string{"fresh held fresh", "gone passed gone", "mix. held mix.b", "old. passed old.b"}
	if !slices.Equal(names, want) {
		t.Fatalf("orphans: %q, want %q", names, want)
	}
	if g := got[0].Used; g.Code != CodeDeleted || g.Name != "fresh" || g.At != ago(3).UnixMilli() {
		t.Errorf("the gate of a topic deleted a moment ago: %+v", g)
	}
	// Another order of the collector gives the same answer.
	slices.Reverse(acls)
	if again := OrphanACLs(acls, topics, deleted, now, 30*day); !slices.Equal(again, got) {
		t.Errorf("the order of the ACLs changes the answer: %+v", again)
	}
}
