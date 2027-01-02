package security

import (
	"context"
	"slices"
)

// ReachOp is what an account may do of one operation on the topics it was asked about.
type ReachOp struct {
	// Topics counts those permitted from a machine that no ACL names (an empty host).
	Topics int `json:"topics"`
	// Everyone counts, among Topics, those that User:* or the default of the brokers
	// (allow.everyone.if.no.acl.found) gives, and no ACL naming the account.
	Everyone int `json:"everyone"`
	// HostsTopics counts those permitted from some machines only, the ones that Hosts name.
	HostsTopics int      `json:"hosts_topics"`
	Hosts       []string `json:"hosts,omitempty"`
	// ExceptTopics counts, among Topics, those that are refused from some machines, the ones that Except names.
	ExceptTopics int      `json:"except_topics,omitempty"`
	Except       []string `json:"except,omitempty"`
}

// NameReach is what the name of an account may do on a list of topics, as the authorizer of Kafka
// would answer for each of them.
type NameReach struct {
	// Computed is false when the time given ran out: nothing else is then said.
	Computed bool `json:"computed"`
	Topics   int  `json:"topics"`
	// ACLs counts those that name the account itself, of any resource.
	ACLs      int     `json:"acls"`
	SuperUser *bool   `json:"super_user,omitempty"`
	Read      ReachOp `json:"read"`
	Write     ReachOp `json:"write"`
	// Unknown counts the topics that no ACL covers when the brokers do not say what the
	// default is: they have no answer.
	Unknown int `json:"unknown"`
}

// TopicReach says what a principal may read and write among topics (sorted, the internal ones
// aside): what Authorize answers for each of them, from an empty host, worked out by runs of
// names, so that its cost follows the ACLs and not the topics. A run that a machine named
// permits, and an empty host does not, is counted apart. ctx bounds the time taken.
func (x *Index) TopicReach(ctx context.Context, principal string, topics []string, s Settings) NameReach {
	nobody := ReachOp{Hosts: []string{}, Except: []string{}}
	out := NameReach{Topics: len(topics), ACLs: len(x.byPrincipal[principal]), SuperUser: s.SuperUser(principal), Read: nobody, Write: nobody}
	late := out // what is told when the time runs out: no count that is half done
	super := s.is(principal)
	var own, star, refused []ACL
	for _, id := range x.byPrincipal[principal] {
		if a := x.acls[id]; a.ResourceType == Topic {
			own = append(own, a)
		}
	}
	if principal != WildcardPrincipal {
		for _, id := range x.byPrincipal[WildcardPrincipal] {
			if a := x.acls[id]; a.ResourceType == Topic {
				star = append(star, a)
				if a.Permission == Deny {
					refused = append(refused, a)
				}
			}
		}
	}
	for i, op := range []Operation{Read, Write} {
		if ctx.Err() != nil {
			return late
		}
		mine := read(op, slices.Concat(own, refused), topics, super)
		all := read(op, slices.Concat(own, star), topics, super)
		r := ReachOp{Topics: all.permitted - all.onlyHosts, HostsTopics: all.onlyHosts, Hosts: all.hostsOnly, ExceptTopics: all.exceptHosts, Except: all.hostsExcept,
			Everyone: (all.permitted - all.onlyHosts) - (mine.permitted - mine.onlyHosts)}
		if i == 0 {
			out.Read = r
		} else {
			out.Write = r
		}
	}
	if !super && len(topics) > 0 {
		// No ACL at all covers these: the default of the brokers answers for them.
		var spans [][2]int
		for _, a := range x.acls {
			if a.ResourceType == Topic {
				if lo, hi := span(topics, a.Pattern, a.Name); lo < hi {
					spans = append(spans, [2]int{lo, hi})
				}
			}
		}
		covered := 0
		for _, sp := range join(spans) {
			covered += sp[1] - sp[0]
		}
		if n := len(topics) - covered; n > 0 {
			switch s.Fallback() {
			case FallbackAllow:
				for _, r := range []*ReachOp{&out.Read, &out.Write} {
					r.Topics += n
					r.Everyone += n
				}
			case FallbackUnknown:
				out.Unknown = n
			}
		}
	}
	for _, hosts := range []*[]string{&out.Read.Hosts, &out.Read.Except, &out.Write.Hosts, &out.Write.Except} {
		if *hosts == nil {
			*hosts = []string{}
		}
	}
	if ctx.Err() != nil {
		return late
	}
	out.Computed = true
	return out
}
