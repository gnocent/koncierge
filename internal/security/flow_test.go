package security

import (
	"fmt"
	"testing"
)

func flowACL(p, op string, perm Permission, t ResourceType, pat Pattern, name string) ACL {
	return ACL{ResourceType: t, Pattern: pat, Name: name, Principal: p, Host: "*", Operation: Operation(op), Permission: perm}
}

func TestFlowGathersTheACLs(t *testing.T) {
	acls := []ACL{
		flowACL("User:a", "Read", Allow, Topic, Literal, "t1"),
		flowACL("User:a", "Read", Allow, Topic, Literal, "t2"),
		flowACL("User:a", "Read", Deny, Topic, Literal, "t2"),
		flowACL("User:b", "Write", Allow, Topic, Prefixed, "orders-"),
		flowACL("User:*", "Read", Allow, Group, Literal, "g"),
		flowACL("User:c", "Describe", Allow, Topic, Literal, Wildcard),
	}
	f := BuildFlow(acls)
	if f.Total != 6 || len(f.Principals) != 4 {
		t.Fatalf("total %d, principals %+v", f.Total, f.Principals)
	}
	if f.Principals[0].Name != "User:a" || f.Principals[0].Count != 3 || f.Principals[0].Denies != 1 {
		t.Errorf("first principal %+v", f.Principals[0])
	}
	byID := map[string]FlowNode{}
	for _, n := range f.Resources {
		byID[n.ID] = n
	}
	if n := byID["r:topic:named"]; n.Kind != FlowNamed || n.Names != 2 || n.Count != 3 {
		t.Errorf("named topics %+v", n)
	}
	if n := byID["r:topic:literal:*"]; n.Kind != FlowResource || n.Broad != 1 {
		t.Errorf("wildcard topic %+v", n)
	}
	if n := byID["r:group:named"]; n.Broad != 1 {
		t.Errorf("wide principal %+v", n)
	}
	var read FlowLink
	for _, l := range f.Links {
		if l.From == "p:User:a" && l.To == "o:Read" {
			read = l
		}
	}
	if read.Count != 3 || read.Denies != 1 {
		t.Errorf("link %+v", read)
	}
}

func TestFlowFoldsTheOtherPrincipals(t *testing.T) {
	var acls []ACL
	for i := 0; i < 12; i++ {
		for j := 0; j <= i; j++ {
			acls = append(acls, flowACL(fmt.Sprintf("User:p%02d", i), "Read", Allow, Topic, Literal, fmt.Sprintf("t%d", j)))
		}
	}
	f := BuildFlow(acls)
	if len(f.Principals) != FlowMaxPrincipals+1 {
		t.Fatalf("%d principals", len(f.Principals))
	}
	last := f.Principals[len(f.Principals)-1]
	if last.Kind != FlowOthers || last.Names != 4 || last.Count != 1+2+3+4 {
		t.Errorf("others %+v", last)
	}
	if f.Principals[0].Name != "User:p11" {
		t.Errorf("busiest %+v", f.Principals[0])
	}
	sum := 0
	for _, l := range f.Links {
		if l.To == "o:Read" {
			sum += l.Count
		}
	}
	if sum != f.Total {
		t.Errorf("links carry %d of %d", sum, f.Total)
	}
}

func TestFlowOfNothing(t *testing.T) {
	f := BuildFlow(nil)
	if f.Total != 0 || f.Principals == nil || f.Links == nil {
		t.Errorf("%+v", f)
	}
}
