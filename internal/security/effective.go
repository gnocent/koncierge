package security

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
)

// Settings are the two keys of the brokers that change what the ACLs mean. The
// Admin API hands them out only when the brokers do not take them for
// sensitive, which they usually do: what is not given is not known, and is
// never taken for the default.
type Settings struct {
	// SuperUsersKnown says that super.users was read; SuperUsers are the
	// principals it names ("User:alice"), who may do anything.
	SuperUsersKnown bool     `json:"super_users_known"`
	SuperUsers      []string `json:"super_users,omitempty"`
	// AllowEveryone is allow.everyone.if.no.acl.found, nil when it is not known.
	AllowEveryone *bool `json:"allow_everyone_if_no_acl,omitempty"`
}

// Fallback says what a resource without any ACL lets everyone do.
type Fallback string

const (
	FallbackAllow   Fallback = "allow"
	FallbackDeny    Fallback = "deny"
	FallbackUnknown Fallback = "unknown"
)

// Fallback gives the fallback of a resource that no ACL matches.
func (s Settings) Fallback() Fallback {
	switch {
	case s.AllowEveryone == nil:
		return FallbackUnknown
	case *s.AllowEveryone:
		return FallbackAllow
	}
	return FallbackDeny
}

// SuperUser says whether a principal is in super.users: nil when it is not known.
func (s Settings) SuperUser(principal string) *bool {
	if !s.SuperUsersKnown {
		return nil
	}
	is := slices.Contains(s.SuperUsers, principal)
	return &is
}

// is says whether a principal is known to be in super.users.
func (s Settings) is(principal string) bool {
	su := s.SuperUser(principal)
	return su != nil && *su
}

// Effect is what the ACLs make of an operation.
type Effect string

const (
	EffectAllow Effect = "allow"
	EffectDeny  Effect = "deny"
	EffectNone  Effect = "none"
)

// HostEffect is the effect from one host, where it differs from the others.
type HostEffect struct {
	Host   string `json:"host"`
	Effect Effect `json:"effect"`
}

// Right is the effect of the ACLs on one operation. Effect is the one from a
// host that no ACL names; Hosts are the hosts that an ACL names and for which
// it is another. ACLs are those that decide it: the denials when it is denied
// (a denial wins), every ACL that applies otherwise.
type Right struct {
	Operation Operation    `json:"operation"`
	Effect    Effect       `json:"effect"`
	Hosts     []HostEffect `json:"hosts,omitempty"`
	ACLs      []ACL        `json:"acls"`
}

// applies says whether an ACL has a say on an operation: All covers every
// operation, and an allowed Read, Write, Delete or Alter allows Describe, an
// allowed AlterConfigs DescribeConfigs. A denial implies nothing.
func applies(a ACL, op Operation) bool {
	if a.Operation == All || a.Operation == op {
		return true
	}
	if a.Permission != Allow {
		return false
	}
	switch op {
	case Describe:
		return a.Operation == Read || a.Operation == Write || a.Operation == Delete || a.Operation == Alter
	case DescribeConfigs:
		return a.Operation == AlterConfigs
	}
	return false
}

func hasHost(acls []ACL, host string) bool {
	return slices.ContainsFunc(acls, func(a ACL) bool { return a.Host == host })
}

// rightFor evaluates one operation over the ACLs that name the principal (or
// everyone) on the resource; false when none has a say.
func rightFor(op Operation, acls []ACL) (Right, bool) {
	var denies, allows []ACL
	for _, a := range acls {
		if !applies(a, op) {
			continue
		}
		if a.Permission == Deny {
			denies = append(denies, a)
		} else {
			allows = append(allows, a)
		}
	}
	if len(denies)+len(allows) == 0 {
		return Right{}, false
	}
	anyDeny, anyAllow := hasHost(denies, Wildcard), hasHost(allows, Wildcard)
	base := EffectNone
	switch {
	case anyDeny:
		base = EffectDeny
	case anyAllow:
		base = EffectAllow
	}
	var named []string
	for _, a := range slices.Concat(denies, allows) {
		if a.Host != Wildcard && !slices.Contains(named, a.Host) {
			named = append(named, a.Host)
		}
	}
	slices.Sort(named)
	r := Right{Operation: op, Effect: base}
	for _, h := range named {
		e := EffectNone
		switch {
		case anyDeny || hasHost(denies, h):
			e = EffectDeny
		case anyAllow || hasHost(allows, h):
			e = EffectAllow
		}
		if e != base {
			r.Hosts = append(r.Hosts, HostEffect{Host: h, Effect: e})
		}
	}
	if base == EffectDeny {
		r.ACLs = denies
	} else {
		r.ACLs = slices.Concat(denies, allows)
	}
	return r, true
}

