package security

import (
	"cmp"
	"maps"
	"slices"
)

// AccountKind is what an account can do at most.
type AccountKind string

// The kinds, from the widest: an account is of the first that is true of it.
const (
	KindAdmin      AccountKind = "admin"      // a super user, or holds the cluster
	KindEverywhere AccountKind = "everywhere" // reads or writes the topic *
	KindWrite      AccountKind = "write"
	KindRead       AccountKind = "read"
	KindGroup      AccountKind = "group"  // a consumer group and no topic
	KindOther      AccountKind = "other"  // Describe, Create, Delete, a transactional id…
	KindDenied     AccountKind = "denied" // nothing but what is refused
	KindNone       AccountKind = "none"   // no ACL names it
)

var accountKinds = []AccountKind{KindAdmin, KindEverywhere, KindWrite, KindRead, KindGroup, KindOther, KindDenied, KindNone}

// MaxAccounts bounds the accounts a screen is given.
const MaxAccounts = 500

// AccountRightsQuery is what AccountRights reads besides the ACLs.
type AccountRightsQuery struct {
	TopicRightsQuery
	// Users are the SCRAM accounts, when UsersRead says that they were read.
	Users     []SCRAMUser
	UsersRead bool
}

// Everywhere is what an account can do by an ACL on the topic *.
type Everywhere struct {
	Read  *Reach `json:"read,omitempty"`
	Write *Reach `json:"write,omitempty"`
}

// Reach counts the topics an ACL on * leaves to an account, and those that a
// denial takes from it.
type Reach struct {
	Topics *int      `json:"topics,omitempty"`
	Except *Coverage `json:"except,omitempty"`
	HostScope
}

// Account is what an account holds in its own name: what everyone is given does
// not count here, what everyone is refused does.
type Account struct {
	Principal string      `json:"principal"`
	Kind      AccountKind `json:"kind"`
	// ACLs name it, ACLsKept pass the filters, Denies are refusals.
	ACLs     int `json:"acls"`
	ACLsKept int `json:"acls_kept"`
	Denies   int `json:"denies"`
	// Writes and Reads are the rows of topics it writes and reads.
	Writes     []RowKey `json:"writes"`
	WritesMore int      `json:"writes_more,omitempty"`
	Reads      []RowKey `json:"reads"`
	ReadsMore  int      `json:"reads_more,omitempty"`
	// Other are the operations it holds besides reading and writing, Refused
	// those that its ACLs deny.
	Other      []Operation `json:"other"`
	Refused    []Operation `json:"refused"`
	Everywhere *Everywhere `json:"everywhere,omitempty"`
	// SuperUser is absent when the super users are not known.
	SuperUser *bool `json:"super_user,omitempty"`
	// SCRAM lists the mechanisms, empty without a SCRAM account of that name,
	// null when the accounts were not read.
	SCRAM []string `json:"scram"`
	// allWrites and allReads are Writes and Reads before the cut.
	allWrites, allReads []RowKey
}

// holds is what the ACLs of one account give it.
type holds struct {
	own []ACL
	// among are its ACLs and the denials of everyone.
	among  []ACL
	byType map[ResourceType][]ACL
}

// left says whether an operation of an ACL of the account is left to it on some
// name of its pattern, existing or not.
func (h holds) left(op Operation, a ACL, super bool) bool {
	acls := h.byType[a.ResourceType]
	return read(op, acls, probes(RowKey{a.Pattern, a.Name}, acls), super).permitted > 0
}

// kept gives the operations that an allowing ACL of the account still gives: All
// stays whole only when no denial takes one of its operations.
func (h holds) kept(a ACL, super bool) []Operation {
	var out []Operation
	if a.Operation == All {
		for _, op := range Supported(a.ResourceType) {
			if h.left(op, a, super) {
				out = append(out, op)
			}
		}
		if len(out) == len(Supported(a.ResourceType)) {
			return []Operation{All}
		}
		return out
	}
	if h.left(a.Operation, a, super) {
		return []Operation{a.Operation}
	}
	// A denial leaves what the operation implies.
	for _, op := range Supported(a.ResourceType) {
		if applies(a, op) && h.left(op, a, super) {
			out = append(out, op)
		}
	}
	return out
}

// AccountRights lists every account that an ACL, a SCRAM credential or
// super.users names, the widest first: all of them, ShownAccounts cuts.
func (x *Index) AccountRights(q AccountRightsQuery) []Account {
	return x.accountRights(q, nil)
}

