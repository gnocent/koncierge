package assistant

import "koncierge/internal/security"

// What the route of the accounts says of the names of the certificates (internal/clusters/security_names.go), as the assistant
// tells it: the codes that the screen draws from become sentences.

// accountsSummary is the summary of the accounts of an origin, with the names that no listener gives, the ACLs that name them and
// the count of such names in the other origins.
type accountsSummary struct {
	security.UsersSummary
	Never          int `json:"never,omitempty"`
	NeverACLs      int `json:"never_acls,omitempty"`
	NeverElsewhere int `json:"never_elsewhere,omitempty"`
	// NeverKnown is told when false: no count then does not say that every name is given.
	NeverKnown *bool `json:"never_known,omitempty"`
}

// listenerGives is what a listener does with the name of an account: gives says whether it can give that name (yes, no:
// proven; unproven, unknown), and name is the name it gives instead; rule is the position of the rule that gave it, absent
// when the name comes whole.
type listenerGives struct {
	Listener string `json:"listener"`
	Gives    string `json:"gives"`
	Rule     int    `json:"rule,omitempty"`
	Name     string `json:"name,omitempty"`
}

// listenerTold is a listener of the brokers.
type listenerTold struct {
	Name    string `json:"name"`
	Auth    string `json:"auth"`
	Inter   bool   `json:"inter,omitempty"`
	State   string `json:"state"`
	Why     string `json:"why,omitempty"`
	Rules   string `json:"rules,omitempty"`
	Differs bool   `json:"differs,omitempty"`
}

// neverTexts say why no listener gives a name.
var neverTexts = map[string]string{
	"spaces":         "Kafka writes the name of a certificate without a space after the commas: no listener gives this name as it is written.",
	"case":           "Kafka writes the attributes of a certificate as CN, OU, O in capitals: this name differs by letter case, no listener gives it.",
	"written":        "Kafka writes the name of that certificate another way (an attribute by its name or its number): no listener gives this name as it is written.",
	"short":          "Neither a SCRAM account nor a name that a rule of a listener can give.",
	"rule":           "The rules of the listeners give the certificate of that name another name.",
	"no_certificate": "No listener asks for a certificate: no client is given a name by its certificate.",
	"refused":        "The listeners that ask for a certificate give that certificate no name at all (their rules cover none and have no DEFAULT): Kafka refuses its connection, so there is no name to copy the rights to.",
}

// unknownTexts say why the origin of a name is not known.
var unknownTexts = map[string]string{
	"anonymous":       "The name of a client without identity (a listener without authentication, or a certificate that was not required).",
	"scram_unread":    "The SCRAM accounts could not be read: a short name may be one of them.",
	"sasl_any":        "A SASL listener (PLAIN, OAUTHBEARER, GSSAPI or delegation tokens) may give any name.",
	"no_listener":     "No listener can give this name.",
	"not_proven":      "Koncierge cannot tell where this name comes from.",
	"settings_unread": "The settings of some broker are not read.",
}