// rightsOf evaluates the operations a resource type knows.
func rightsOf(t ResourceType, acls []ACL) []Right {
	var out []Right
	for _, op := range Supported(t) {
		if r, ok := rightFor(op, acls); ok {
			out = append(out, r)
		}
	}
	return out
}

// Index holds the ACLs of a cluster the way the questions ask them: by
// resource, with the literal names in a map and the prefixes in another, so
// that the ACLs of a name are found by looking up the name, the wildcard and
// each prefix length in use, and by principal. Built once per reading, it
// answers in microseconds with tens of thousands of ACLs.
type Index struct {
	acls        []ACL // in the order of compare
	resources   map[ResourceType]*resourceIndex
	byPrincipal map[string][]int32
	byType      map[ResourceType]int
	byOperation map[Operation]int
	byHost      map[string]int
	denies      int
}

type resourceIndex struct {
	literal  map[string][]int32
	prefixed map[string][]int32
	// lengths are the distinct lengths of the prefixes, ascending.
	lengths []int
}

func rank[T comparable](list []T, v T) int {
	if i := slices.Index(list, v); i >= 0 {
		return i
	}
	return len(list)
}

// compare orders ACLs by resource, then by who and what.
func compare(a, b ACL) int {
	return cmp.Or(
		cmp.Compare(rank(ResourceTypes, a.ResourceType), rank(ResourceTypes, b.ResourceType)),
		cmp.Compare(a.Name, b.Name),
		cmp.Compare(rank([]Pattern{Literal, Prefixed}, a.Pattern), rank([]Pattern{Literal, Prefixed}, b.Pattern)),
		cmp.Compare(a.Principal, b.Principal),
		cmp.Compare(a.Host, b.Host),
		cmp.Compare(rank(Operations, a.Operation), rank(Operations, b.Operation)),
		cmp.Compare(a.Permission, b.Permission),
	)
}

// NewIndex indexes a list of ACLs; the list is copied.
func NewIndex(acls []ACL) *Index {
	x := &Index{
		acls:        slices.Clone(acls),
		resources:   map[ResourceType]*resourceIndex{},
		byPrincipal: map[string][]int32{},
		byType:      map[ResourceType]int{},
		byOperation: map[Operation]int{},
		byHost:      map[string]int{},
	}
	slices.SortStableFunc(x.acls, compare)
	lengths := map[ResourceType]map[int]bool{}
	for i := range x.acls {
		a, id := &x.acls[i], int32(i)
		ri := x.resources[a.ResourceType]
		if ri == nil {
			ri = &resourceIndex{literal: map[string][]int32{}, prefixed: map[string][]int32{}}
			x.resources[a.ResourceType] = ri
			lengths[a.ResourceType] = map[int]bool{}
		}
		if a.Pattern == Prefixed {
			ri.prefixed[a.Name] = append(ri.prefixed[a.Name], id)
			lengths[a.ResourceType][len(a.Name)] = true
		} else {
			ri.literal[a.Name] = append(ri.literal[a.Name], id)
		}
		x.byPrincipal[a.Principal] = append(x.byPrincipal[a.Principal], id)
		x.byType[a.ResourceType]++
		x.byOperation[a.Operation]++
		x.byHost[a.Host]++
		if a.Permission == Deny {
			x.denies++
		}
	}
	for t, set := range lengths {
		for n := range set {
			x.resources[t].lengths = append(x.resources[t].lengths, n)
		}
		slices.Sort(x.resources[t].lengths)
	}
	return x
}

// Principals lists the principals that the ACLs name, sorted.
func (x *Index) Principals() []string { return slices.Sorted(maps.Keys(x.byPrincipal)) }

// CountOf is the number of ACLs whose principal is the one given.
func (x *Index) CountOf(principal string) int { return len(x.byPrincipal[principal]) }

// Len is the number of ACLs.
func (x *Index) Len() int { return len(x.acls) }

// ACL gives the ACL at a position of the list, which is sorted by resource.
func (x *Index) ACL(i int32) ACL { return x.acls[i] }

// Counts gives the number of ACLs by resource type, and of denials.
func (x *Index) Counts() (byType map[ResourceType]int, denies int) {
	return maps.Clone(x.byType), x.denies
}

