package kafkaclient

import (
	"context"
	"errors"
	"fmt"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/security"
)

// aclParts turns an ACL into the enums of the protocol.
func aclParts(a security.ACL) (rt kmsg.ACLResourceType, pt kmsg.ACLResourcePatternType, op kmsg.ACLOperation, perm kmsg.ACLPermissionType, err error) {
	if rt, err = kmsg.ParseACLResourceType(string(a.ResourceType)); err != nil {
		return
	}
	if pt, err = kmsg.ParseACLResourcePatternType(string(a.Pattern)); err != nil {
		return
	}
	if op, err = kmsg.ParseACLOperation(string(a.Operation)); err != nil {
		return
	}
	perm, err = kmsg.ParseACLPermissionType(string(a.Permission))
	return
}

// CreateACLs writes ACLs exactly as given, in one request. Kafka answers each
// one: the errors of those it refused are joined.
func (c *Client) CreateACLs(ctx context.Context, acls []security.ACL) error {
	if len(acls) == 0 {
		return nil
	}
	ctx, cancel := withStep(ctx)
	defer cancel()
	req := kmsg.NewPtrCreateACLsRequest()
	for _, a := range acls {
		cr := kmsg.NewCreateACLsRequestCreation()
		var err error
		if cr.ResourceType, cr.ResourcePatternType, cr.Operation, cr.PermissionType, err = aclParts(a); err != nil {
			return err
		}
		cr.ResourceName, cr.Principal, cr.Host = a.Name, a.Principal, a.Host
		req.Creations = append(req.Creations, cr)
	}
	resp, err := req.RequestWith(ctx, c.cl)
	if err != nil {
		return securityError("create ACLs", err, nil)
	}
	var errs []error
	for i, r := range resp.Results {
		if err := securityError("create ACL", kerr.ErrorForCode(r.ErrorCode), r.ErrorMessage); err != nil {
			a := acls[min(i, len(acls)-1)]
			errs = append(errs, fmt.Errorf("%s %s on %s: %w", a.Principal, a.Operation, a.Name, err))
		}
	}
	return partlyDone(len(resp.Results)-len(errs), len(resp.Results), errors.Join(errs...))
}

// DeleteACLs deletes ACLs exactly as given, one filter each, and counts the
// ACLs that went: a filter without any match removes nothing, and says so by
// its absence from the count.
func (c *Client) DeleteACLs(ctx context.Context, acls []security.ACL) (int, error) {
	if len(acls) == 0 {
		return 0, nil
	}
	ctx, cancel := withStep(ctx)
	defer cancel()
	req := kmsg.NewPtrDeleteACLsRequest()
	for _, a := range acls {
		f := kmsg.NewDeleteACLsRequestFilter()
		var err error
		if f.ResourceType, f.ResourcePatternType, f.Operation, f.PermissionType, err = aclParts(a); err != nil {
			return 0, err
		}
		name, principal, host := a.Name, a.Principal, a.Host
		f.ResourceName, f.Principal, f.Host = &name, &principal, &host
		req.Filters = append(req.Filters, f)
	}
	resp, err := req.RequestWith(ctx, c.cl)
	if err != nil {
		return 0, securityError("delete ACLs", err, nil)
	}
	var (
		errs []error
		n    int
	)
	for _, r := range resp.Results {
		if err := securityError("delete ACLs", kerr.ErrorForCode(r.ErrorCode), r.ErrorMessage); err != nil {
			errs = append(errs, err)
			continue
		}
		n += len(r.MatchingACLs)
	}
	return n, partlyDone(n, len(resp.Results), errors.Join(errs...)) // a filter without any match wrote nothing
}

// scramOf names a mechanism of the SASL handshake as kadm does.
func scramOf(mechanism string) (kadm.ScramMechanism, error) {
	switch mechanism {
	case "SCRAM-SHA-256":
		return kadm.ScramSha256, nil
	case "SCRAM-SHA-512":
		return kadm.ScramSha512, nil
	}
	return 0, fmt.Errorf("unknown SCRAM mechanism %q", mechanism)
}

