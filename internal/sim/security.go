package sim

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"koncierge/internal/security"
)

// SecuritySpec gives the cluster an authorizer, its ACLs, SCRAM accounts and
// quotas, drawn from its topology: the same cluster always has the same ones.
// A Spec without it has no authorizer, which is what a cluster left open is.
type SecuritySpec struct {
	// ShowSettings has the brokers give super.users and
	// allow.everyone.if.no.acl.found in their configuration. Real brokers
	// usually hide both, and the interface then says they are not visible.
	ShowSettings bool
	// Certificates names the accounts by their certificate, as brokers that ask for one do (certificates.go):
	// listeners PROD and PARTENAIRES in SSL, and no SCRAM account.
	Certificates bool
}

const (
	authorizerClass = "org.apache.kafka.metadata.authorizer.StandardAuthorizer"
	// simSuperUsers is super.users of the simulated brokers: the account of Koncierge.
	simSuperUsers = "User:admin;User:koncierge"
)

// Access held by a cluster that has an authorizer.
type access struct {
	acls   []security.ACL
	users  []security.SCRAMUser
	quotas []security.Quota
}

// withAccess runs fn on the access of the cluster, under its lock, once the
// cluster is readable. A cluster without an authorizer has none: errNoSecurity.
func (c *Cluster) withAccess(ctx context.Context, fn func(a *access) error) error {
	if err := c.readable(ctx); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.access == nil {
		return errNoSecurity()
	}
	return fn(c.access)
}

// ACLs lists the ACLs; a cluster without an authorizer has none to list.
func (c *Cluster) ACLs(ctx context.Context) ([]security.ACL, error) {
	var acls []security.ACL
	if err := c.withAccess(ctx, func(a *access) error { acls = slices.Clone(a.acls); return nil }); err != nil {
		return nil, err
	}
	return acls, nil
}

// SCRAMUsers lists the accounts with SCRAM credentials.
func (c *Cluster) SCRAMUsers(ctx context.Context) ([]security.SCRAMUser, error) {
	var users []security.SCRAMUser
	switch err := c.withAccess(ctx, func(a *access) error { users = slices.Clone(a.users); return nil }); {
	case errors.Is(err, security.ErrNoAuthorizer):
		return []security.SCRAMUser{}, nil
	case err != nil:
		return nil, err
	}
	return users, nil
}

// Quotas lists the client quotas.
func (c *Cluster) Quotas(ctx context.Context) ([]security.Quota, error) {
	var quotas []security.Quota
	switch err := c.withAccess(ctx, func(a *access) error { quotas = slices.Clone(a.quotas); return nil }); {
	case errors.Is(err, security.ErrNoAuthorizer):
		return []security.Quota{}, nil
	case err != nil:
		return nil, err
	}
	return quotas, nil
}

// readable applies what is due, as a reading does, and fails when no broker is up.
func (c *Cluster) readable(ctx context.Context) error {
	if _, err := c.readTime(ctx); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.anyUp() {
		return errNoBroker
	}
	return nil
}

// securityConfig adds to a broker the keys of its authorizer.
func securityConfig(config map[string]string, s *SecuritySpec) {
	config["authorizer.class.name"] = authorizerClass
	if s.ShowSettings {
		config["super.users"] = simSuperUsers
		config["allow.everyone.if.no.acl.found"] = "false"
	}
}

// simFamily is the unit that a service writes to or reads from: the two first
// segments of a dotted topic name (sales.orders), the whole name otherwise.
type simFamily struct {
	name   string
	prefix bool // a prefixed ACL covers its topics, a literal one its only topic
	base   string
	first  string // its first topic
}

func familyOf(topic string) string {
	if parts := strings.SplitN(topic, ".", 3); len(parts) == 3 {
		return parts[0] + "." + parts[1]
	}
	return topic
}

