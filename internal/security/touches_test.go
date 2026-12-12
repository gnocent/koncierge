package security

import "testing"

func TestTouches(t *testing.T) {
	const any = "*"
	names := Names{
		Topics: []string{"audit", "orders.eu", "orders.secret", "orders.us", "payments"},
		Groups: []string{"billing", "orders-app", "orders-batch"},
	}
	written := map[string]bool{"orders.eu": true, "orders.secret": true, "payments": true, "gone": true}
	active := map[string]bool{"orders-app": true}

	t.Run("prefix, wildcard and a denial of another pattern", func(t *testing.T) {
		x := NewIndex([]ACL{
			acl(Topic, Prefixed, "orders.", "User:alice", any, Write, Allow),
			acl(Topic, Literal, "payments", "User:alice", any, Write, Allow),
			acl(Topic, Literal, "orders.secret", "User:*", any, Write, Deny),
			acl(Group, Prefixed, "orders-", "User:alice", any, Read, Allow),
			acl(Group, Literal, "*", "User:*", any, Read, Allow),
		})
		got := x.TouchesOf("User:alice", names, written, active)
		// orders.eu, orders.us and payments; orders.secret is refused.
		if got.Topics != (Touched{Covered: 3, Used: 2}) {
			t.Errorf("topics: %+v", got.Topics)
		}
		// The wildcard of everyone reads all three groups.
		if got.Groups != (Touched{Covered: 3, Used: 1}) {
			t.Errorf("groups: %+v", got.Groups)
		}
	})

	t.Run("a write does not cover a read, a read does not cover a write", func(t *testing.T) {
		x := NewIndex([]ACL{
			acl(Topic, Literal, "*", "User:bob", any, Read, Allow),
			acl(Group, Literal, "*", "User:bob", any, Write, Allow),
		})
		if got := x.TouchesOf("User:bob", names, written, active); got != (Touches{}) {
			t.Errorf("nothing covered: %+v", got)
		}
	})

	t.Run("no object covered", func(t *testing.T) {
		x := NewIndex([]ACL{acl(Topic, Prefixed, "zzz", "User:alice", any, Write, Allow)})
		if got := x.TouchesOf("User:alice", names, written, active); got != (Touches{}) {
			t.Errorf("got %+v", got)
		}
		if got := x.TouchesOf("User:nobody", names, written, active); got != (Touches{}) {
			t.Errorf("unknown principal: %+v", got)
		}
	})

	t.Run("All covers, a denial of All removes", func(t *testing.T) {
		x := NewIndex([]ACL{
			acl(Topic, Literal, "*", "User:alice", any, All, Allow),
			acl(Topic, Prefixed, "orders.", "User:alice", any, All, Deny),
		})
		got := x.TouchesOf("User:alice", names, written, active)
		if got.Topics != (Touched{Covered: 2, Used: 1}) { // audit, payments
			t.Errorf("topics: %+v", got.Topics)
		}
	})
}