// altered turns what kadm gives back for the accounts into an error.
func altered(what string, rs kadm.AlteredUserSCRAMs, err error) error {
	if err != nil {
		return securityError(what, err, nil)
	}
	var errs []error
	rs.EachError(func(a kadm.AlteredUserSCRAM) {
		msg := a.ErrMessage
		errs = append(errs, securityError(what+" of "+a.User, a.Err, &msg))
	})
	return errors.Join(errs...)
}

// UpsertSCRAM sets the credential of an account for a mechanism, which creates
// the account or changes its password. The password never leaves this call:
// the salted form goes to Kafka, and an error does not repeat it.
func (c *Client) UpsertSCRAM(ctx context.Context, user, mechanism string, iterations int32, password string) error {
	m, err := scramOf(mechanism)
	if err != nil {
		return err
	}
	ctx, cancel := withStep(ctx)
	defer cancel()
	rs, err := c.adm.AlterUserSCRAMs(ctx, nil, []kadm.UpsertSCRAM{{User: user, Mechanism: m, Iterations: iterations, Password: password}})
	return altered("set SCRAM credential", rs, err)
}

// UpsertSCRAMDerived is UpsertSCRAM for a password that is already salted: the salt and
// the salted password go to Kafka as they are.
func (c *Client) UpsertSCRAMDerived(ctx context.Context, user string, secret security.SCRAMSecret) error {
	m, err := scramOf(secret.Mechanism)
	if err != nil {
		return err
	}
	ctx, cancel := withStep(ctx)
	defer cancel()
	rs, err := c.adm.AlterUserSCRAMs(ctx, nil, []kadm.UpsertSCRAM{{User: user, Mechanism: m, Iterations: secret.Iterations, Salt: secret.Salt, SaltedPassword: secret.SaltedPassword}})
	return altered("set SCRAM credential", rs, err)
}

// DeleteSCRAM removes the credential of an account for a mechanism.
func (c *Client) DeleteSCRAM(ctx context.Context, user, mechanism string) error {
	m, err := scramOf(mechanism)
	if err != nil {
		return err
	}
	ctx, cancel := withStep(ctx)
	defer cancel()
	rs, err := c.adm.AlterUserSCRAMs(ctx, []kadm.DeleteSCRAM{{User: user, Mechanism: m}}, nil)
	return altered("delete SCRAM credential", rs, err)
}

// alterQuota sends the operations on one entity.
func (c *Client) alterQuota(ctx context.Context, what string, entity []security.QuotaEntity, ops []kmsg.AlterClientQuotasRequestEntryOp) error {
	ctx, cancel := withStep(ctx)
	defer cancel()
	e := kmsg.NewAlterClientQuotasRequestEntry()
	for _, part := range entity {
		p := kmsg.NewAlterClientQuotasRequestEntryEntity()
		p.Type = part.Type
		if part.Name != "" {
			name := part.Name
			p.Name = &name
		}
		e.Entity = append(e.Entity, p)
	}
	e.Ops = ops
	req := kmsg.NewPtrAlterClientQuotasRequest()
	req.Entries = append(req.Entries, e)
	resp, err := req.RequestWith(ctx, c.cl)
	if err != nil {
		return securityError(what, err, nil)
	}
	var errs []error
	for _, r := range resp.Entries {
		if err := securityError(what, kerr.ErrorForCode(r.ErrorCode), r.ErrorMessage); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// SetQuota sets limits of an entity, leaving its other limits.
func (c *Client) SetQuota(ctx context.Context, entity []security.QuotaEntity, values map[string]float64) error {
	var ops []kmsg.AlterClientQuotasRequestEntryOp
	for key, v := range values {
		op := kmsg.NewAlterClientQuotasRequestEntryOp()
		op.Key, op.Value = key, v
		ops = append(ops, op)
	}
	return c.alterQuota(ctx, "set client quota", entity, ops)
}

// RemoveQuota removes limits of an entity.
func (c *Client) RemoveQuota(ctx context.Context, entity []security.QuotaEntity, keys []string) error {
	var ops []kmsg.AlterClientQuotasRequestEntryOp
	for _, key := range keys {
		op := kmsg.NewAlterClientQuotasRequestEntryOp()
		op.Key, op.Remove = key, true
		ops = append(ops, op)
	}
	return c.alterQuota(ctx, "remove client quota", entity, ops)
}
