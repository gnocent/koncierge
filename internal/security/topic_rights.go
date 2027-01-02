package security

import (
	"cmp"
	"maps"
	"slices"
	"sort"
	"strings"
)

// A screen shows that many rows, and that many accounts on a side of a row.
const (
	MaxTopicRows = 48
	MaxParties   = 60
	// MaxPartyACLs bounds the deciding ACLs of an account: * and everyone can bring hundreds.
	MaxPartyACLs = MaxDenials
)

// RowKey names a row.
type RowKey struct {
	Pattern Pattern `json:"pattern"`
	Name    string  `json:"name"`
}

// TopicRightsQuery is what TopicRights reads besides the ACLs.
type TopicRightsQuery struct {
	// Topology says that the topics were read. Without it nothing about them is
	// counted.
	Topology bool
	// Topics are the topics of the cluster, the internal ones aside, sorted.
	Topics []string
	// Internal are the internal topics: never counted nor named.
	Internal []string
	Settings Settings
	// AllTopics says that no topic is hidden from Koncierge: without it, a name
	// without a topic cannot be told gone.
	AllTopics bool
	// Keep chooses the rows, those with an ACL it keeps: never what is made of
	// them.
	Keep func(ACL) bool
	// Row asks for that row alone, with all its accounts.
	Row *RowKey
}

// TopicRights is who may write and read what, topic resource by topic resource.
type TopicRights struct {
	Topology bool       `json:"topology"`
	Rows     []TopicRow `json:"rows"`
	// RowsMore counts what the cap leaves out.
	RowsMore *MoreRows `json:"rows_more,omitempty"`
	// Uncovered are the topics that no ACL covers, * included; StarOnly those
	// that only the ACLs of * cover; Gone the exact names without a topic. Each
	// is absent when it cannot be known.
	Uncovered *Coverage `json:"uncovered,omitempty"`
	StarOnly  *Coverage `json:"star_only,omitempty"`
	Gone      *Coverage `json:"gone,omitempty"`
}

// MoreRows counts the rows not given, and their topics.
type MoreRows struct {
	Rows   int  `json:"rows"`
	Topics *int `json:"topics,omitempty"`
}

// RowRight is what everyone may do on a row.
type RowRight struct {
	Topics *int `json:"topics,omitempty"`
	HostScope
}

// Everyone is what User:* is given by the ACLs of a row.
type Everyone struct {
	Read  *RowRight `json:"read,omitempty"`
	Write *RowRight `json:"write,omitempty"`
}

// TopicRow is a root prefix (one that no other prefix holds), an exact name
// outside every prefix, or *.
type TopicRow struct {
	Pattern Pattern `json:"pattern"`
	Name    string  `json:"name"`
	// Topics counts the topics covered, absent when the topics were not read.
	Topics *int     `json:"topics,omitempty"`
	Sample []string `json:"sample,omitempty"`
	// ACLs counts those on the row's pattern and on the patterns it holds.
	ACLs int `json:"acls"`
	// Writers and Readers are the accounts that an ACL of the row names for the
	// operation: the denied first, then those permitted on a part of the row.
	Writers     []Party   `json:"writers"`
	Readers     []Party   `json:"readers"`
	WritersMore int       `json:"writers_more,omitempty"`
	ReadersMore int       `json:"readers_more,omitempty"`
	Everyone    *Everyone `json:"everyone,omitempty"`
	// Refused are the refusals of the row that no account of it shows.
	Refused []Refusal `json:"refused,omitempty"`
}

// HostScope says from which machines a right holds, all of them when empty.
type HostScope struct {
	OnlyFrom   []string `json:"only_from,omitempty"`
	ExceptFrom []string `json:"except_from,omitempty"`
	// ByHost says that it changes from a topic to another.
	ByHost bool `json:"by_host,omitempty"`
}

