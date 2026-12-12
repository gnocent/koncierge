package sim

import (
	"time"

	"koncierge/internal/security"
)

// The ACLs that change outside Koncierge (a tool of Kafka, another console) are followed by the
// collection, which reads them all and compares them with the reading before. The preset kafka4 makes
// such changes in its script, directly in the authorizer of the simulator and not by an action of
// Koncierge (no audit entry stands for them), so that the journal says them "outside Koncierge", as it
// would for a real cluster. They fall after the first three days, which the replay of 72 hours of the
// tests never reaches, and well after the first reading, which only sets the reference.

// Kafka4OutsideChange is a change of the ACLs that no action of Koncierge made, At being counted from
// the start of the cluster.
type Kafka4OutsideChange struct {
	At     time.Duration
	Add    []security.ACL
	Remove []security.ACL
}

var (
	// aclContractor lets an external account read the payments topic, from anywhere.
	aclContractor = security.ACL{ResourceType: security.Topic, Pattern: security.Literal, Name: "prod.paiements.ordres-v2",
		Principal: "User:presta-audit", Host: security.Wildcard, Operation: security.Read, Permission: security.Allow}
	// aclMigration lets a service write the orders topics, as a migration needs it.
	aclMigration = security.ACL{ResourceType: security.Topic, Pattern: security.Prefixed, Name: "prod.commandes.",
		Principal: "User:migration-v3", Host: security.Wildcard, Operation: security.Write, Permission: security.Allow}
)

// Kafka4OutsideChanges are the changes of the preset, in date order: an ACL added at 300 h, another at
// 310 h, the first removed at 330 h. They are 10 hours or more apart, so that a reading of the ACLs
// falls between two of them whatever the speed of a replay.
var Kafka4OutsideChanges = []Kafka4OutsideChange{
	{At: 300 * time.Hour, Add: []security.ACL{aclContractor}},
	{At: 310 * time.Hour, Add: []security.ACL{aclMigration}},
	{At: 330 * time.Hour, Remove: []security.ACL{aclContractor}},
}

// kafka4OutsideACLs gives the preset kafka4 the script steps of the changes made outside Koncierge.
func kafka4OutsideACLs(s *Spec) {
	for _, ch := range Kafka4OutsideChanges {
		s.Script = append(s.Script, Step{ch.At, func(c *Cluster) { c.ACLsOutside(ch.Add, ch.Remove) }})
	}
}

// ACLsOutside changes the ACLs of the authorizer as a tool of the brokers would, from outside
// Koncierge: nothing of Koncierge is told, the collection finds the change by reading. An ACL already
// there is not added twice. A cluster without an authorizer has none to change.
func (c *Cluster) ACLsOutside(add, remove []security.ACL) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.access == nil {
		return
	}
	for _, a := range remove {
		for i, held := range c.access.acls {
			if held == a {
				c.access.acls = append(c.access.acls[:i], c.access.acls[i+1:]...)
				break
			}
		}
	}
	for _, a := range add {
		found := false
		for _, held := range c.access.acls {
			found = found || held == a
		}
		if !found {
			c.access.acls = append(c.access.acls, a)
		}
	}
}
