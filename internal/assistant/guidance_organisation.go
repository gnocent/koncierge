package assistant

import "slices"

// The parameters of open_screen proper to the domain of organization (web/src/lib/tree/organisation.json): those that a
// single domain reads. The ones shared by several domains stay in guidance.go.
var paramsOrganisation = map[string]any{
	"note":       prop("integer", "The id of a note of the organization, for the screen note (its link, from the guide, ends with note=<id>)."),
	"about":      prop("string", "Screen notes: only the notes about this subject: general (about neither a cluster nor a team), team:<name> or cluster:<id>."),
	"kw":         prop("string", "Screen notes: only the notes with this keyword."),
	"type":       enum("List acls: the type of resource. Screen connect: only the sources, or only the sinks. Screen teams with as=objects: topic, group or principal.", typeValues()...),
	"permission": enum("List acls: allow or deny.", "allow", "deny"),
	"operation":  enum("List acls: the operation.", operationNames()...),
	"principal":  prop("string", "List acls: the principal holds this text (User:alice)."),
	"name":       prop("string", "List acls: the name of the resource holds this text."),
	"mechanism":  enum("List accounts: the SCRAM mechanism.", "SCRAM-SHA-256", "SCRAM-SHA-512"),
	"no_acl":     prop("boolean", "List accounts: only the accounts that no ACL names."),
	"open":       prop("string", "Lists acls, accounts, quotas: the object that opens in the column on the right: p:<principal> (the rights of a principal, p:User:alice), q:<entity> (a quota entity, as the quotas list names it, type=name joined by +), settings (the settings of the authorizer) or who (the rights of a principal to choose). Screen teams: team:<name> (the sheet of a team), t:<topic> or g:<group> (the sheet of a topic or a consumer group of the flow)."),
	"entity":     enum("List quotas: the type of entity.", quotaTypes...),
}

// typeValues are the values of `type` on every screen: the types of resource of the acls, and source or sink for the connectors.
func typeValues() []string {
	out := resourceTypes()
	for _, v := range []string{"source", "sink", "principal"} {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}