// seedAccess draws the access of the cluster from its topics and groups:
//   - a producer and a consumer account for each family of topics, by prefix;
//   - literal ACLs for a share of the topics and of the groups, by accounts
//     that stand for applications;
//   - a contractor who may read a family but not one of its topics, and write
//     to it from one host only; a family that anyone may read, another that
//     nobody may delete from; an operator of the cluster; a few transactional IDs;
//   - SCRAM accounts for the services of the first families and one that no ACL names, and the quotas of
//     users, clients and addresses, with their defaults.
//
// Called once, with the topics and groups of the creation.
func (c *Cluster) seedAccess() {
	var topics []string
	for _, tp := range c.topics {
		if !tp.internal {
			topics = append(topics, tp.name)
		}
	}
	groups := make([]string, len(c.groups))
	for i, g := range c.groups {
		groups[i] = g.name
	}
	var fams []*simFamily
	byName := map[string]*simFamily{}
	for _, name := range topics {
		fam := familyOf(name)
		f := byName[fam]
		if f == nil {
			f = &simFamily{name: fam, base: strings.ReplaceAll(fam, ".", "-"), first: name}
			byName[fam] = f
			fams = append(fams, f)
		}
		if strings.HasPrefix(name, fam+".") {
			f.prefix = true
		}
	}
	a := &access{}
	add := func(t security.ResourceType, p security.Pattern, name, principal string, perm security.Permission, host string, ops ...security.Operation) {
		for _, op := range ops {
			a.acls = append(a.acls, security.ACL{ResourceType: t, Pattern: p, Name: name, Principal: principal, Host: host, Operation: op, Permission: perm})
		}
	}
	allow := func(t security.ResourceType, p security.Pattern, name, principal string, ops ...security.Operation) {
		add(t, p, name, principal, security.Allow, security.Wildcard, ops...)
	}
	// topicsOf names where the ACLs of a family go: its prefix, or its only topic.
	topicsOf := func(f *simFamily) (security.Pattern, string) {
		if f.prefix {
			return security.Prefixed, f.name + "."
		}
		return security.Literal, f.name
	}
	prefixedGroups := map[string]bool{}
	for _, g := range groups {
		for _, f := range fams {
			if strings.HasPrefix(g, f.name+"-app-") {
				prefixedGroups[f.name] = true
			}
		}
	}
	for _, f := range fams {
		pattern, name := topicsOf(f)
		producer, consumer := security.Principal(f.base+"-producer"), security.Principal(f.base+"-consumer")
		allow(security.Topic, pattern, name, producer, security.Write, security.Describe, security.Create)
		allow(security.Cluster, security.Literal, security.ClusterName, producer, security.IdempotentWrite)
		allow(security.Topic, pattern, name, consumer, security.Read, security.Describe)
		if prefixedGroups[f.name] {
			allow(security.Group, security.Prefixed, f.name+"-app-", consumer, security.Read)
		}
	}
	for i, name := range topics {
		if i%4 == 0 {
			allow(security.Topic, security.Literal, name, security.Principal(fmt.Sprintf("app-%d", i%200)), security.Read, security.Describe)
		}
		if i%5 == 2 {
			allow(security.Topic, security.Literal, name, security.Principal(fmt.Sprintf("feed-%d", i%64)), security.Write, security.Describe)
		}
	}
	for j, g := range groups {
		allow(security.Group, security.Literal, g, security.Principal(fmt.Sprintf("app-%d", j%200)), security.Read)
	}
	if len(fams) > 0 {
		first := fams[0]
		pattern, name := topicsOf(first)
		// The contractor reads a family, except the topic that the deny names,
		// and writes only from the host of the deployment.
		allow(security.Topic, pattern, name, "User:contractor", security.Read, security.Describe)
		add(security.Topic, security.Literal, first.first, "User:contractor", security.Deny, security.Wildcard, security.Read)
		add(security.Topic, pattern, name, "User:contractor", security.Allow, "10.1.2.3", security.Write)
		// Nobody deletes the topics of the last family.
		last := fams[len(fams)-1]
		pattern, name = topicsOf(last)
		add(security.Topic, pattern, name, security.WildcardPrincipal, security.Deny, security.Wildcard, security.Delete)
		// Everyone reads the second family (the first when there is one only).
		open := fams[min(1, len(fams)-1)]
		pattern, name = topicsOf(open)
		allow(security.Topic, pattern, name, security.WildcardPrincipal, security.Read)
		// The producers of the first two families write in transactions.
		allow(security.TransactionalID, security.Prefixed, first.base+"-tx-", security.Principal(first.base+"-producer"), security.Write, security.Describe)
		allow(security.TransactionalID, security.Literal, open.base+"-tx-1", security.Principal(open.base+"-producer"), security.Write)
		// A batch job reads one topic, from its host.
		add(security.Topic, security.Literal, first.first, "User:batch", security.Allow, "10.1.2.4", security.Read)
	}
	allow(security.Cluster, security.Literal, security.ClusterName, "User:ops", security.Describe, security.DescribeConfigs, security.AlterConfigs)
	allow(security.Topic, security.Literal, security.Wildcard, "User:ops", security.Describe, security.DescribeConfigs)
	allow(security.Group, security.Literal, security.Wildcard, "User:ops", security.Describe)

	// SCRAM accounts: the services of the first families, the people who sign in.
	sha256, sha512 := "SCRAM-SHA-256", "SCRAM-SHA-512"
	user := func(name string, mechanisms ...security.SCRAMMechanism) {
		a.users = append(a.users, security.SCRAMUser{Name: name, Mechanisms: mechanisms})
	}
	for _, f := range fams[:min(8, len(fams))] {
		user(f.base+"-consumer", security.SCRAMMechanism{Mechanism: sha256, Iterations: 4096}, security.SCRAMMechanism{Mechanism: sha512, Iterations: 4096})
		user(f.base+"-producer", security.SCRAMMechanism{Mechanism: sha512, Iterations: 8192})
	}
	user("batch", security.SCRAMMechanism{Mechanism: sha256, Iterations: 4096})
	user("contractor", security.SCRAMMechanism{Mechanism: sha256, Iterations: 4096})
	user("koncierge", security.SCRAMMechanism{Mechanism: sha512, Iterations: 8192})
	user("ops", security.SCRAMMechanism{Mechanism: sha512, Iterations: 4096})
	// An account that no ACL names: created, never given a right.
	user("reporting", security.SCRAMMechanism{Mechanism: sha512, Iterations: 8192})
	slices.SortFunc(a.users, func(x, y security.SCRAMUser) int { return strings.Compare(x.Name, y.Name) })

	const MiB = 1 << 20
	quota := func(values map[string]float64, entity ...security.QuotaEntity) {
		a.quotas = append(a.quotas, security.Quota{Entity: entity, Values: values})
	}
	entity := func(t, name string) security.QuotaEntity { return security.QuotaEntity{Type: t, Name: name} }
	quota(map[string]float64{"producer_byte_rate": 50 * MiB, "consumer_byte_rate": 100 * MiB}, entity(security.QuotaUser, ""))
	quota(map[string]float64{"request_percentage": 50}, entity(security.QuotaClientID, ""))
	quota(map[string]float64{"connection_creation_rate": 100}, entity(security.QuotaIP, ""))
	quota(map[string]float64{"connection_creation_rate": 5}, entity(security.QuotaIP, "10.9.9.9"))
	quota(map[string]float64{"producer_byte_rate": 1 * MiB, "consumer_byte_rate": 1 * MiB}, entity(security.QuotaUser, "contractor"))
	quota(map[string]float64{"producer_byte_rate": 5 * MiB, "request_percentage": 25}, entity(security.QuotaClientID, "batch-loader"))
	quota(map[string]float64{"producer_byte_rate": 512 << 10}, entity(security.QuotaUser, "contractor"), entity(security.QuotaClientID, "etl"))
	for i, f := range fams[:min(3, len(fams))] {
		if i%2 == 0 {
			quota(map[string]float64{"producer_byte_rate": float64(10+10*i) * MiB}, entity(security.QuotaUser, f.base+"-producer"))
		} else {
			quota(map[string]float64{"consumer_byte_rate": 20 * MiB}, entity(security.QuotaUser, f.base+"-consumer"))
		}
	}
	c.access = a
}

