// Package security holds what Kafka says of access to a cluster: the ACLs, the
// SCRAM accounts and the quotas, as the Admin API lists them, and the
// effective rights that the ACLs make, computed in memory the way the standard
// authorizer of Kafka does. Nothing here talks to a cluster, and no secret is
// ever held: a SCRAM account is a name, a mechanism and an iteration count.
package security

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// ResourceType is what an ACL protects.
type ResourceType string

const (
	Topic           ResourceType = "topic"
	Group           ResourceType = "group"
	Cluster         ResourceType = "cluster"
	TransactionalID ResourceType = "transactional_id"
	DelegationToken ResourceType = "delegation_token"
	User            ResourceType = "user"
)

// ResourceTypes lists the types in the order a screen shows them.
var ResourceTypes = []ResourceType{Topic, Group, Cluster, TransactionalID, DelegationToken, User}

// ClusterName is the one name of the resource cluster, in Kafka.
const ClusterName = "kafka-cluster"

// Valid says whether t is one of ResourceTypes.
func (t ResourceType) Valid() bool { return slices.Contains(ResourceTypes, t) }

// Pattern says how the name of an ACL reads: the literal name (the name * being
// every resource of the type) or every name that starts with it.
type Pattern string

const (
	Literal  Pattern = "literal"
	Prefixed Pattern = "prefixed"
)

// Wildcard is the name of an ACL that covers every resource of its type, and
// the name of the principal that covers every principal.
const (
	Wildcard          = "*"
	WildcardPrincipal = "User:*"
)

// Permission is what an ACL does.
type Permission string

const (
	Allow Permission = "allow"
	Deny  Permission = "deny"
)

// Operation is what an ACL lets or forbids, named as Kafka documents it.
type Operation string

const (
	All             Operation = "All"
	Read            Operation = "Read"
	Write           Operation = "Write"
	Create          Operation = "Create"
	Delete          Operation = "Delete"
	Alter           Operation = "Alter"
	Describe        Operation = "Describe"
	ClusterAction   Operation = "ClusterAction"
	DescribeConfigs Operation = "DescribeConfigs"
	AlterConfigs    Operation = "AlterConfigs"
	IdempotentWrite Operation = "IdempotentWrite"
	CreateTokens    Operation = "CreateTokens"
	DescribeTokens  Operation = "DescribeTokens"
)

// Operations lists the operations in the order a screen shows them.
var Operations = []Operation{All, Read, Write, Create, Delete, Alter, Describe, ClusterAction, DescribeConfigs, AlterConfigs, IdempotentWrite, CreateTokens, DescribeTokens}

// Supported gives the operations an ACL on a resource of that type can name,
// All aside: the ones the rights of a resource list.
func Supported(t ResourceType) []Operation {
	switch t {
	case Topic:
		return []Operation{Read, Write, Create, Delete, Alter, Describe, DescribeConfigs, AlterConfigs}
	case Group:
		return []Operation{Read, Delete, Describe}
	case Cluster:
		return []Operation{Create, ClusterAction, DescribeConfigs, AlterConfigs, IdempotentWrite, Alter, Describe}
	case TransactionalID:
		return []Operation{Describe, Write}
	case DelegationToken:
		return []Operation{Describe}
	case User:
		return []Operation{CreateTokens, DescribeTokens}
	}
	return nil
}

// ACL is one access control entry, as Kafka lists it.
type ACL struct {
	ResourceType ResourceType `json:"resource_type"`
	Pattern      Pattern      `json:"pattern"`
	Name         string       `json:"name"`
	Principal    string       `json:"principal"`
	Host         string       `json:"host"`
	Operation    Operation    `json:"operation"`
	Permission   Permission   `json:"permission"`
}

// SCRAMMechanism is one credential of a SCRAM account.
type SCRAMMechanism struct {
	Mechanism  string `json:"mechanism"`
	Iterations int32  `json:"iterations"`
}

