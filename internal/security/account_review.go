package security

import (
	"cmp"
	"maps"
	"slices"
)

// MinIterations is the least that Kafka takes for a SCRAM credential.
const MinIterations = 4096

// ReviewReason is why an account is to be looked at.
type ReviewReason string

const (
	ReviewNoACL     ReviewReason = "no_acl"
	ReviewAllRights ReviewReason = "all_rights" // reads and writes the topic *
	ReviewGoneTopic ReviewReason = "gone_topic" // holds a right on a topic that is gone
)

// Review is one reason; Topic names the first gone topic, More counts the others.
type Review struct {
	Reason ReviewReason `json:"reason"`
	Topic  string       `json:"topic,omitempty"`
	More   int          `json:"more,omitempty"`
}

// AccountReview is what the ACLs say of one account.
type AccountReview struct {
	// Admin says that it is a super user or administers the cluster.
	Admin bool `json:"admin"`
	// Reads and Writes are the rows of topics it reads and writes, a few of them.
	Reads      []RowKey `json:"reads"`
	ReadsMore  int      `json:"reads_more,omitempty"`
	Writes     []RowKey `json:"writes"`
	WritesMore int      `json:"writes_more,omitempty"`
	// Review is empty for an account with nothing to look at, and for a known super user.
	Review []Review `json:"review"`
}

// Family counts the accounts that read and write a row of topics, the super
// users and those that can do everything aside.
type Family struct {
	RowKey
	Readers int `json:"readers"`
	Writers int `json:"writers"`
}

// Reviews is the review of the SCRAM accounts.
type Reviews struct {
	Accounts     map[string]AccountReview // by principal
	Families     []Family                 // the most shared first, MaxTopicRows at most
	FamiliesMore int
}

// allowsHost says whether a right is allowed from some machine.
func allowsHost(r Right) bool {
	return r.Effect == EffectAllow || slices.ContainsFunc(r.Hosts, func(h HostEffect) bool { return h.Effect == EffectAllow })
}

// mayCreate says whether an account can create a resource of that name.
func (x *Index) mayCreate(principal string, t ResourceType, name string, s Settings) bool {
	ids := x.matching(t, name)
	if len(ids) == 0 {
		return s.Fallback() == FallbackAllow
	}
	var acls []ACL
	for _, id := range ids {
		acls = append(acls, x.acls[id])
	}
	r, ok := rightFor(Create, ofPrincipal([][]ACL{acls}, principal))
	return ok && allowsHost(r)
}