// OperationCounts gives the number of ACLs by operation.
func (x *Index) OperationCounts() map[Operation]int { return maps.Clone(x.byOperation) }

// HostCount is the number of ACLs limited to a machine; the host * is the ACLs without a limit.
type HostCount struct {
	Host  string `json:"host"`
	Count int    `json:"count"`
}

// MaxHosts is how many machines HostCounts tells, apart from * and the one asked for.
const MaxHosts = 8

// HostCounts tells the machines the ACLs name: * first when some ACL has no limit, then the MaxHosts most frequent
// (ties by name), and the asked machine when it is not among them. total counts the machines, * left out.
func (x *Index) HostCounts(asked string) (hosts []HostCount, total int) {
	hosts = []HostCount{}
	var named []HostCount
	for h, n := range x.byHost {
		if h == "*" {
			hosts = append(hosts, HostCount{h, n})
			continue
		}
		named = append(named, HostCount{h, n})
	}
	total = len(named)
	slices.SortFunc(named, func(a, b HostCount) int {
		if a.Count != b.Count {
			return b.Count - a.Count
		}
		return strings.Compare(a.Host, b.Host)
	})
	hosts = append(hosts, named[:min(len(named), MaxHosts)]...)
	if asked != "" && asked != "*" && !slices.ContainsFunc(hosts, func(c HostCount) bool { return c.Host == asked }) {
		if n := x.byHost[asked]; n > 0 {
			hosts = append(hosts, HostCount{asked, n})
		}
	}
	return hosts, total
}

// matching lists, in order, the ACLs that cover a resource: those on its exact
// name, on the wildcard name, and on a prefix of it.
func (x *Index) matching(t ResourceType, name string) []int32 {
	ri := x.resources[t]
	if ri == nil {
		return nil
	}
	out := slices.Clone(ri.literal[name])
	if name != Wildcard {
		out = append(out, ri.literal[Wildcard]...)
	}
	for _, n := range ri.lengths {
		if n > len(name) {
			break
		}
		out = append(out, ri.prefixed[name[:n]]...)
	}
	slices.Sort(out)
	return out
}

// PrincipalAccess is what the ACLs make of one principal on a resource,
// whether they name it or everyone.
type PrincipalAccess struct {
	Principal string `json:"principal"`
	// Super says that super.users names it: its rights do not come from the
	// ACLs. Absent otherwise, or when the super users are not known.
	Super  bool    `json:"super,omitempty"`
	Rights []Right `json:"rights"`
}

// ResourceAccess answers who may do what on a resource.
type ResourceAccess struct {
	ResourceType ResourceType `json:"resource_type"`
	Name         string       `json:"name"`
	// ACLs counts those that cover the resource.
	ACLs int `json:"acls"`
	// NoACL says that none does: the resource then follows
	// allow.everyone.if.no.acl.found, and Fallback says what that is.
	NoACL    bool     `json:"no_acl"`
	Fallback Fallback `json:"fallback,omitempty"`
	// Principals are those that an ACL which covers the resource names, the
	// principal * (everyone) first, then by name.
	Principals []PrincipalAccess `json:"principals"`
}

// Resource answers who may do what on a resource: every principal that an ACL
// covering it names, with the effect on each operation and the ACLs that
// decide it. What the ACLs of everyone (User:*) say counts for each principal.
func (x *Index) Resource(t ResourceType, name string, s Settings) ResourceAccess {
	ids := x.matching(t, name)
	out := ResourceAccess{ResourceType: t, Name: name, ACLs: len(ids), Principals: []PrincipalAccess{}}
	if len(ids) == 0 {
		out.NoACL, out.Fallback = true, s.Fallback()
		return out
	}
	by := map[string][]ACL{}
	for _, id := range ids {
		a := x.acls[id]
		by[a.Principal] = append(by[a.Principal], a)
	}
	principals := make([]string, 0, len(by))
	for p := range by {
		principals = append(principals, p)
	}
	slices.SortFunc(principals, func(a, b string) int {
		if (a == WildcardPrincipal) != (b == WildcardPrincipal) {
			if a == WildcardPrincipal {
				return -1
			}
			return 1
		}
		return cmp.Compare(a, b)
	})
	for _, p := range principals {
		apply := by[p]
		if p != WildcardPrincipal {
			apply = slices.Concat(apply, by[WildcardPrincipal])
		}
		if rights := rightsOf(t, apply); len(rights) > 0 {
			out.Principals = append(out.Principals, PrincipalAccess{Principal: p, Super: s.is(p), Rights: rights})
		}
	}
	return out
}