// SCRAMUser is a SCRAM account: never its secret, which Kafka does not give.
type SCRAMUser struct {
	Name       string           `json:"name"`
	Mechanisms []SCRAMMechanism `json:"mechanisms"`
}

// Entity types of a quota.
const (
	QuotaUser     = "user"
	QuotaClientID = "client-id"
	QuotaIP       = "ip"
)

// QuotaEntity is one part of what a quota applies to; an empty Name is the
// default of its type.
type QuotaEntity struct {
	Type string `json:"type"`
	Name string `json:"name"`
}

// Quota is the set of limits of an entity: a user, a client, an IP address, or
// a user and a client together.
type Quota struct {
	Entity []QuotaEntity `json:"entity"`
	// Values maps a limit (producer_byte_rate, consumer_byte_rate,
	// request_percentage, controller_mutation_rate, connection_creation_rate)
	// to its value.
	Values map[string]float64 `json:"values"`
}

// What a reading of a part of the security can come to.
var (
	// ErrNoAuthorizer says that the cluster has no authorizer: every right is
	// open, and there is no ACL to list.
	ErrNoAuthorizer = errors.New("the cluster has no authorizer")
	// ErrDenied says that the account of Koncierge may not read it.
	ErrDenied = errors.New("the account of Koncierge may not read it")
	// ErrUnsupported says that the cluster does not know the request.
	ErrUnsupported = errors.New("the cluster does not support this request")
)

// State is how a reading ended.
type State string

const (
	StateOK           State = "ok"
	StateNoAuthorizer State = "no_authorizer"
	StateDenied       State = "denied"
	StateUnsupported  State = "unsupported"
	StateError        State = "error"
	// StatePending: the reading is under way (the route did not wait for it); the next call gets its result.
	StatePending State = "pending"
)

// StateOf names how a reading ended.
func StateOf(err error) State {
	switch {
	case err == nil:
		return StateOK
	case errors.Is(err, ErrNoAuthorizer):
		return StateNoAuthorizer
	case errors.Is(err, ErrDenied):
		return StateDenied
	case errors.Is(err, ErrUnsupported):
		return StateUnsupported
	}
	return StateError
}

// Principal names a principal of a user.
func Principal(user string) string { return "User:" + user }

// ParseResource reads "topic:orders", "group:billing", "transactional_id:tx" or
// "cluster" (alone, or with its name).
func ParseResource(s string) (ResourceType, string, error) {
	kind, name, _ := strings.Cut(s, ":")
	t := ResourceType(kind)
	if !t.Valid() {
		return "", "", fmt.Errorf("unknown resource type %q (expected one of %s)", kind, TypeList())
	}
	if t == Cluster && name == "" {
		name = ClusterName
	}
	if name == "" {
		return "", "", fmt.Errorf("resource %q has no name", s)
	}
	return t, name, nil
}

// TypeList names the resource types, for the message of a refusal.
func TypeList() string {
	out := make([]string, len(ResourceTypes))
	for i, t := range ResourceTypes {
		out[i] = string(t)
	}
	return strings.Join(out, ", ")
}

// quotaRank orders the entity types of a quota: users, clients, addresses.
func quotaRank(t string) int {
	return slices.Index([]string{QuotaUser, QuotaClientID, QuotaIP}, t)
}

// CompareEntities orders the parts of an entity: a user before a client before
// an address, and for a type its default before the names.
func CompareEntities(x, y QuotaEntity) int {
	return cmp.Or(cmp.Compare(quotaRank(x.Type), quotaRank(y.Type)), cmp.Compare(x.Type, y.Type), cmp.Compare(x.Name, y.Name))
}

// CompareQuotas orders quotas by their entities, whose parts are in the order
// of CompareEntities.
func CompareQuotas(a, b Quota) int {
	for i := 0; i < len(a.Entity) && i < len(b.Entity); i++ {
		if c := CompareEntities(a.Entity[i], b.Entity[i]); c != 0 {
			return c
		}
	}
	return cmp.Compare(len(a.Entity), len(b.Entity))
}