// gone lists the topics that the account is given by name, that do not exist and
// that it cannot create. Only for a query that sees every topic.
func (x *Index) gone(principal string, q TopicRightsQuery) []string {
	if !q.Topology || !q.AllTopics || x.mayCreate(principal, Cluster, ClusterName, q.Settings) {
		return nil
	}
	var out []string
	for _, id := range x.byPrincipal[principal] {
		a := x.acls[id]
		if a.ResourceType != Topic || a.Pattern != Literal || a.Name == Wildcard || a.Permission != Allow || slices.Contains(q.Internal, a.Name) {
			continue
		}
		if _, found := slices.BinarySearch(q.Topics, a.Name); !found && !x.mayCreate(principal, Topic, a.Name, q.Settings) {
			out = append(out, a.Name)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// ReviewAccounts reviews the SCRAM accounts of the query.
func (x *Index) ReviewAccounts(q AccountRightsQuery) Reviews {
	scram := map[string]bool{}
	for _, u := range q.Users {
		scram[Principal(u.Name)] = true
	}
	out := Reviews{Accounts: map[string]AccountReview{}}
	families := map[RowKey]*Family{}
	family := func(k RowKey) *Family {
		if families[k] == nil {
			families[k] = &Family{RowKey: k}
		}
		return families[k]
	}
	for _, a := range x.AccountRights(q) {
		if !scram[a.Principal] {
			continue
		}
		r := AccountReview{Admin: a.Kind == KindAdmin, Reads: a.Reads, ReadsMore: a.ReadsMore, Writes: a.Writes, WritesMore: a.WritesMore, Review: []Review{}}
		super := q.Settings.is(a.Principal)
		all := a.Everywhere != nil && a.Everywhere.Read != nil && a.Everywhere.Write != nil
		if !super {
			if a.ACLs == 0 {
				r.Review = append(r.Review, Review{Reason: ReviewNoACL})
			}
			if all {
				r.Review = append(r.Review, Review{Reason: ReviewAllRights})
			}
			if g := x.gone(a.Principal, q.TopicRightsQuery); len(g) > 0 {
				r.Review = append(r.Review, Review{Reason: ReviewGoneTopic, Topic: g[0], More: len(g) - 1})
			}
		}
		out.Accounts[a.Principal] = r
		if super || all {
			continue
		}
		for _, k := range a.allReads {
			family(k).Readers++
		}
		for _, k := range a.allWrites {
			family(k).Writers++
		}
	}
	out.Families = []Family{}
	for _, f := range slices.Collect(maps.Values(families)) {
		out.Families = append(out.Families, *f)
	}
	slices.SortFunc(out.Families, func(a, b Family) int {
		return cmp.Or(cmp.Compare(b.Readers+b.Writers, a.Readers+a.Writers), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Pattern, b.Pattern))
	})
	if n := len(out.Families) - MaxTopicRows; n > 0 {
		out.Families, out.FamiliesMore = out.Families[:MaxTopicRows], n
	}
	return out
}

// WeakMechanisms are those of the account at the least number of iterations.
func WeakMechanisms(u SCRAMUser) []string {
	out := []string{}
	for _, m := range u.Mechanisms {
		if m.Iterations <= MinIterations {
			out = append(out, m.Mechanism)
		}
	}
	return out
}

// ReviewCounts counts the accounts by reason; GoneTopic is absent when the gone
// topics cannot be told.
type ReviewCounts struct {
	NoACL     int  `json:"no_acl"`
	AllRights int  `json:"all_rights"`
	GoneTopic *int `json:"gone_topic,omitempty"`
}

// UsersSummary counts the SCRAM accounts, all of them.
type UsersSummary struct {
	Accounts int `json:"accounts"`
	// Weak counts the accounts with a mechanism at the least number of iterations.
	Weak       int `json:"weak"`
	SHA256     int `json:"sha256"`
	SHA512Only int `json:"sha512_only"`
	// Supers is absent when the super users are not known.
	Supers *int `json:"supers,omitempty"`
	// Review is absent when the ACLs are not read.
	Review *ReviewCounts `json:"review,omitempty"`
}

// SummarizeUsers counts the accounts; reviews is nil when the ACLs are not read,
// and seesGone says that the gone topics could be told.
func SummarizeUsers(users []SCRAMUser, s Settings, reviews *Reviews, seesGone bool) UsersSummary {
	out := UsersSummary{Accounts: len(users)}
	for _, u := range users {
		if len(WeakMechanisms(u)) > 0 {
			out.Weak++
		}
		has := func(name string) bool {
			return slices.ContainsFunc(u.Mechanisms, func(m SCRAMMechanism) bool { return m.Mechanism == name })
		}
		switch {
		case has("SCRAM-SHA-256"):
			out.SHA256++
		case has("SCRAM-SHA-512"):
			out.SHA512Only++
		}
	}
	if s.SuperUsersKnown {
		n := len(s.SuperUsers)
		out.Supers = &n
	}
	if reviews == nil {
		return out
	}
	by := map[ReviewReason]int{}
	for _, a := range reviews.Accounts {
		for _, r := range a.Review {
			by[r.Reason]++
		}
	}
	out.Review = &ReviewCounts{NoACL: by[ReviewNoACL], AllRights: by[ReviewAllRights]}
	if seesGone {
		n := by[ReviewGoneTopic]
		out.Review.GoneTopic = &n
	}
	return out
}