// errNoSecurity is what a write to the security of a cluster without an
// authorizer comes to: the simulated cluster keeps no accounts or quotas either.
func errNoSecurity() error { return fmt.Errorf("sim: %w", security.ErrNoAuthorizer) }

// ACLsCreate adds ACLs; one that is already there is not added twice.
func (c *Cluster) ACLsCreate(ctx context.Context, acls []security.ACL) error {
	return c.withAccess(ctx, func(held *access) error {
		for _, a := range acls {
			if !slices.Contains(held.acls, a) {
				held.acls = append(held.acls, a)
			}
		}
		return nil
	})
}

// ACLsDelete removes the ACLs that equal one given and counts them.
func (c *Cluster) ACLsDelete(ctx context.Context, acls []security.ACL) (int, error) {
	var removed int
	err := c.withAccess(ctx, func(a *access) error {
		before := len(a.acls)
		a.acls = slices.DeleteFunc(a.acls, func(x security.ACL) bool { return slices.Contains(acls, x) })
		removed = before - len(a.acls)
		return nil
	})
	return removed, err
}

// SCRAMUpsert sets one credential of an account, creating the account. The
// password is not kept: nothing here authenticates.
func (c *Cluster) SCRAMUpsert(ctx context.Context, user, mechanism string, iterations int32, _ string) error {
	return c.withAccess(ctx, func(a *access) error {
		i := slices.IndexFunc(a.users, func(u security.SCRAMUser) bool { return u.Name == user })
		if i < 0 {
			a.users = append(a.users, security.SCRAMUser{Name: user})
			slices.SortFunc(a.users, func(x, y security.SCRAMUser) int { return strings.Compare(x.Name, y.Name) })
			i = slices.IndexFunc(a.users, func(u security.SCRAMUser) bool { return u.Name == user })
		}
		// The slice of mechanisms may be shared with a copy given to a reading.
		mechanisms := slices.Clone(a.users[i].Mechanisms)
		cred := security.SCRAMMechanism{Mechanism: mechanism, Iterations: iterations}
		if j := slices.IndexFunc(mechanisms, func(m security.SCRAMMechanism) bool { return m.Mechanism == mechanism }); j >= 0 {
			mechanisms[j] = cred
		} else {
			mechanisms = append(mechanisms, cred)
			slices.SortFunc(mechanisms, func(x, y security.SCRAMMechanism) int { return strings.Compare(x.Mechanism, y.Mechanism) })
		}
		a.users[i].Mechanisms = mechanisms
		return nil
	})
}

