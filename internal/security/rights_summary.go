package security

import (
	"cmp"
	"slices"
)

// Beyond is what goes round the topic rows: who holds more than them, the
// consumer groups, and (from TopicRights) the topics apart.
type Beyond struct {
	// Supers is absent when the super users are not known.
	Supers     *Coverage  `json:"supers,omitempty"`
	Admins     Coverage   `json:"admins"`
	Everywhere Coverage   `json:"everywhere"`
	Groups     GroupReach `json:"groups"`
	Uncovered  *Coverage  `json:"uncovered,omitempty"`
	StarOnly   *Coverage  `json:"star_only,omitempty"`
	Gone       *Coverage  `json:"gone,omitempty"`
}

// GroupReach counts the consumer groups that ACLs name, and the accounts that
// an ACL lets read one.
type GroupReach struct {
	Named    PatternCoverage `json:"named"`
	Accounts Coverage        `json:"accounts"`
}

// PatternCoverage counts patterns of names, with a few of them.
type PatternCoverage struct {
	Count  int      `json:"count"`
	Sample []RowKey `json:"sample"`
}

// Summary is the figures of the ACLs of a cluster, whatever the filters.
type Summary struct {
	// Accounts counts those that an ACL names, everyone aside.
	Accounts int `json:"accounts"`
	ACLs     int `json:"acls"`
	Denies   int `json:"denies"`
	// Denied are the accounts that a denial names.
	Denied   Coverage        `json:"denied"`
	Everyone EveryoneSummary `json:"everyone"`
	Fallback Fallback        `json:"fallback"`
}

// EveryoneSummary is what User:* is given.
type EveryoneSummary struct {
	// Read and Written count the topics, absent when the topics were not read;
	// Sample names a few of either.
	Read    *int     `json:"read,omitempty"`
	Written *int     `json:"written,omitempty"`
	Sample  []string `json:"sample,omitempty"`
	// ReadFrom and WrittenFrom are the machines those counts hold from, absent
	// when from every one.
	ReadFrom    *HostScope `json:"read_from,omitempty"`
	WrittenFrom *HostScope `json:"written_from,omitempty"`
	// Grants counts its allowing ACLs on any resource that a denial of everyone
	// does not take back, Describe and DescribeConfigs aside, and Operations are
	// what they leave.
	Grants int `json:"grants"`
	// Any counts all its allowing ACLs, Describe included and whatever denies:
	// with one, an account that no ACL names may still live on it.
	Any        int         `json:"any"`
	Operations []Operation `json:"operations"`
}

// few counts sorted names, with three of them.
func few(names []string, n int) Coverage {
	return Coverage{Count: len(names), Sample: append([]string{}, names[:min(len(names), n)]...)}
}

// RightsSummary counts what the screen says around its drawing: accounts are
// all those of AccountRights, rights the answer of TopicRights to the same query.
func (x *Index) RightsSummary(q TopicRightsQuery, rights TopicRights, accounts []Account) (Beyond, Summary) {
	b := Beyond{Uncovered: rights.Uncovered, StarOnly: rights.StarOnly, Gone: rights.Gone}
	var admins, everywhere []string
	for _, a := range accounts {
		super := a.SuperUser != nil && *a.SuperUser
		switch {
		case a.Kind == KindAdmin && !super:
			admins = append(admins, a.Principal)
		case a.Kind == KindEverywhere:
			everywhere = append(everywhere, a.Principal)
		}
	}
	slices.Sort(admins)
	slices.Sort(everywhere)
	b.Admins, b.Everywhere = *namesCoverage(admins), *namesCoverage(everywhere)
	if q.Settings.SuperUsersKnown {
		supers := slices.Clone(q.Settings.SuperUsers)
		slices.Sort(supers)
		b.Supers = namesCoverage(supers)
	}

	s := Summary{ACLs: x.Len(), Denies: x.denies, Fallback: q.Settings.Fallback(), Everyone: EveryoneSummary{Operations: []Operation{}}}
	var readers, denied []string
	var groups []RowKey
	for _, p := range x.Principals() {
		var reads, denies bool
		var allows []ACL
		for _, id := range x.byPrincipal[p] {
			a := x.acls[id]
			denies = denies || a.Permission == Deny
			if a.ResourceType == Group {
				if a.Name != Wildcard {
					groups = append(groups, RowKey{a.Pattern, a.Name})
				}
				allows = append(allows, a)
			}
		}
		for _, id := range x.byPrincipal[WildcardPrincipal] {
			if a := x.acls[id]; a.ResourceType == Group && a.Permission == Deny {
				allows = append(allows, a)
			}
		}
		slices.SortFunc(allows, compare)
		reads = slices.ContainsFunc(allows, func(a ACL) bool {
			return a.Principal == p && a.Permission == Allow && applies(a, Read) &&
				read(Read, allows, probes(RowKey{a.Pattern, a.Name}, allows), q.Settings.is(p)).permitted > 0
		})
		if denies {
			denied = append(denied, p)
		}
		if p == WildcardPrincipal {
			continue
		}
		s.Accounts++
		if reads {
			readers = append(readers, p)
		}
	}
	slices.SortFunc(groups, func(a, b RowKey) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Pattern, b.Pattern))
	})
	groups = slices.Compact(groups)
	b.Groups = GroupReach{Named: PatternCoverage{Count: len(groups), Sample: append([]RowKey{}, groups[:min(len(groups), SampleSize)]...)}, Accounts: *namesCoverage(readers)}
	s.Denied = few(denied, 3)

	h := holds{byType: map[ResourceType][]ACL{}}
	for _, id := range x.byPrincipal[WildcardPrincipal] {
		a := x.acls[id]
		h.byType[a.ResourceType] = append(h.byType[a.ResourceType], a)
	}
	everyone := h.byType[Topic]
	for _, id := range x.byPrincipal[WildcardPrincipal] {
		a := x.acls[id]
		if a.Permission != Allow {
			continue
		}
		s.Everyone.Any++
		if a.Operation == Describe || a.Operation == DescribeConfigs {
			continue
		}
		ops := slices.DeleteFunc(h.kept(a, false), func(op Operation) bool { return op == Describe || op == DescribeConfigs })
		if len(ops) > 0 {
			s.Everyone.Grants++
			s.Everyone.Operations = append(s.Everyone.Operations, ops...)
		}
	}
	slices.SortFunc(s.Everyone.Operations, func(a, b Operation) int { return rank(Operations, a) - rank(Operations, b) })
	s.Everyone.Operations = slices.Compact(s.Everyone.Operations)
	if q.Topology {
		var named []string
		count := func(op Operation) (*int, *HostScope) {
			r := read(op, everyone, q.Topics, false)
			for _, sp := range r.spans {
				named = append(named, q.Topics[sp[0]:sp[1]]...)
			}
			if r.scope.OnlyFrom == nil && r.scope.ExceptFrom == nil && !r.scope.ByHost {
				return &r.permitted, nil
			}
			return &r.permitted, &r.scope
		}
		s.Everyone.Read, s.Everyone.ReadFrom = count(Read)
		s.Everyone.Written, s.Everyone.WrittenFrom = count(Write)
		slices.Sort(named)
		named = slices.Compact(named)
		s.Everyone.Sample = named[:min(len(named), 3)]
	}
	return b, s
}
