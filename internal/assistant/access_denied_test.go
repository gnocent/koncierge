package assistant

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/security"
)

// What a principal may do, as the tool tells it: a denial of another pattern
// shows on a resource it refuses and on the prefix it cuts into.
func TestAccessTellsTheDenialsOfOtherPatterns(t *testing.T) {
	acl := func(p security.Pattern, name, principal string, op security.Operation, perm security.Permission) security.ACL {
		return security.ACL{ResourceType: security.Topic, Pattern: p, Name: name, Principal: principal, Host: "*", Operation: op, Permission: perm}
	}
	x := security.NewIndex([]security.ACL{
		acl(security.Literal, "orders.eu", "User:alice", security.Read, security.Allow),
		acl(security.Prefixed, "orders.", "User:*", security.Read, security.Deny),
		acl(security.Prefixed, "pay", "User:alice", security.Read, security.Allow),
		acl(security.Literal, "payments", "User:*", security.Read, security.Deny),
	})
	names := security.Names{Topics: []string{"orders.eu", "pay-in", "payments", "payroll"}}
	byName := map[string]patternView{}
	for _, p := range x.Principal("User:alice", names, security.Settings{}).Patterns {
		raw, err := json.Marshal(viewPattern(p))
		if err != nil {
			t.Fatal(err)
		}
		var v patternView
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatal(err)
		}
		byName[p.Name] = v
	}

	// The literal topic is refused by the prefix of everyone.
	eu := byName["orders.eu"]
	if !slices.Equal(eu.Deny, []string{"Read"}) || !slices.Equal(eu.Allow, []string{"Describe"}) {
		t.Errorf("orders.eu: allow %v, deny %v", eu.Allow, eu.Deny)
	}
	if len(eu.DeniedBy) != 1 || !strings.Contains(eu.DeniedBy[0], "deny Read on topic orders.* for User:*") || eu.DeniedMore != 0 {
		t.Errorf("orders.eu denied by %v (+%d)", eu.DeniedBy, eu.DeniedMore)
	}

	// The prefix still allows, with the denial that cuts into it, and still covers the
	// three topics: payments is refused Read, not Describe, which the allowed Read gives.
	pay := byName["pay"]
	if !slices.Equal(pay.Allow, []string{"Read", "Describe"}) || pay.Deny != nil {
		t.Errorf("pay: allow %v, deny %v", pay.Allow, pay.Deny)
	}
	if len(pay.DeniedBy) != 1 || !strings.Contains(pay.DeniedBy[0], "deny Read on topic payments for User:*") {
		t.Errorf("pay denied by %v", pay.DeniedBy)
	}
	if pay.Covers == nil || pay.Covers.Count != 3 || !slices.Equal(pay.Covers.Sample, []string{"pay-in", "payments", "payroll"}) {
		t.Errorf("pay covers %+v", pay.Covers)
	}
}