// SCRAMUpsertDerived is SCRAMUpsert for a salted password: nothing is kept of it either.
func (c *Cluster) SCRAMUpsertDerived(ctx context.Context, user string, secret security.SCRAMSecret) error {
	return c.SCRAMUpsert(ctx, user, secret.Mechanism, secret.Iterations, "")
}

// SCRAMDelete removes one credential of an account; the account goes with its last.
func (c *Cluster) SCRAMDelete(ctx context.Context, user, mechanism string) error {
	return c.withAccess(ctx, func(a *access) error {
		i := slices.IndexFunc(a.users, func(u security.SCRAMUser) bool { return u.Name == user })
		if i < 0 {
			return fmt.Errorf("sim: no SCRAM credential for %q", user)
		}
		mechanisms := slices.DeleteFunc(slices.Clone(a.users[i].Mechanisms), func(m security.SCRAMMechanism) bool { return m.Mechanism == mechanism })
		if len(mechanisms) == len(a.users[i].Mechanisms) {
			return fmt.Errorf("sim: no %s credential for %q", mechanism, user)
		}
		if len(mechanisms) == 0 {
			a.users = slices.Delete(slices.Clone(a.users), i, i+1)
			return nil
		}
		a.users[i].Mechanisms = mechanisms
		return nil
	})
}

// quotaAt finds the quota of an entity.
func (a *access) quotaAt(entity []security.QuotaEntity) int {
	return slices.IndexFunc(a.quotas, func(q security.Quota) bool { return slices.Equal(q.Entity, entity) })
}

// QuotaSet sets limits of an entity and leaves its others.
func (c *Cluster) QuotaSet(ctx context.Context, entity []security.QuotaEntity, values map[string]float64) error {
	return c.withAccess(ctx, func(a *access) error {
		entity = slices.Clone(entity)
		slices.SortFunc(entity, security.CompareEntities)
		i := a.quotaAt(entity)
		if i < 0 {
			a.quotas = append(slices.Clone(a.quotas), security.Quota{Entity: entity, Values: map[string]float64{}})
			i = len(a.quotas) - 1
		}
		// A reading may hold the map: a new one takes the change.
		merged := maps.Clone(a.quotas[i].Values)
		maps.Copy(merged, values)
		a.quotas[i].Values = merged
		return nil
	})
}

// QuotaRemove removes limits of an entity; the entity goes with its last.
func (c *Cluster) QuotaRemove(ctx context.Context, entity []security.QuotaEntity, keys []string) error {
	return c.withAccess(ctx, func(a *access) error {
		entity = slices.Clone(entity)
		slices.SortFunc(entity, security.CompareEntities)
		i := a.quotaAt(entity)
		if i < 0 {
			return nil
		}
		kept := maps.Clone(a.quotas[i].Values)
		for _, k := range keys {
			delete(kept, k)
		}
		if len(kept) == 0 {
			a.quotas = slices.Delete(slices.Clone(a.quotas), i, i+1)
			return nil
		}
		a.quotas[i].Values = kept
		return nil
	})
}
