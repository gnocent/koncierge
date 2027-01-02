package store

import (
	"encoding/json"
	"strconv"
	"strings"
)

// What the journal of audit says of an entry: its nature (what sort of thing it is) and its family (which part of Kafka or of
// Koncierge it is about). They are defined here, once: the same table gives the SQL of the filters and the values the routes
// serve, so that the page shows what its filters keep. The web classifies nothing.

// The natures, exclusive. A change that the collection saw is a nature too, though no entry of the journal has it (the
// changes come from the history of the clusters).
const (
	NatureGesture = "gesture" // an action of Koncierge: actions, approvals, sessions, tokens, settings, notes
	NatureRead    = "read"    // a reading of messages, a call of an assistant tool
	NatureDenied  = "denied"  // refused by Koncierge, or by Kafka for lack of a right
	NatureChange  = "change"  // seen by the collection, author unknown unless a gesture explains it
)

// The families (the "kind" filter of the page), which the user chose on 27/11.
const (
	FamilyTopics    = "topics"
	FamilyGroups    = "groups" // groups and positions
	FamilyACL       = "acl"    // ACL and quotas
	FamilyConnect   = "connect"
	FamilySchemas   = "schemas"
	FamilyMessages  = "messages"
	FamilyMoves     = "moves" // reassignments and replays
	FamilyApprovals = "approvals"
	FamilyPlatform  = "platform" // sessions, tokens, accesses, settings, notes
)

// AuditFamilies lists the families, in the order of the screen.
var AuditFamilies = []string{FamilyTopics, FamilyGroups, FamilyACL, FamilyConnect, FamilySchemas, FamilyMessages, FamilyMoves, FamilyApprovals, FamilyPlatform}

// AuditNatures lists the natures of the entries of the journal, then the change.
var AuditNatures = []string{NatureGesture, NatureRead, NatureDenied, NatureChange}

// authzFailed is what the text of a failed action holds when Kafka refused it for lack of a right (TOPIC_AUTHORIZATION_FAILED,
// GROUP_AUTHORIZATION_FAILED, CLUSTER_AUTHORIZATION_FAILED...).
const authzFailed = "_AUTHORIZATION_FAILED"

// An action of a cluster is written "action.<kind>" once done, "action.started.<kind>" when it begins, "action.failed.<kind>"
// and "action.partial.<kind>" at its end.
var actionPrefixes = []string{"action.", "action.started.", "action.failed.", "action.partial."}

// AuditActionKind is an action without the prefix that says how an action of a cluster ended: "topic.create".
func AuditActionKind(action string) string {
	for _, p := range actionPrefixes[1:] {
		if kind, ok := strings.CutPrefix(action, p); ok {
			return kind
		}
	}
	return strings.TrimPrefix(action, actionPrefixes[0])
}

type auditRule struct{ prefix, value string }

// AuditRights are the actions that give somebody a right in Koncierge.
var AuditRights = []string{"user.add", "user.role", "platform.create", "token.create"}

// Natures: the first that matches (an entry that matches none is a gesture). The refusals of Koncierge are written by G1b
// (auth.denied); platform.refused_* is a door of a platform access that said no, login.failure a refused connection.
var natureRules = []auditRule{
	{"auth.denied", NatureDenied},
	{"platform.refused_", NatureDenied},
	{"login.failure", NatureDenied},
	// Keeping, changing or deleting a saved reading is a gesture (as the saved views are): no message is read.
	{"messages.saved.", NatureGesture},
	{"messages.", NatureRead},
	{"assistant.tool", NatureRead},
	// A sentence read aloud is not a gesture: it is kept as a tool of reading is, once a minute at most for each person.
	{"assistant.speech", NatureRead},
}