// EveryoneRights is the line of what User:* is given, judged as any account is;
// nil when no ACL names it.
func (x *Index) EveryoneRights(q AccountRightsQuery) *Account {
	if len(x.byPrincipal[WildcardPrincipal]) == 0 {
		return nil
	}
	return &x.accountRights(q, []string{WildcardPrincipal})[0]
}

// accountRights judges the principals asked, or every one that is named.
func (x *Index) accountRights(q AccountRightsQuery, only []string) []Account {
	scram := map[string][]string{}
	for _, u := range q.Users {
		m := []string{}
		for _, c := range u.Mechanisms {
			m = append(m, c.Mechanism)
		}
		scram[Principal(u.Name)] = m
	}
	names := map[string]bool{}
	for p := range x.byPrincipal {
		names[p] = true
	}
	for p := range scram {
		names[p] = true
	}
	if q.Settings.SuperUsersKnown {
		for _, p := range q.Settings.SuperUsers {
			names[p] = true
		}
	}
	delete(names, WildcardPrincipal)
	if only != nil {
		clear(names)
		for _, p := range only {
			names[p] = true
		}
	}

	// The ACLs of each row by principal: an account reads its own and the refusals of everyone, not the whole row.
	type rowACLs struct {
		by      map[string][]ACL
		refused []ACL
	}
	rows := map[RowKey]rowACLs{}
	var everyone []ACL
	rowsOf := map[string][]RowKey{}
	for k, acls := range x.topicRows() {
		row := rowACLs{by: map[string][]ACL{}}
		for _, a := range acls {
			row.by[a.Principal] = append(row.by[a.Principal], a)
			if a.Principal == WildcardPrincipal && a.Permission == Deny {
				row.refused = append(row.refused, a)
			}
			if a.Permission == Allow && !slices.Contains(rowsOf[a.Principal], k) {
				rowsOf[a.Principal] = append(rowsOf[a.Principal], k)
			}
		}
		rows[k] = row
	}
	for _, a := range x.acls {
		if a.Principal == WildcardPrincipal && a.Permission == Deny {
			everyone = append(everyone, a)
		}
	}
	star := rows[RowKey{Literal, Wildcard}]

	out := make([]Account, 0, len(names))
	for _, p := range slices.Sorted(maps.Keys(names)) {
		h := holds{byType: map[ResourceType][]ACL{}}
		for _, id := range x.byPrincipal[p] {
			h.own = append(h.own, x.acls[id])
		}
		h.among = slices.Concat(h.own, everyone)
		slices.SortFunc(h.among, compare)
		// The refusals of everyone are already its own.
		h.among = slices.Compact(h.among)
		for _, a := range h.among {
			h.byType[a.ResourceType] = append(h.byType[a.ResourceType], a)
		}
		a := Account{Principal: p, ACLs: len(h.own), Writes: []RowKey{}, Reads: []RowKey{}, Other: []Operation{}, Refused: []Operation{},
			SuperUser: q.Settings.SuperUser(p)}
		if q.UsersRead {
			a.SCRAM = append([]string{}, scram[p]...)
		}
		// No denial holds against a super user.
		super := q.Settings.is(p)
		var group, held, admin bool
		for _, c := range h.own {
			if q.Keep == nil || q.Keep(c) {
				a.ACLsKept++
			}
			if c.Permission == Deny {
				a.Denies++
				if !super {
					a.Refused = append(a.Refused, c.Operation)
				}
				continue
			}
			if c.ResourceType == Cluster {
				for _, op := range []Operation{Alter, AlterConfigs, ClusterAction} {
					admin = admin || applies(c, op) && h.left(op, c, super)
				}
			}
			for _, op := range h.kept(c, super) {
				held = true
				group = group || c.ResourceType == Group
				// Reading and writing are told by the rows of topics, or by the kind.
				if op != Read && op != Write {
					a.Other = append(a.Other, op)
				}
			}
		}
		keys := rowsOf[p]
		slices.SortFunc(keys, func(a, b RowKey) int {
			return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Pattern, b.Pattern))
		})
		for _, k := range keys {
			if k.Pattern == Literal && slices.Contains(q.Internal, k.Name) {
				continue
			}
			row := rows[k]
			among := h.byType[Topic]
			if k != (RowKey{Literal, Wildcard}) {
				among = slices.Concat(row.by[p], row.refused, star.by[p], star.refused)
				slices.SortFunc(among, compare)
				among = slices.Compact(among)
			}
			trial := probes(k, among)
			// Only what an ACL of the row gives puts the row under the account.
			given := func(op Operation) bool {
				return slices.ContainsFunc(row.by[p], func(c ACL) bool { return c.Permission == Allow && applies(c, op) }) &&
					read(op, among, trial, super).permitted > 0
			}
			if given(Write) {
				a.Writes = append(a.Writes, k)
			}
			if given(Read) {
				a.Reads = append(a.Reads, k)
			}
		}
		a.Everywhere = everywhere(h, q.TopicRightsQuery, super)
		switch {
		case admin || super:
			a.Kind = KindAdmin
		case a.Everywhere != nil:
			a.Kind = KindEverywhere
		case len(a.Writes) > 0:
			a.Kind = KindWrite
		case len(a.Reads) > 0:
			a.Kind = KindRead
		case group:
			a.Kind = KindGroup
		case held:
			a.Kind = KindOther
		case len(h.own) > 0:
			a.Kind = KindDenied
		default:
			a.Kind = KindNone
		}
		order := func(a, b Operation) int { return cmp.Compare(rank(Operations, a), rank(Operations, b)) }
		slices.SortFunc(a.Other, order)
		slices.SortFunc(a.Refused, order)
		a.Other, a.Refused = slices.Compact(a.Other), slices.Compact(a.Refused)
		a.allWrites, a.allReads = a.Writes, a.Reads
		if n := len(a.Writes) - SampleSize; n > 0 {
			a.Writes, a.WritesMore = a.Writes[:SampleSize], n
		}
		if n := len(a.Reads) - SampleSize; n > 0 {
			a.Reads, a.ReadsMore = a.Reads[:SampleSize], n
		}
		out = append(out, a)
	}
	slices.SortStableFunc(out, func(a, b Account) int { return cmp.Compare(rank(accountKinds, a.Kind), rank(accountKinds, b.Kind)) })
	return out
}

