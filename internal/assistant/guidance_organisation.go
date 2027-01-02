package assistant

import (
	"slices"
	"strings"
)

// The parameters of open_screen proper to the domain of organization (web/src/lib/tree/organisation.json): those that a
// single domain reads. The ones shared by several domains stay in guidance.go.
var paramsOrganisation = map[string]any{
	"note":       prop("integer", "The id of a note of the organization, for the screen note (its link, from the guide, ends with note=<id>)."),
	"about":      prop("string", "Screen notes: only the notes about this subject: general (about neither a cluster nor a team), team:<name> or cluster:<id>."),
	"kw":         prop("string", "Screen notes: only the notes with this keyword."),
	"type":       enum("List acls: the type of resource. Screen connect: only the sources, or only the sinks. Screen teams with by=object: topic or group.", typeValues()...),
	"permission": enum("List acls: allow or deny.", "allow", "deny"),
	"operation":  enum("List acls: the operation.", operationNames()...),
	"host_text":  prop("string", "List acls: the host of the ACL holds this text (10.1.2)."),
	"principal":  prop("string", "List acls: the principal holds this text (User:alice)."),
	"account":    prop("string", "List acls: the ACLs of this principal alone, to the letter."),
	"exact":      prop("string", "List acls: literal:<name> or prefixed:<name>, the ACLs of that resource alone (with type)."),
	"name":       prop("string", "List acls: the name of the resource holds this text."),
	"mechanism":  enum("List accounts: the SCRAM mechanism.", "SCRAM-SHA-256", "SCRAM-SHA-512"),
	"no_acl":     prop("boolean", "List accounts: only the accounts that no ACL names."),
	"open":       prop("string", "Lists acls, accounts, quotas: the object that opens in the column on the right: p:<principal> (the rights of a principal, p:User:alice), q:<entity> (a quota entity, as the quotas list names it, type=name joined by +), settings (the settings of the authorizer) or who (the rights of a principal to choose). List acls by team: team:<name> (team:- for the accounts of no team, team:* for User:*). Screen teams: team:<name>, t:<topic> or g:<group> (the team, the topic or the consumer group chosen)."),
	"entity":     enum("List quotas: the type of entity.", quotaTypes...),
	"origin":     prop("string", "List accounts: the block of the screen, "+strings.Join(accountOrigins, ", ")+" (the first, the SCRAM accounts, by default)."),
	"review":     enum("List accounts: only the accounts to review for this reason.", reviewReasons...),
}

// typeValues are the values of `type` on every screen: the types of resource of the acls, and source or sink for the connectors.
func typeValues() []string {
	out := resourceTypes()
	for _, v := range []string{"source", "sink"} {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}