// Party is what every ACL, those of * and of everyone included, makes of an
// account on a row. It is denied when no topic is left to it from any machine.
type Party struct {
	Principal string `json:"principal"`
	Effect    Effect `json:"effect"`
	// Topics counts those of the row it is permitted on.
	Topics *int `json:"topics,omitempty"`
	// ACLs are those that decide, none for a super user; ACLsTotal counts them all.
	ACLs      []ACL `json:"acls"`
	ACLsTotal int   `json:"acls_total"`
	// SuperUser is absent when the super users are not known.
	SuperUser *bool `json:"super_user,omitempty"`
	HostScope
}

// Refusal is an operation that the ACLs deny and that no Party tells: any but
// Read and Write, and those two when everyone is denied them.
type Refusal struct {
	Operation Operation `json:"operation"`
	Principal string    `json:"principal"`
	// Hosts is absent when the denial holds from every machine.
	Hosts []string `json:"hosts,omitempty"`
}

// reading is what the ACLs make of one operation over the names of a row.
type reading struct {
	permitted int // names permitted from some machine
	// onlyHosts counts those of them that a machine with no name is refused, and hostsOnly are the
	// machines that they name.
	onlyHosts int
	hostsOnly []string
	// exceptHosts counts those that are refused from some machines, which hostsExcept names.
	exceptHosts int
	hostsExcept []string
	scope       HostScope
	spans       [][2]int // the runs of names permitted, in order
	acls        []ACL    // those that decide, in the order of the index
}

// read works out an operation over sorted names, among the ACLs that name the
// account or everyone. The names between two bounds of the patterns are covered
// by the same ACLs: each such run is judged once, whatever its length.
func read(op Operation, acls []ACL, names []string, super bool) reading {
	type reach struct {
		lo, hi int
		acl    ACL
	}
	var reaches []reach
	bounds := []int{0, len(names)}
	for _, a := range acls {
		if !applies(a, op) {
			continue
		}
		if lo, hi := span(names, a.Pattern, a.Name); lo < hi {
			reaches = append(reaches, reach{lo, hi, a})
			bounds = append(bounds, lo, hi)
		}
	}
	slices.SortStableFunc(reaches, func(a, b reach) int { return cmp.Compare(a.lo, b.lo) })
	slices.Sort(bounds)
	bounds = slices.Compact(bounds)
	var out reading
	var active []reach
	var first *HostScope
	next := 0
	for i := 0; i+1 < len(bounds); i++ {
		lo := bounds[i]
		active = slices.DeleteFunc(active, func(r reach) bool { return r.hi <= lo })
		for ; next < len(reaches) && reaches[next].lo <= lo; next++ {
			active = append(active, reaches[next])
		}
		apply := make([]ACL, len(active))
		for j, r := range active {
			apply[j] = r.acl
		}
		right, ok := rightFor(op, apply)
		out.acls = append(out.acls, right.ACLs...)
		var scope HostScope
		switch {
		case super:
		case !ok:
			continue
		case right.Effect == EffectAllow:
			for _, h := range right.Hosts {
				scope.ExceptFrom = append(scope.ExceptFrom, h.Host)
			}
		default:
			for _, h := range right.Hosts {
				if h.Effect == EffectAllow {
					scope.OnlyFrom = append(scope.OnlyFrom, h.Host)
				}
			}
			if scope.OnlyFrom == nil {
				continue
			}
		}
		out.permitted += bounds[i+1] - lo
		if !super && right.Effect != EffectAllow {
			out.onlyHosts += bounds[i+1] - lo
			out.hostsOnly = append(out.hostsOnly, scope.OnlyFrom...)
		}
		if len(scope.ExceptFrom) > 0 {
			out.exceptHosts += bounds[i+1] - lo
			out.hostsExcept = append(out.hostsExcept, scope.ExceptFrom...)
		}
		out.spans = append(out.spans, [2]int{lo, bounds[i+1]})
		if first == nil {
			first = &scope
		} else if !slices.Equal(first.OnlyFrom, scope.OnlyFrom) || !slices.Equal(first.ExceptFrom, scope.ExceptFrom) {
			out.scope.ByHost = true
		}
	}
	if first != nil && !out.scope.ByHost {
		out.scope = *first
	}
	slices.Sort(out.hostsOnly)
	out.hostsOnly = slices.Compact(out.hostsOnly)
	slices.Sort(out.hostsExcept)
	out.hostsExcept = slices.Compact(out.hostsExcept)
	slices.SortFunc(out.acls, compare)
	out.acls = slices.Compact(out.acls)
	if out.acls == nil {
		out.acls = []ACL{}
	}
	return out
}