// Names are the topics and the groups of the cluster, sorted: what a prefix
// or a wildcard covers.
type Names struct {
	Topics, Groups []string
}

// Coverage counts what a pattern covers among the topics or the groups that
// exist, with a few of their names.
type Coverage struct {
	Count  int      `json:"count"`
	Sample []string `json:"sample"`
}

// SampleSize bounds the names given with a coverage.
const SampleSize = 5

// span gives the positions [lo, hi) in a sorted list of the names that a
// pattern reaches.
func span(names []string, p Pattern, name string) (lo, hi int) {
	switch {
	case p != Prefixed && name == Wildcard:
		return 0, len(names)
	case p != Prefixed:
		if i, ok := slices.BinarySearch(names, name); ok {
			return i, i + 1
		}
		return 0, 0
	}
	lo = sort.SearchStrings(names, name)
	return lo, lo + sort.Search(len(names)-lo, func(i int) bool { return !strings.HasPrefix(names[lo+i], name) })
}

// join merges spans into sorted spans that do not touch.
func join(spans [][2]int) [][2]int {
	slices.SortFunc(spans, func(x, y [2]int) int { return cmp.Compare(x[0], y[0]) })
	var out [][2]int
	for _, s := range spans {
		if n := len(out); n > 0 && s[0] <= out[n-1][1] {
			out[n-1][1] = max(out[n-1][1], s[1])
		} else {
			out = append(out, s)
		}
	}
	return out
}

// both keeps what two lists of sorted spans that do not touch have in common.
func both(a, b [][2]int) [][2]int {
	var out [][2]int
	for i, j := 0, 0; i < len(a) && j < len(b); {
		if lo, hi := max(a[i][0], b[j][0]), min(a[i][1], b[j][1]); lo < hi {
			out = append(out, [2]int{lo, hi})
		}
		if a[i][1] < b[j][1] {
			i++
		} else {
			j++
		}
	}
	return out
}

// cover counts the names that a pattern reaches, less those where every
// operation in ops is refused from every host by the denials in cuts, each
// operation by one of them or the same. A name where one operation remains is
// still covered; with no operation, nothing is taken away.
func cover(names []string, p Pattern, name string, ops []Operation, cuts []ACL) Coverage {
	lo, hi := span(names, p, name)
	var gone [][2]int
	for i, op := range ops {
		var refused [][2]int
		for _, c := range cuts {
			if c.Host != Wildcard || !applies(c, op) {
				continue
			}
			a, b := span(names, c.Pattern, c.Name)
			if a, b = max(a, lo), min(b, hi); a < b {
				refused = append(refused, [2]int{a, b})
			}
		}
		if refused = join(refused); i > 0 {
			refused = both(gone, refused)
		}
		if gone = refused; len(gone) == 0 {
			break
		}
	}
	out := Coverage{Sample: []string{}}
	keep := func(a, b int) {
		out.Count += b - a
		for i := a; i < b && len(out.Sample) < SampleSize; i++ {
			out.Sample = append(out.Sample, names[i])
		}
	}
	pos := lo
	for _, g := range gone {
		if g[0] > pos {
			keep(pos, g[0])
		}
		pos = max(pos, g[1])
	}
	keep(pos, hi)
	return out
}

// MaxDenials bounds the denials given with a pattern.
const MaxDenials = 10

// PatternAccess is what the ACLs that name a principal (or everyone) make of it
// on one resource pattern. Covers counts the topics or groups of the cluster
// that a prefix or a wildcard reaches, less those where the denials of other
// patterns refuse every operation that it allows, those that it implies
// included (Read allows Describe); it is nil for the other types.
//
// A pattern that names one resource has the rights that Authorize gives on it,
// a denial of another pattern included. A prefix or a wildcard keeps what it
// allows, and DeniedBy lists the denials of other patterns that cut into it:
// they overlap what it reaches and refuse an operation that it allows. A name
// where another operation stays allowed is still covered, the denial being
// named all the same. For a single resource they are those that cover it and
// refuse an operation that its own ACLs allow. DeniedTotal counts them all,
// DeniedBy gives the first MaxDenials.
type PatternAccess struct {
	ResourceType ResourceType `json:"resource_type"`
	Pattern      Pattern      `json:"pattern"`
	Name         string       `json:"name"`
	Rights       []Right      `json:"rights"`
	Covers       *Coverage    `json:"covers,omitempty"`
	DeniedBy     []ACL        `json:"denied_by,omitempty"`
	DeniedTotal  int          `json:"denied_total,omitempty"`
}

