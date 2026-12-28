package security

import (
	"fmt"
	"slices"
	"testing"
)

func TestEveryoneRightsTakeTheDenialsOff(t *testing.T) {
	const any = "*"
	acls := []ACL{
		acl(Topic, Literal, "orders", WildcardPrincipal, any, Write, Allow),
		acl(Topic, Literal, "orders", WildcardPrincipal, any, Write, Deny),
	}
	// More ACLs than a page of the list holds.
	for i := range 600 {
		acls = append(acls, acl(Topic, Literal, fmt.Sprintf("a%03d", i), WildcardPrincipal, any, Read, Allow))
	}
	acls = append(acls, acl(Topic, Literal, "zz", WildcardPrincipal, any, Write, Allow))
	a := NewIndex(acls).EveryoneRights(AccountRightsQuery{})
	if a == nil {
		t.Fatal("no line for everyone")
	}
	if want := []RowKey{{Literal, "zz"}}; !slices.Equal(a.Writes, want) {
		t.Errorf("writes %v, want %v", a.Writes, want)
	}
	if !slices.Equal(a.Refused, []Operation{Write}) || a.ACLs != len(acls) {
		t.Errorf("refused %v over %d ACLs", a.Refused, a.ACLs)
	}
	if NewIndex([]ACL{acl(Topic, Literal, "orders", "User:app", any, Read, Allow)}).EveryoneRights(AccountRightsQuery{}) != nil {
		t.Error("a line for everyone with no ACL of User:*")
	}
}
