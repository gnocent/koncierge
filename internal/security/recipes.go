package security

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// Limits on what an ACL names: Kafka takes any string, Koncierge refuses what
// no screen could show or what a log line could not hold.
const maxName = 512

// clean says whether s is shown as it is written: no control character, and
// no space around it.
func clean(s string) bool {
	return s == strings.TrimSpace(s) && !strings.ContainsFunc(s, unicode.IsControl)
}

// Problem says what keeps an ACL from being created or deleted as it is, by a
// code and its detail ("" when nothing does): the type, the pattern, the name,
// the principal, the host, the operation and the permission must be the ones
// Kafka knows, and the operation one that the type of resource takes.
func (a ACL) Problem() (code, detail string) {
	switch {
	case !a.ResourceType.Valid():
		return "acl_type", string(a.ResourceType)
	case a.Pattern != Literal && a.Pattern != Prefixed:
		return "acl_pattern", string(a.Pattern)
	case a.Name == "" || len(a.Name) > maxName || !clean(a.Name):
		return "acl_name", a.Name
	case a.ResourceType == Cluster && (a.Pattern != Literal || a.Name != ClusterName):
		return "acl_cluster_name", ClusterName
	}
	kind, who, ok := strings.Cut(a.Principal, ":")
	switch {
	case !ok || kind == "" || who == "" || strings.ContainsFunc(kind, unicode.IsSpace) || len(a.Principal) > maxName || !clean(a.Principal):
		return "acl_principal", a.Principal
	case a.Host == "" || len(a.Host) > 255 || strings.ContainsFunc(a.Host, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }):
		return "acl_host", a.Host
	case a.Operation != All && !slices.Contains(Supported(a.ResourceType), a.Operation):
		return "acl_operation", fmt.Sprintf("%s on %s", a.Operation, a.ResourceType)
	case a.Permission != Allow && a.Permission != Deny:
		return "acl_permission", string(a.Permission)
	}
	return "", ""
}

// Copyable says whether an ACL that the cluster holds can be written again for another account. It refuses less than Problem, since
// Kafka took this one: a type, a pattern, an operation or a permission of a later version, which no request of Koncierge could carry,
// and a control character, which a terminal would obey in the command to copy.
func (a ACL) Copyable() bool {
	return a.ResourceType.Valid() && slices.Contains(Operations, a.Operation) && (a.Pattern == Literal || a.Pattern == Prefixed) &&
		(a.Permission == Allow || a.Permission == Deny) && !strings.ContainsFunc(a.Name+a.Principal+a.Host, unicode.IsControl)
}

// RecipeKind says what an application does with the topic.
type RecipeKind string

const (
	Producer RecipeKind = "producer"
	Consumer RecipeKind = "consumer"
)

// Recipe is an application whose ACLs are the ones that kafka-acls --producer
// and --consumer write for it.
type Recipe struct {
	Kind      RecipeKind `json:"kind"`
	Principal string     `json:"principal"`
	// Host is the address it connects from, any by default.
	Host string `json:"host,omitempty"`
	// Topic is the topic, or the start of the names of a family of topics.
	Topic        string  `json:"topic"`
	TopicPattern Pattern `json:"topic_pattern,omitempty"`
	// Group is the consumer group of a consumer, or the start of the names of its groups.
	Group        string  `json:"group,omitempty"`
	GroupPattern Pattern `json:"group_pattern,omitempty"`
	// Idempotent has a producer write without duplicates (IdempotentWrite on the cluster).
	Idempotent bool `json:"idempotent,omitempty"`
	// TransactionalID has a producer write in transactions under that ID, or
	// every ID that starts with it.
	TransactionalID        string  `json:"transactional_id,omitempty"`
	TransactionalIDPattern Pattern `json:"transactional_id_pattern,omitempty"`
}

// ACLs gives the exact ACLs of the recipe: the first problem it finds, as a
// code and its detail, when it cannot make them.
func (r Recipe) ACLs() ([]ACL, string, string) {
	host := cmp.Or(r.Host, Wildcard)
	add := func(out []ACL, t ResourceType, p Pattern, name string, ops ...Operation) []ACL {
		for _, op := range ops {
			out = append(out, ACL{ResourceType: t, Pattern: cmp.Or(p, Literal), Name: name, Principal: r.Principal, Host: host, Operation: op, Permission: Allow})
		}
		return out
	}
	var out []ACL
	switch r.Kind {
	case Producer:
		out = add(out, Topic, r.TopicPattern, r.Topic, Write, Describe, Create)
		if r.Idempotent {
			out = add(out, Cluster, Literal, ClusterName, IdempotentWrite)
		}
		if r.TransactionalID != "" {
			out = add(out, TransactionalID, r.TransactionalIDPattern, r.TransactionalID, Write, Describe)
		}
	case Consumer:
		if r.Group == "" {
			return nil, "recipe_group", ""
		}
		out = add(out, Topic, r.TopicPattern, r.Topic, Read, Describe)
		out = add(out, Group, r.GroupPattern, r.Group, Read)
	default:
		return nil, "recipe_kind", string(r.Kind)
	}
	for _, a := range out {
		if code, detail := a.Problem(); code != "" {
			return nil, code, detail
		}
	}
	return out, "", ""
}