// PrincipalReport answers what a principal may do.
type PrincipalReport struct {
	Principal string `json:"principal"`
	// SuperUser is nil when super.users is not known.
	SuperUser *bool           `json:"super_user"`
	Patterns  []PatternAccess `json:"patterns"`
}

// overlaps says whether two patterns of the same type of resource reach a
// resource in common.
func overlaps(p1 Pattern, n1 string, p2 Pattern, n2 string) bool {
	switch {
	case p1 != Prefixed && n1 == Wildcard, p2 != Prefixed && n2 == Wildcard:
		return true
	case p1 != Prefixed && p2 != Prefixed:
		return n1 == n2
	case p1 != Prefixed:
		return strings.HasPrefix(n1, n2)
	case p2 != Prefixed:
		return strings.HasPrefix(n2, n1)
	}
	return strings.HasPrefix(n1, n2) || strings.HasPrefix(n2, n1)
}

// allowedOps lists the operations that rights allow, from every host or from some.
func allowedOps(own []Right) []Operation {
	var allowed []Operation
	for _, r := range own {
		if r.Effect == EffectAllow || slices.ContainsFunc(r.Hosts, func(h HostEffect) bool { return h.Effect == EffectAllow }) {
			allowed = append(allowed, r.Operation)
		}
	}
	return allowed
}

// cutsInto lists, among the denials, those of another pattern that overlap a
// pattern and refuse an operation that its own rights allow (allowed).
func cutsInto(t ResourceType, p Pattern, name string, allowed []Operation, denials []ACL) []ACL {
	var out []ACL
	for _, d := range denials {
		if d.ResourceType != t || (d.Pattern == p && d.Name == name) || !overlaps(p, name, d.Pattern, d.Name) {
			continue
		}
		if slices.ContainsFunc(allowed, func(op Operation) bool { return applies(d, op) }) {
			out = append(out, d)
		}
	}
	return out
}

// Principal answers what a principal may do: every resource pattern that an
// ACL on it or on everyone reaches, with the effect on each operation, and
// what a prefix or a wildcard of topics or groups covers in names. A denial
// wins across patterns, as in Authorize (see PatternAccess).
func (x *Index) Principal(principal string, names Names, s Settings) PrincipalReport {
	out := PrincipalReport{Principal: principal, SuperUser: s.SuperUser(principal), Patterns: []PatternAccess{}}
	ids := x.byPrincipal[principal]
	if principal != WildcardPrincipal {
		ids = append(slices.Clone(ids), x.byPrincipal[WildcardPrincipal]...)
		slices.Sort(ids)
	}
	type key struct {
		t       ResourceType
		pattern Pattern
		name    string
	}
	by := map[key][]ACL{}
	var order []key
	mine := make([]ACL, 0, len(ids))
	for _, id := range ids {
		a := x.acls[id]
		mine = append(mine, a)
		k := key{a.ResourceType, a.Pattern, a.Name}
		if _, ok := by[k]; !ok {
			order = append(order, k)
		}
		by[k] = append(by[k], a)
	}
	// What the ACLs of the principal and of everyone make of a resource is worked
	// out among themselves, whichever pattern names it.
	among := NewIndex(mine)
	var denials []ACL
	for _, a := range among.acls {
		if a.Permission == Deny {
			denials = append(denials, a)
		}
	}
	for _, k := range order { // the order of the index: by resource
		pa := PatternAccess{ResourceType: k.t, Pattern: k.pattern, Name: k.name, Rights: rightsOf(k.t, by[k])}
		if len(pa.Rights) == 0 {
			continue
		}
		allowed := allowedOps(pa.Rights)
		cuts := cutsInto(k.t, k.pattern, k.name, allowed, denials)
		reaches := k.pattern == Prefixed || k.name == Wildcard // more than one resource
		if !reaches {
			// The operations that its own ACLs name, with the effect that Authorize gives them.
			covering := among.matching(k.t, k.name)
			acls := make([]ACL, len(covering))
			for i, id := range covering {
				acls[i] = among.acls[id]
			}
			for i, r := range pa.Rights {
				pa.Rights[i], _ = rightFor(r.Operation, acls)
			}
		}
		if pa.DeniedTotal = len(cuts); pa.DeniedTotal > 0 {
			pa.DeniedBy = cuts[:min(len(cuts), MaxDenials)]
		}
		// Only a prefix or a wildcard loses names to denials, and only those where
		// they refuse everything it allows: where a right remains the name is still
		// covered, the denials being named in DeniedBy. A single resource shows them
		// in its rights.
		var lose []Operation
		if reaches {
			lose = allowed
		}
		switch k.t {
		case Topic:
			c := cover(names.Topics, k.pattern, k.name, lose, cuts)
			pa.Covers = &c
		case Group:
			c := cover(names.Groups, k.pattern, k.name, lose, cuts)
			pa.Covers = &c
		}
		out.Patterns = append(out.Patterns, pa)
	}
	return out
}