// Families: the first that matches. The kinds of action are listed once, without the "action." that precedes them.
var familyRules = func() []auditRule {
	kinds := []auditRule{
		{"topic.replay", FamilyMoves},
		{"topic.", FamilyTopics},
		{"offsets.", FamilyGroups},
		{"acl.", FamilyACL}, {"quota.", FamilyACL}, {"scram.", FamilyACL},
		{"connector.", FamilyConnect}, {"task.", FamilyConnect},
		{"schema.", FamilySchemas},
		{"message.", FamilyMessages},
		{"placement.", FamilyMoves}, {"move.", FamilyMoves}, {"replay.", FamilyMoves},
	}
	var out []auditRule
	for _, k := range kinds {
		for _, p := range actionPrefixes {
			out = append(out, auditRule{p + k.prefix, k.value})
		}
	}
	return append(out,
		auditRule{"messages.", FamilyMessages},
		auditRule{"security.", FamilyACL},
		auditRule{"catalog.", FamilyTopics}, auditRule{"critical.", FamilyTopics},
		auditRule{"approval.", FamilyApprovals},
		auditRule{"platform.", FamilyPlatform}, auditRule{"token.", FamilyPlatform}, auditRule{"login", FamilyPlatform},
		auditRule{"session.", FamilyPlatform}, auditRule{"user.", FamilyPlatform}, auditRule{"auth.", FamilyPlatform},
		auditRule{"settings.", FamilyPlatform}, auditRule{"note.", FamilyPlatform}, auditRule{"annotation.", FamilyPlatform}, auditRule{"alert.", FamilyPlatform},
		auditRule{"koncierge.", FamilyPlatform}, auditRule{"operation.", FamilyPlatform},
	)
}()

// ClassifyAudit gives the nature and the family of an entry (the family is empty for what belongs to none, such as a call of
// an assistant tool: it shows under "all", never under a family).
func ClassifyAudit(action string, details []byte) (nature, family string) {
	nature = NatureGesture
	for _, r := range natureRules {
		if strings.HasPrefix(action, r.prefix) {
			nature = r.value
			break
		}
	}
	if nature == NatureGesture && strings.HasPrefix(action, "action.failed.") && failedForRights(details) {
		nature = NatureDenied
	}
	for _, r := range familyRules {
		if strings.HasPrefix(action, r.prefix) {
			return nature, r.value
		}
	}
	return nature, ""
}

// failedForRights tells whether the details of a failed action say that Kafka refused it for lack of a right.
func failedForRights(details []byte) bool {
	var d struct {
		Error any `json:"error"`
	}
	if json.Unmarshal(details, &d) != nil {
		return false
	}
	s, _ := d.Error.(string)
	return strings.Contains(s, authzFailed)
}

func sqlQuote(s string) string { return `'` + strings.ReplaceAll(s, `'`, `''`) + `'` }

func sqlStartsWith(col, prefix string) string {
	return `substr(` + col + `, 1, ` + strconv.Itoa(len(prefix)) + `) = ` + sqlQuote(prefix)
}

// The SQL of the same classification, on the columns action and details of the table audit.
var (
	// AuditNatureSQL is an expression that gives the nature of a row.
	AuditNatureSQL = func() string {
		s := `CASE`
		for _, r := range natureRules {
			s += ` WHEN ` + sqlStartsWith("action", r.prefix) + ` THEN ` + sqlQuote(r.value)
		}
		s += ` WHEN ` + sqlStartsWith("action", "action.failed.") +
			` AND instr(coalesce(CASE WHEN json_valid(details) THEN json_extract(details, '$.error') END, ''), ` + sqlQuote(authzFailed) + `) > 0 THEN ` + sqlQuote(NatureDenied)
		return s + ` ELSE ` + sqlQuote(NatureGesture) + ` END`
	}()
	// AuditFamilySQL is an expression that gives the family of a row (NULL for none).
	AuditFamilySQL = func() string {
		s := `CASE`
		for _, r := range familyRules {
			s += ` WHEN ` + sqlStartsWith("action", r.prefix) + ` THEN ` + sqlQuote(r.value)
		}
		return s + ` END`
	}()
)