// everywhere judges the ACLs of the account on the topic *, nil when it has
// none that leaves it anything.
func everywhere(h holds, q TopicRightsQuery, super bool) *Everywhere {
	acls := h.byType[Topic]
	of := func(op Operation) *Reach {
		onStar := func(a ACL) bool { return a.Pattern != Prefixed && a.Name == Wildcard }
		if !slices.ContainsFunc(acls, func(a ACL) bool { return a.Permission == Allow && onStar(a) && applies(a, op) }) {
			return nil
		}
		// The grant of * against every denial: when it leaves no name, the account holds nothing by it.
		alone := slices.DeleteFunc(slices.Clone(acls), func(a ACL) bool { return a.Permission == Allow && !onStar(a) })
		if read(op, alone, probes(RowKey{Literal, Wildcard}, alone), super).permitted == 0 {
			return nil
		}
		if !q.Topology || len(q.Topics) == 0 {
			r := read(op, acls, probes(RowKey{Literal, Wildcard}, acls), super)
			out := &Reach{HostScope: r.scope}
			if q.Topology {
				out.Topics = new(int)
			}
			return out
		}
		r := read(op, acls, q.Topics, super)
		if r.permitted == 0 && q.AllTopics {
			return nil
		}
		var except []string
		pos := 0
		for _, s := range r.spans {
			except = append(except, q.Topics[pos:s[0]]...)
			pos = s[1]
		}
		except = append(except, q.Topics[pos:]...)
		out := &Reach{Topics: &r.permitted, HostScope: r.scope}
		if len(except) > 0 {
			out.Except = namesCoverage(except)
		}
		return out
	}
	r, w := of(Read), of(Write)
	if r == nil && w == nil {
		return nil
	}
	return &Everywhere{Read: r, Write: w}
}

// ShownAccounts keeps, of all the accounts, those that the filters choose when
// there are filters, up to MaxAccounts, and counts the rest.
func ShownAccounts(all []Account, filtered bool) (shown []Account, more int) {
	shown = []Account{}
	for _, a := range all {
		if !filtered || a.ACLsKept > 0 {
			shown = append(shown, a)
		}
	}
	if n := len(shown) - MaxAccounts; n > 0 {
		shown, more = shown[:MaxAccounts], n
	}
	return shown, more
}