// Filter selects ACLs. Every field is optional.
type Filter struct {
	// Principal keeps the ACLs whose principal contains it, case aside.
	Principal string
	// Types keeps the resource types listed.
	Types []ResourceType
	// Name keeps the ACLs whose resource name contains it, case aside; with
	// Covering, the ACLs that cover a resource of that name instead (exact
	// name, wildcard or prefix), among the types given or all of them.
	Name     string
	Covering bool
	// Operations and Permission keep those listed.
	Operations []Operation
	Permission Permission
	// Account keeps the ACLs of that principal alone, to the letter.
	Account string
	// Exact keeps the ACLs of that resource name and pattern alone, to the letter.
	Exact *RowKey
	// Text keeps the ACLs whose principal or resource name contains it, case aside.
	Text string
	// Everyone keeps the ACLs of User:*.
	Everyone bool
	// Host keeps the ACLs limited to that machine, to the letter; * keeps those without a limit.
	Host string
	// HostText keeps the ACLs whose machine contains it, case aside.
	HostText string
}

// Choosy says whether the filter may leave an ACL out.
func (f Filter) Choosy() bool {
	return f.Principal != "" || f.Name != "" || len(f.Types) > 0 || len(f.Operations) > 0 || f.Permission != "" ||
		f.Account != "" || f.Exact != nil || f.Text != "" || f.Everyone || f.Host != "" || f.HostText != ""
}

// Select lists the positions of the ACLs a filter keeps, in the order of the list.
func (x *Index) Select(f Filter) []int32 {
	var pool []int32
	if f.Covering && f.Name != "" {
		types := f.Types
		if len(types) == 0 {
			types = ResourceTypes
		}
		for _, t := range types {
			pool = append(pool, x.matching(t, f.Name)...)
		}
		slices.Sort(pool)
	}
	principal, name, text, hostText := strings.ToLower(f.Principal), strings.ToLower(f.Name), strings.ToLower(f.Text), strings.ToLower(f.HostText)
	keep := func(a *ACL) bool {
		return (principal == "" || strings.Contains(strings.ToLower(a.Principal), principal)) &&
			(len(f.Types) == 0 || slices.Contains(f.Types, a.ResourceType)) &&
			(f.Covering || name == "" || strings.Contains(strings.ToLower(a.Name), name)) &&
			(len(f.Operations) == 0 || slices.Contains(f.Operations, a.Operation)) &&
			(f.Permission == "" || f.Permission == a.Permission) &&
			(f.Account == "" || a.Principal == f.Account) &&
			(f.Exact == nil || a.Pattern == f.Exact.Pattern && a.Name == f.Exact.Name) &&
			(!f.Everyone || a.Principal == WildcardPrincipal) &&
			(f.Host == "" || a.Host == f.Host) &&
			(hostText == "" || strings.Contains(strings.ToLower(a.Host), hostText)) &&
			(text == "" || strings.Contains(strings.ToLower(a.Principal), text) || strings.Contains(strings.ToLower(a.Name), text))
	}
	out := []int32{}
	if f.Covering && f.Name != "" {
		for _, id := range pool {
			if keep(&x.acls[id]) {
				out = append(out, id)
			}
		}
		return out
	}
	for i := range x.acls {
		if keep(&x.acls[i]) {
			out = append(out, int32(i))
		}
	}
	return out
}

// Digest fingerprints the list: it changes when an ACL is added or removed.
func (x *Index) Digest() string {
	h := sha256.New()
	for _, a := range x.acls {
		fmt.Fprintf(h, "%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%s\n", a.ResourceType, a.Pattern, a.Name, a.Principal, a.Host, a.Operation, a.Permission)
	}
	return hex.EncodeToString(h.Sum(nil))
}
