package collector

import (
	"fmt"
	"testing"

	"koncierge/internal/security"
)

// An action of Koncierge that fails part of the way has written the ACLs that went through: its entry of the
// audit trail is `action.failed.acl.create` and lists what it meant to write, so that what of it appeared is by
// Koncierge, not outside. An ACL that the action meant and that did not appear is no event.
func TestACLsOfAnActionThatFailedPartOfTheWayAreByKoncierge(t *testing.T) {
	r := newACLRig(t, aclMember)
	r.read()
	r.src.set([]security.ACL{aclMember, aclRead}, nil) // aclWrite was meant, and did not go through
	r.auditACLs("alice", "action.failed.acl.create", aclRead, aclWrite)
	r.read()
	got := r.aclEvents()
	if len(got) != 1 {
		t.Fatalf("events: %+v", got)
	}
	if d := detailsOfACL(t, got[0]); d["by"] != "koncierge" || d["actor"] != "alice" || d["audit_id"] == nil {
		t.Errorf("the ACL of an action that failed part of the way: %v", d)
	}
	// The same for a deletion.
	r.src.set([]security.ACL{aclMember}, nil)
	r.auditACLs("bob", "action.failed.acl.delete", aclRead)
	r.read()
	if got := r.aclEvents(); len(got) != 2 || detailsOfACL(t, got[1])["by"] != "koncierge" || detailsOfACL(t, got[1])["actor"] != "bob" {
		t.Errorf("the deletion: %+v", got)
	}
}

// The audit trail is read back to the previous reading, whatever it holds: the alerts sent (one entry each) and the
// other actions of the cluster that came after the action of Koncierge do not push it out of what is read.
func TestTheAuditTrailIsReadBackToThePreviousReadingNotByANumberOfEntries(t *testing.T) {
	r := newACLRig(t, aclMember)
	r.read()
	r.src.set([]security.ACL{aclMember, aclRead}, nil)
	r.auditACLs("alice", "action.acl.create", aclRead)
	for i := 0; i < 2500; i++ { // 2.5 pages of the trail, of other kinds
		if err := r.st.Audit(r.ctx, "koncierge", "alert.sent", "demo/rule-"+fmt.Sprint(i), map[string]any{"n": i}); err != nil {
			t.Fatal(err)
		}
	}
	r.read()
	got := r.aclEvents()
	if len(got) != 1 || detailsOfACL(t, got[0])["by"] != "koncierge" {
		t.Fatalf("events: %+v", got)
	}
}