// probes stand for the topics of a row when it has none to judge: the name of
// an exact row; for a prefix or *, a name that no exact ACL has and every name
// that an ACL gives under it.
func probes(k RowKey, acls []ACL) []string {
	if k.Pattern == Literal && k.Name != Wildcard {
		return []string{k.Name}
	}
	prefix := k.Name
	if k.Pattern == Literal {
		prefix = ""
	}
	out := []string{prefix + "\x00"}
	for _, a := range acls {
		if a.Name != Wildcard && strings.HasPrefix(a.Name, prefix) {
			out = append(out, a.Name)
			if a.Pattern == Prefixed {
				// A name under the inner prefix that no exact ACL has.
				out = append(out, a.Name+"\x00")
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// ofPrincipal keeps, of the lists given, what names the principal or everyone.
func ofPrincipal(lists [][]ACL, principal string) []ACL {
	out := make([]ACL, 0, 8)
	for _, acls := range lists {
		for _, a := range acls {
			if a.Principal == principal || a.Principal == WildcardPrincipal {
				out = append(out, a)
			}
		}
	}
	return out
}

// parties judges the accounts that the row names for an operation. among are
// the ACLs that can cover a topic of the row.
func parties(op Operation, k RowKey, row []ACL, among [][]ACL, topics []string, known bool, s Settings) []Party {
	var named []string
	for _, a := range row {
		if a.Principal != WildcardPrincipal && applies(a, op) {
			named = append(named, a.Principal)
		}
	}
	slices.Sort(named)
	out := []Party{}
	for _, p := range slices.Compact(named) {
		acls := ofPrincipal(among, p)
		names := topics
		if len(names) == 0 {
			names = probes(k, acls)
		}
		r := read(op, acls, names, s.is(p))
		if s.is(p) {
			r.acls = []ACL{}
		}
		party := Party{Principal: p, Effect: EffectDeny, ACLs: r.acls, ACLsTotal: len(r.acls), SuperUser: s.SuperUser(p), HostScope: r.scope}
		if r.permitted > 0 {
			party.Effect = EffectAllow
		}
		if known {
			n := min(r.permitted, len(topics))
			party.Topics = &n
		}
		out = append(out, party)
	}
	rank := func(p Party) int {
		switch {
		case p.Effect == EffectDeny:
			return 0
		case known && *p.Topics < len(topics):
			return 1
		}
		return 2
	}
	slices.SortStableFunc(out, func(a, b Party) int { return cmp.Compare(rank(a), rank(b)) })
	return out
}

// grant judges everyone on an operation, nil when no ACL of the row gives it.
func grant(op Operation, k RowKey, row []ACL, among [][]ACL, topics []string, known bool) *RowRight {
	if !slices.ContainsFunc(row, func(a ACL) bool {
		return a.Principal == WildcardPrincipal && a.Permission == Allow && applies(a, op)
	}) {
		return nil
	}
	acls := ofPrincipal(among, WildcardPrincipal)
	names := topics
	if len(names) == 0 {
		names = probes(k, acls)
	}
	r := read(op, acls, names, false)
	if r.permitted == 0 {
		return nil
	}
	g := &RowRight{HostScope: r.scope}
	if known {
		n := min(r.permitted, len(topics))
		g.Topics = &n
	}
	return g
}

// urgency ranks the rows: a denial or a right of everyone, then a right on a
// part of the row.
func urgency(r TopicRow, acls []ACL, s Settings) int {
	// A denial of * may refuse an account on a row that holds none.
	denied := func(p Party) bool { return p.Effect == EffectDeny }
	if r.Everyone != nil || slices.ContainsFunc(acls, func(a ACL) bool { return a.Permission == Deny && !s.is(a.Principal) }) ||
		slices.ContainsFunc(r.Writers, denied) || slices.ContainsFunc(r.Readers, denied) {
		return 0
	}
	part := func(p Party) bool { return r.Topics != nil && *p.Topics < *r.Topics }
	if slices.ContainsFunc(r.Writers, part) || slices.ContainsFunc(r.Readers, part) {
		return 1
	}
	return 2
}

// fewACLs keeps MaxPartyACLs of them, the denials first so that no cut hides one.
func fewACLs(acls []ACL) []ACL {
	if len(acls) <= MaxPartyACLs {
		return acls
	}
	allowed := func(a ACL) int {
		if a.Permission == Deny {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(acls, func(a, b ACL) int { return cmp.Compare(allowed(a), allowed(b)) })
	return acls[:MaxPartyACLs]
}

// capRows orders the rows and leaves out those past the screen, and the
// accounts past a side.
func capRows(out *TopicRights, rows map[RowKey][]ACL, s Settings, all int) {
	topics := func(r TopicRow) int {
		if r.Topics == nil {
			return 0
		}
		return *r.Topics
	}
	of := func(r TopicRow) []ACL { return rows[RowKey{r.Pattern, r.Name}] }
	slices.SortStableFunc(out.Rows, func(a, b TopicRow) int {
		return cmp.Or(cmp.Compare(urgency(a, of(a), s), urgency(b, of(b), s)), cmp.Compare(topics(b), topics(a)))
	})
	if len(out.Rows) > MaxTopicRows {
		more := &MoreRows{Rows: len(out.Rows) - MaxTopicRows}
		if out.Topology {
			// * covers the topics of every other row; the others share none.
			n := 0
			for _, r := range out.Rows[MaxTopicRows:] {
				if r.Pattern == Literal && r.Name == Wildcard {
					n = all
					break
				}
				n += topics(r)
			}
			more.Topics = &n
		}
		out.Rows, out.RowsMore = out.Rows[:MaxTopicRows], more
	}
	for i := range out.Rows {
		r := &out.Rows[i]
		for _, side := range [][]Party{r.Writers, r.Readers} {
			for j := range side {
				side[j].ACLs = fewACLs(side[j].ACLs)
			}
		}
		if n := len(r.Writers) - MaxParties; n > 0 {
			r.Writers, r.WritersMore = r.Writers[:MaxParties], n
		}
		if n := len(r.Readers) - MaxParties; n > 0 {
			r.Readers, r.ReadersMore = r.Readers[:MaxParties], n
		}
	}
}

func refusals(row []ACL, s Settings) []Refusal {
	type key struct {
		op        Operation
		principal string
	}
	hosts := map[key][]string{}
	for _, a := range row {
		// Read and Write show as the effect of each account named, everyone not being one.
		if a.Permission == Deny && !s.is(a.Principal) && (a.Principal == WildcardPrincipal || a.Operation != Read && a.Operation != Write) {
			k := key{a.Operation, a.Principal}
			hosts[k] = append(hosts[k], a.Host)
		}
	}
	var out []Refusal
	for _, k := range slices.SortedFunc(maps.Keys(hosts), func(a, b key) int {
		return cmp.Or(cmp.Compare(rank(Operations, a.op), rank(Operations, b.op)), cmp.Compare(a.principal, b.principal))
	}) {
		h := hosts[k]
		slices.Sort(h)
		h = slices.Compact(h)
		if slices.Contains(h, Wildcard) {
			h = nil
		}
		out = append(out, Refusal{Operation: k.op, Principal: k.principal, Hosts: h})
	}
	return out
}

// topicRows groups the ACLs on topics by the row that shows them.
func (x *Index) topicRows() map[RowKey][]ACL {
	ri := x.resources[Topic]
	if ri == nil {
		return nil
	}
	var roots []string
	for _, p := range slices.Sorted(maps.Keys(ri.prefixed)) {
		if n := len(roots); n == 0 || !strings.HasPrefix(p, roots[n-1]) {
			roots = append(roots, p)
		}
	}
	// The roots hold no one another: the one that holds a name is the last not after it.
	rowOf := func(a ACL) RowKey {
		if a.Pattern != Prefixed && a.Name == Wildcard {
			return RowKey{Literal, Wildcard}
		}
		i := sort.SearchStrings(roots, a.Name)
		if i < len(roots) && roots[i] == a.Name {
			return RowKey{Prefixed, a.Name}
		}
		if i > 0 && strings.HasPrefix(a.Name, roots[i-1]) {
			return RowKey{Prefixed, roots[i-1]}
		}
		return RowKey{Literal, a.Name}
	}
	rows := map[RowKey][]ACL{}
	for _, a := range x.acls {
		if a.ResourceType == Topic {
			k := rowOf(a)
			rows[k] = append(rows[k], a)
		}
	}
	return rows
}

// coverageOf counts names, with a few of them.
func namesCoverage(names []string) *Coverage {
	c := &Coverage{Count: len(names), Sample: []string{}}
	c.Sample = append(c.Sample, names[:min(len(names), SampleSize)]...)
	return c
}

// TopicRights lists the topic resources that the ACLs name.
func (x *Index) TopicRights(q TopicRightsQuery) TopicRights {
	out := TopicRights{Topology: q.Topology, Rows: []TopicRow{}}
	rows := x.topicRows()
	keys := slices.SortedFunc(maps.Keys(rows), func(a, b RowKey) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Pattern, b.Pattern))
	})
	star := rows[RowKey{Literal, Wildcard}]
	var all []ACL
	for _, a := range x.acls {
		if a.ResourceType == Topic {
			all = append(all, a)
		}
	}
	for _, k := range keys {
		if k.Pattern == Literal && slices.Contains(q.Internal, k.Name) {
			continue
		}
		if q.Row != nil && *q.Row != k || q.Keep != nil && !slices.ContainsFunc(rows[k], q.Keep) {
			continue
		}
		row := TopicRow{Pattern: k.Pattern, Name: k.Name, ACLs: len(rows[k])}
		var topics []string
		if q.Topology {
			lo, hi := span(q.Topics, k.Pattern, k.Name)
			topics = q.Topics[lo:hi]
			c := namesCoverage(topics)
			row.Topics, row.Sample = &c.Count, c.Sample
		}
		// Besides those of the row, only the ACLs of * can cover its topics: no
		// prefix holds a root, nor an exact name that has its own row. * reaches all.
		among := [][]ACL{rows[k], star}
		if k == (RowKey{Literal, Wildcard}) {
			among = [][]ACL{all}
		}
		row.Writers = parties(Write, k, rows[k], among, topics, q.Topology, q.Settings)
		row.Readers = parties(Read, k, rows[k], among, topics, q.Topology, q.Settings)
		row.Refused = refusals(rows[k], q.Settings)
		read := grant(Read, k, rows[k], among, topics, q.Topology)
		write := grant(Write, k, rows[k], among, topics, q.Topology)
		if read != nil || write != nil {
			row.Everyone = &Everyone{Read: read, Write: write}
		}
		out.Rows = append(out.Rows, row)
	}
	if q.Row == nil {
		capRows(&out, rows, q.Settings, len(q.Topics))
	}
	if !q.Topology {
		return out
	}
	var uncovered, starOnly, gone []string
	for _, n := range q.Topics {
		ids := x.matching(Topic, n)
		switch {
		case len(ids) == 0:
			uncovered = append(uncovered, n)
		case star != nil && !slices.ContainsFunc(ids, func(i int32) bool { return x.acls[i].Pattern == Prefixed || x.acls[i].Name != Wildcard }):
			starOnly = append(starOnly, n)
		}
	}
	out.Uncovered, out.StarOnly = namesCoverage(uncovered), namesCoverage(starOnly)
	if !q.AllTopics {
		return out
	}
	if ri := x.resources[Topic]; ri != nil {
		for _, n := range slices.Sorted(maps.Keys(ri.literal)) {
			if _, found := slices.BinarySearch(q.Topics, n); !found && n != Wildcard && !slices.Contains(q.Internal, n) {
				gone = append(gone, n)
			}
		}
	}
	out.Gone = namesCoverage(gone)
	return out
}
