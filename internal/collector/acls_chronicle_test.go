package collector

import (
	"testing"

	"koncierge/internal/chronicle"
	"koncierge/internal/security"
	"koncierge/internal/store"
)

// The chronicle pairs an ACL event with an object by what the collection wrote (subject and details), not by what we suppose.
func TestTheEventsOfACLWrittenAreMatchedByTheChronicle(t *testing.T) {
	r := newACLRig(t, aclWrite)
	r.read()
	r.src.set([]security.ACL{aclWrite, aclRead, aclMember, aclAdmin}, nil)
	r.read()
	got := r.aclEvents()
	if len(got) != 3 {
		t.Fatalf("events: %+v", got)
	}
	topic := func(n string) chronicle.Object { return chronicle.Object{Kind: chronicle.KindTopic, Name: n} }
	group := func(n string) chronicle.Object { return chronicle.Object{Kind: chronicle.KindGroup, Name: n} }
	bySubject := map[string]store.Event{}
	for _, e := range got {
		if e.Type != store.EvACLAdded {
			t.Fatalf("type %s", e.Type)
		}
		bySubject[e.Subject] = e
	}
	tp, gp, cl := bySubject["prod.paiements.ordres-v2"], bySubject["billing"], bySubject["User:ops"]
	if tp.ID == 0 && tp.Type == "" || gp.Type == "" || cl.Type == "" {
		t.Fatalf("subjects: %+v", got)
	}
	if !chronicle.ACLAbout(topic("prod.paiements.ordres-v2"), tp.Details) || chronicle.ACLAbout(topic("prod.logistique.colis-v1"), tp.Details) {
		t.Errorf("the ACL of a topic is about this topic: %s", tp.Details)
	}
	if !chronicle.ACLAbout(group("billing"), gp.Details) || chronicle.ACLAbout(topic("billing"), gp.Details) {
		t.Errorf("the ACL of a group is about this group and not a topic of the same name: %s", gp.Details)
	}
	if chronicle.ACLAbout(topic("kafka-cluster"), cl.Details) || chronicle.ACLAbout(group("User:ops"), cl.Details) {
		t.Errorf("the ACL of the cluster is about no topic nor group: %s", cl.Details)
	}
}
