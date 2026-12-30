package kafkaclient

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/security"
)

// securityError turns what a security request came back with into the errors
// of the package security: no authorizer, a right missing, a request the
// cluster does not know. The text of the cluster stays in the message.
func securityError(what string, err error, message *string) error {
	if err == nil {
		return nil
	}
	text := err.Error()
	more := ""
	if message != nil && *message != "" {
		more = ": " + *message
		text += more
	}
	switch {
	case errors.Is(err, kerr.SecurityDisabled):
		return fmt.Errorf("%s: %w (%s)", what, security.ErrNoAuthorizer, text)
	case errors.Is(err, kerr.ClusterAuthorizationFailed):
		return fmt.Errorf("%s: %w (%s)", what, security.ErrDenied, text)
	case errors.Is(err, kerr.UnsupportedVersion) || tooOld(err):
		return fmt.Errorf("%s: %w (%s)", what, security.ErrUnsupported, text)
	}
	return fmt.Errorf("%s: %w%s", what, err, more)
}

// ACLs lists every ACL of the cluster, in one request.
func (c *Client) ACLs(ctx context.Context) ([]security.ACL, error) {
	ctx, cancel := withStep(ctx)
	defer cancel()
	req := kmsg.NewPtrDescribeACLsRequest()
	req.ResourceType = kmsg.ACLResourceTypeAny
	req.ResourcePatternType = kmsg.ACLResourcePatternTypeAny
	req.Operation = kmsg.ACLOperationAny
	req.PermissionType = kmsg.ACLPermissionTypeAny
	resp, err := req.RequestWith(ctx, c.cl)
	if err != nil {
		return nil, securityError("describe ACLs", err, nil)
	}
	if err := securityError("describe ACLs", kerr.ErrorForCode(resp.ErrorCode), resp.ErrorMessage); err != nil {
		return nil, err
	}
	out := []security.ACL{}
	for _, res := range resp.Resources {
		for _, a := range res.ACLs {
			out = append(out, security.ACL{
				ResourceType: security.ResourceType(strings.ToLower(res.ResourceType.String())),
				Pattern:      security.Pattern(strings.ToLower(res.ResourcePatternType.String())),
				Name:         res.ResourceName,
				Principal:    a.Principal,
				Host:         a.Host,
				Operation:    operationOf(a.Operation),
				Permission:   security.Permission(strings.ToLower(a.PermissionType.String())),
			})
		}
	}
	return out, nil
}

// operationOf names an operation as Kafka documents it: DESCRIBE_CONFIGS is
// DescribeConfigs. One that kmsg does not know is named by its number.
func operationOf(op kmsg.ACLOperation) security.Operation {
	name := op.String()
	if name == "UNKNOWN" {
		return security.Operation(fmt.Sprintf("Operation%d", int8(op)))
	}
	var b strings.Builder
	for _, word := range strings.Split(name, "_") {
		b.WriteString(word[:1] + strings.ToLower(word[1:]))
	}
	return security.Operation(b.String())
}

// scramMechanism names a SCRAM mechanism as the SASL handshake does.
func scramMechanism(m int8) string {
	switch m {
	case 1:
		return "SCRAM-SHA-256"
	case 2:
		return "SCRAM-SHA-512"
	}
	return fmt.Sprintf("SCRAM-%d", m)
}

// mayDescribeCluster says whether the account may describe the cluster, as the
// brokers report the operations it is authorized to do on it; known is false
// when they do not say (an old broker, or one that leaves them out).
func (c *Client) mayDescribeCluster(ctx context.Context) (may, known bool) {
	req := kmsg.NewPtrDescribeClusterRequest()
	req.IncludeClusterAuthorizedOperations = true
	resp, err := req.RequestWith(ctx, c.cl)
	if err != nil || kerr.ErrorForCode(resp.ErrorCode) != nil || resp.ClusterAuthorizedOperations == math.MinInt32 {
		return false, false
	}
	return slices.Contains(kadm.DecodeACLOperations(resp.ClusterAuthorizedOperations), kadm.OpDescribe), true
}

// SCRAMUsers lists the accounts that have SCRAM credentials, with the
// mechanism and the iterations of each: Kafka gives no more.
func (c *Client) SCRAMUsers(ctx context.Context) ([]security.SCRAMUser, error) {
	ctx, cancel := withStep(ctx)
	defer cancel()
	// A broker (seen on Kafka 3.9.2 and 4.4.0) does not answer this request at
	// all when the account may not describe the cluster, where every other
	// request is refused. The connection would then be dropped at the end of
	// the wait, with the requests of the collection that share it: the rights
	// are asked first, and the request is not sent without Describe. A cluster
	// that does not say what the account may do is asked anyway.
	if may, known := c.mayDescribeCluster(ctx); known && !may {
		return nil, fmt.Errorf("describe SCRAM credentials: %w (the account has no Describe on the cluster, and the brokers do not answer this request without it)", security.ErrDenied)
	}
	req := kmsg.NewPtrDescribeUserSCRAMCredentialsRequest() // no user: all of them
	resp, err := req.RequestWith(ctx, c.cl)
	if err != nil {
		return nil, securityError("describe SCRAM credentials", err, nil)
	}
	if err := securityError("describe SCRAM credentials", kerr.ErrorForCode(resp.ErrorCode), resp.ErrorMessage); err != nil {
		return nil, err
	}
	out := []security.SCRAMUser{}
	for _, res := range resp.Results {
		if e := kerr.ErrorForCode(res.ErrorCode); e != nil {
			if errors.Is(e, kerr.ResourceNotFound) {
				continue // an account without credentials
			}
			return nil, securityError("describe SCRAM credentials of "+res.User, e, res.ErrorMessage)
		}
		u := security.SCRAMUser{Name: res.User, Mechanisms: []security.SCRAMMechanism{}}
		for _, ci := range res.CredentialInfos {
			u.Mechanisms = append(u.Mechanisms, security.SCRAMMechanism{Mechanism: scramMechanism(ci.Mechanism), Iterations: ci.Iterations})
		}
		out = append(out, u)
	}
	return out, nil
}

// Quotas lists every client quota of the cluster.
func (c *Client) Quotas(ctx context.Context) ([]security.Quota, error) {
	ctx, cancel := withStep(ctx)
	defer cancel()
	req := kmsg.NewPtrDescribeClientQuotasRequest() // no component: all of them
	resp, err := req.RequestWith(ctx, c.cl)
	if err != nil {
		return nil, securityError("describe client quotas", err, nil)
	}
	if err := securityError("describe client quotas", kerr.ErrorForCode(resp.ErrorCode), resp.ErrorMessage); err != nil {
		return nil, err
	}
	out := []security.Quota{}
	for _, e := range resp.Entries {
		q := security.Quota{Values: make(map[string]float64, len(e.Values))}
		for _, part := range e.Entity {
			name := ""
			if part.Name != nil {
				name = *part.Name
			}
			q.Entity = append(q.Entity, security.QuotaEntity{Type: part.Type, Name: name})
		}
		for _, v := range e.Values {
			q.Values[v.Key] = v.Value
		}
		slices.SortFunc(q.Entity, security.CompareEntities) // Kafka lists them in no order
		out = append(out, q)
	}
	return out, nil
}
