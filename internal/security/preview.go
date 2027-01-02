package security

import (
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Grant is an operation that a principal may do on a resource, from every host
// (an empty Host) or from one only.
type Grant struct {
	Operation Operation `json:"operation"`
	Host      string    `json:"host,omitempty"`
}

// access is what the ACLs let one principal do on one resource.
type access struct {
	// all: everything, from every host. A super user may, and so may anybody on
	// a resource that no ACL covers while the brokers allow everyone.
	all bool
	ops map[Operation]Right
}

// accessOf evaluates what a principal may do on a resource: the ACLs that name
// it or everyone count. A resource that no ACL covers follows
// allow.everyone.if.no.acl.found; when the brokers do not say, nobody is taken
// to have any right on it, which the preview says in a warning.
func (x *Index) accessOf(principal string, t ResourceType, name string, s Settings) access {
	if su := s.SuperUser(principal); su != nil && *su {
		return access{all: true}
	}
	ids := x.matching(t, name)
	if len(ids) == 0 {
		return access{all: s.Fallback() == FallbackAllow}
	}
	var acls []ACL
	for _, id := range ids {
		if a := x.acls[id]; a.Principal == principal || a.Principal == WildcardPrincipal {
			acls = append(acls, a)
		}
	}
	out := access{ops: map[Operation]Right{}}
	for _, op := range Supported(t) {
		if r, ok := rightFor(op, acls); ok {
			out.ops[op] = r
		}
	}
	return out
}

// allows says whether the operation is allowed from a host; an empty host is
// one that no ACL names.
func (a access) allows(op Operation, host string) bool {
	if a.all {
		return true
	}
	r, ok := a.ops[op]
	if !ok {
		return false
	}
	effect := r.Effect
	if i := slices.IndexFunc(r.Hosts, func(h HostEffect) bool { return h.Host == host }); i >= 0 && host != "" {
		effect = r.Hosts[i].Effect
	}
	return effect == EffectAllow
}

// diffAccess lists the operations that are allowed after and not before, and
// the other way round. A host is reported only where it differs from the rest.
func diffAccess(t ResourceType, before, after access) (gains, losses []Grant) {
	for _, op := range Supported(t) {
		b0, a0 := before.allows(op, ""), after.allows(op, "")
		switch {
		case a0 && !b0:
			gains = append(gains, Grant{Operation: op})
		case b0 && !a0:
			losses = append(losses, Grant{Operation: op})
		}
		var hosts []string
		for _, r := range []Right{before.ops[op], after.ops[op]} {
			for _, h := range r.Hosts {
				if !slices.Contains(hosts, h.Host) {
					hosts = append(hosts, h.Host)
				}
			}
		}
		slices.Sort(hosts)
		for _, h := range hosts {
			bh, ah := before.allows(op, h), after.allows(op, h)
			if bh == b0 && ah == a0 {
				continue
			}
			switch {
			case ah && !bh:
				gains = append(gains, Grant{Operation: op, Host: h})
			case bh && !ah:
				losses = append(losses, Grant{Operation: op, Host: h})
			}
		}
	}
	return gains, losses
}

// Row is what a change does to the rights of one principal on resources that
// fare the same way. Count says how many: one named resource, several that a
// prefix or the wildcard covers (Name is then the pattern and Sample a few of
// the names), or none yet (Count 0): the pattern is for names to come.
type Row struct {
	Principal    string       `json:"principal"`
	ResourceType ResourceType `json:"resource_type"`
	Pattern      Pattern      `json:"pattern"`
	Name         string       `json:"name"`
	Count        int          `json:"count"`
	Sample       []string     `json:"sample,omitempty"`
	Gains        []Grant      `json:"gains"`
	Losses       []Grant      `json:"losses"`
}

// Preview is the difference between the rights before and after a change.
type Preview struct {
	Rows []Row `json:"rows"`
	// Total counts the rows before the cap.
	Total int `json:"total"`
	// Closes counts the resources that no ACL covered and that the change gives
	// a first one: from then on only the principals that an ACL names may use
	// them, where the brokers allowed everyone (allow.everyone.if.no.acl.found).
	Closes Coverage `json:"closes"`
	// Wide names, as "type:name", the cluster and the wildcards (*) among the resources that
	// the change closes: what it shuts to everyone it does not name, whoever they are.
	Wide []string `json:"-"`
	// Unnamed says that a change that concerns everyone was not compared for all the accounts that the ACLs name: too many
	// resources, or too many of them. What they gain or lose is then not in Rows.
	Unnamed bool `json:"-"`
}

// Cap keeps the first n rows; Total stays.
func (p *Preview) Cap(n int) {
	if len(p.Rows) > n {
		p.Rows = p.Rows[:n]
	}
}

// Lost lists the rows where a principal loses a right.
func (p Preview) Lost(principal string) []Row {
	var out []Row
	for _, r := range p.Rows {
		if r.Principal == principal && len(r.Losses) > 0 {
			out = append(out, r)
		}
	}
	return out
}

// maxResources bounds the resources a change is evaluated on, and maxPrincipals
// the principals that the wildcard principal drags in.
const (
	maxResources  = 50000
	maxPrincipals = 50
	// maxNamedFor is the most resources for which a change that concerns everyone
	// lists the principals the ACLs name: on a prefix of thousands of topics, it
	// would be a table nobody reads, and it is everyone that gains.
	maxNamedFor = 50
)

type scope struct {
	t       ResourceType
	pattern Pattern
	name    string
}

// reach says which resources a pattern stands for.
type reach int

const (
	// reachNamed: the resource of that name, which may not exist yet.
	reachNamed reach = iota
	// reachCovered: the topics or groups that exist and that a prefix or the
	// wildcard covers.
	reachCovered
	// reachNone: names to come; no resource that exists is covered.
	reachNone
)

// resourcesOf lists the resources that a pattern reaches. A prefix or the
// wildcard of topics or groups reaches those that exist; when none does, or for
// a prefix of another type, the pattern stands for names to come, evaluated on
// its own name.
func resourcesOf(sc scope, names Names) ([]string, reach) {
	var pool []string
	switch sc.t {
	case Topic:
		pool = names.Topics
	case Group:
		pool = names.Groups
	}
	var list []string
	switch {
	case sc.pattern == Prefixed && pool != nil:
		lo := sort.SearchStrings(pool, sc.name)
		for _, n := range pool[lo:] {
			if !strings.HasPrefix(n, sc.name) || len(list) >= maxResources {
				break
			}
			list = append(list, n)
		}
	case sc.pattern == Prefixed:
		return []string{sc.name}, reachNone
	case sc.name == Wildcard && pool != nil:
		list = pool[:min(len(pool), maxResources)]
	default:
		return []string{sc.name}, reachNamed
	}
	if len(list) == 0 {
		return []string{sc.name}, reachNone
	}
	return list, reachCovered
}

// Compute compares what principals may do under two lists of ACLs, on the
// resources that the ACLs of the change reach, for the principals they name.
// Everyone (User:*) drags in the principals that the ACLs of those resources
// name, and also lists the principals that must be looked at whatever the
// change (the one of Koncierge). changed are the ACLs that differ between the
// two lists.
func Compute(before, after *Index, changed []ACL, names Names, s Settings, also ...string) Preview {
	var order []scope
	who := map[scope][]string{}
	for _, a := range changed {
		sc := scope{a.ResourceType, a.Pattern, a.Name}
		if _, ok := who[sc]; !ok {
			order = append(order, sc)
		}
		if !slices.Contains(who[sc], a.Principal) {
			who[sc] = append(who[sc], a.Principal)
		}
	}
	out := Preview{Rows: []Row{}, Closes: Coverage{Sample: []string{}}}
	closed := map[string]bool{}
	said := map[string]bool{}
	for _, sc := range order {
		list, kind := resourcesOf(sc, names)
		principals := slices.Clone(who[sc])
		for _, p := range also {
			if !slices.Contains(principals, p) {
				principals = append(principals, p)
			}
		}
		if slices.Contains(principals, WildcardPrincipal) {
			all := false
			if len(list) <= maxNamedFor {
				principals, all = withNamed(principals, before, after, sc.t, list)
			}
			out.Unnamed = out.Unnamed || !all
		}
		slices.Sort(principals)
		for _, p := range principals {
			// The resources that fare the same way make one row.
			by := map[string]*Row{}
			var keys []string
			for _, name := range list {
				gains, losses := diffAccess(sc.t, before.accessOf(p, sc.t, name, s), after.accessOf(p, sc.t, name, s))
				if len(gains)+len(losses) == 0 {
					continue
				}
				key := grantsKey(gains) + "|" + grantsKey(losses)
				r := by[key]
				if r == nil {
					r = &Row{Principal: p, ResourceType: sc.t, Pattern: sc.pattern, Name: sc.name, Gains: nonNil(gains), Losses: nonNil(losses)}
					by[key] = r
					keys = append(keys, key)
				}
				r.Count++
				if len(r.Sample) < SampleSize {
					r.Sample = append(r.Sample, name)
				}
			}
			for _, k := range keys {
				r := *by[k]
				switch {
				case kind == reachNone:
					r.Count, r.Sample = 0, nil
				case r.Count == 1:
					r.Pattern, r.Name, r.Sample = Literal, r.Sample[0], nil
				}
				// Two scopes that end on the same topic say the same line: once.
				if id := rowID(r); !said[id] {
					said[id] = true
					out.Rows = append(out.Rows, r)
				}
			}
		}
		if kind == reachNone {
			continue
		}
		for _, name := range list {
			id := string(sc.t) + ":" + name
			if closed[id] || len(before.matching(sc.t, name)) > 0 || len(after.matching(sc.t, name)) == 0 {
				continue
			}
			closed[id] = true
			if sc.t == Cluster || (sc.pattern == Literal && sc.name == Wildcard) {
				if w := string(sc.t) + ":" + sc.name; !slices.Contains(out.Wide, w) {
					out.Wide = append(out.Wide, w)
				}
			}
			out.Closes.Count++
			if len(out.Closes.Sample) < SampleSize {
				out.Closes.Sample = append(out.Closes.Sample, name)
			}
		}
	}
	out.Total = len(out.Rows)
	return out
}

// withNamed adds to the principals those that the ACLs of the resources name,
// before or after, up to maxPrincipals; all is false when some are left out.
func withNamed(principals []string, before, after *Index, t ResourceType, resources []string) (out []string, all bool) {
	seen := map[string]bool{}
	for _, p := range principals {
		seen[p] = true
	}
	for _, name := range resources {
		for _, x := range []*Index{before, after} {
			for _, id := range x.matching(t, name) {
				p := x.acls[id].Principal
				switch {
				case seen[p]:
				case len(seen) >= maxPrincipals:
					return principals, false
				default:
					seen[p], principals = true, append(principals, p)
				}
			}
		}
	}
	return principals, true
}

// rowID is what makes two rows the same line: who, where, what they gain and lose.
func rowID(r Row) string {
	return strings.Join([]string{r.Principal, string(r.ResourceType), string(r.Pattern), r.Name, strconv.Itoa(r.Count), grantsKey(r.Gains), grantsKey(r.Losses)}, "|")
}

func grantsKey(gs []Grant) string {
	parts := make([]string, len(gs))
	for i, g := range gs {
		parts[i] = string(g.Operation) + "@" + g.Host
	}
	return strings.Join(parts, ",")
}

func nonNil(gs []Grant) []Grant {
	if gs == nil {
		return []Grant{}
	}
	return gs
}
