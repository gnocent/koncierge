package security

import "slices"

// Result is the verdict of the authorizer on one request.
type Result string

const (
	Allowed Result = "allow"
	Denied  Result = "deny"
	// Unknown is the verdict of a resource that no ACL covers when the brokers
	// do not say what allow.everyone.if.no.acl.found is.
	Unknown Result = "unknown"
)

// Reason says what decided a verdict.
type Reason string

const (
	// ReasonSuperUser: the principal is in super.users.
	ReasonSuperUser Reason = "super_user"
	// ReasonACL: the ACLs that cover the resource and name the principal (or
	// everyone) allow or deny it.
	ReasonACL Reason = "acl"
	// ReasonUnnamed: ACLs cover the resource, none names the principal or the
	// operation: refused.
	ReasonUnnamed Reason = "unnamed"
	// ReasonNoACL: no ACL covers the resource, allow.everyone.if.no.acl.found decides.
	ReasonNoACL Reason = "no_acl"
)

// Verdict is what the authorizer does with one request.
type Verdict struct {
	Result Result `json:"result"`
	Reason Reason `json:"reason"`
	// ACLs decide it, when Reason is ReasonACL.
	ACLs []ACL `json:"acls,omitempty"`
}

// Authorize gives the verdict of the standard authorizer of Kafka on a request:
// a principal, from a host, does an operation on a resource. An ACL covers the
// resource by its exact name, by the wildcard name or by a prefix; it names the
// principal exactly or as User:*; it names the host exactly or as *; the
// operation All covers every operation. A denial that matches wins over any
// allowance, and an allowed Read, Write, Delete or Alter allows Describe, an
// allowed AlterConfigs DescribeConfigs. Without any ACL on the resource, the
// answer is that of allow.everyone.if.no.acl.found; a super user may do anything.
// An empty host is one that no ACL names.
func (x *Index) Authorize(principal, host string, t ResourceType, name string, op Operation, s Settings) Verdict {
	if su := s.SuperUser(principal); su != nil && *su {
		return Verdict{Result: Allowed, Reason: ReasonSuperUser}
	}
	ids := x.matching(t, name)
	if len(ids) == 0 {
		switch s.Fallback() {
		case FallbackAllow:
			return Verdict{Result: Allowed, Reason: ReasonNoACL}
		case FallbackDeny:
			return Verdict{Result: Denied, Reason: ReasonNoACL}
		}
		return Verdict{Result: Unknown, Reason: ReasonNoACL}
	}
	var acls []ACL
	for _, id := range ids {
		if a := x.acls[id]; a.Principal == principal || a.Principal == WildcardPrincipal {
			acls = append(acls, a)
		}
	}
	r, ok := rightFor(op, acls)
	if !ok {
		return Verdict{Result: Denied, Reason: ReasonUnnamed}
	}
	effect := r.Effect
	if i := slices.IndexFunc(r.Hosts, func(h HostEffect) bool { return h.Host == host }); i >= 0 {
		effect = r.Hosts[i].Effect
	}
	if effect == EffectAllow {
		return Verdict{Result: Allowed, Reason: ReasonACL, ACLs: r.ACLs}
	}
	if effect == EffectDeny {
		return Verdict{Result: Denied, Reason: ReasonACL, ACLs: r.ACLs}
	}
	return Verdict{Result: Denied, Reason: ReasonUnnamed}
}
