package security

import (
	"cmp"
	"slices"
	"strings"
)

// MaxTeamWho bounds the accounts that a link of the drawing by team names.
const MaxTeamWho = 3

// TeamKind tells what a side of the drawing by team stands for.
type TeamKind string

// The sides: a team, what has no team, and what User:* is given.
const (
	TeamTeam     TeamKind = "team"
	TeamNone     TeamKind = "none"
	TeamEveryone TeamKind = "everyone"
)

// TeamFrom is the accounts of a team; TeamTo the topics of one.
type TeamFrom struct {
	Kind     TeamKind `json:"kind"`
	Name     string   `json:"name"`
	Accounts int      `json:"accounts"`
}

// TeamTo is the topics of a team, or those that have none.
type TeamTo struct {
	Kind   TeamKind `json:"kind"`
	Name   string   `json:"name"`
	Topics int      `json:"topics"`
}

// TeamWho is an account of a link, with the ACL that gives it most of the topics.
type TeamWho struct {
	Principal string  `json:"principal"`
	Pattern   Pattern `json:"pattern"`
	Name      string  `json:"name"`
	Topics    int     `json:"topics"`
}

// TeamLink is what the accounts of a side may do on the topics of another:
// From and To are positions in the lists of TeamRights.
type TeamLink struct {
	From     int       `json:"from"`
	To       int       `json:"to"`
	Right    string    `json:"right"` // "write" or "read"
	Topics   int       `json:"topics"`
	Accounts int       `json:"accounts"`
	Who      []TeamWho `json:"who"`
}

// TeamHint is a rule that would give a team to accounts that have none: the accounts whose name starts with Prefix, and the team
// whose topics start with the same word.
type TeamHint struct {
	Prefix   string `json:"prefix"`
	Accounts int    `json:"accounts"`
	Team     string `json:"team"`
}

// TeamRights is who may write and read the topics of which team.
type TeamRights struct {
	Topology bool `json:"topology"`
	// Named is the accounts that an ACL names (User:* apart) and Teamed those of them that have a team, before the filters and
	// before the super users are left out: what "no account has a team" rests on.
	Named  int `json:"named"`
	Teamed int `json:"teamed"`
	// Hint is an example of a rule, only when no account has a team.
	Hint  *TeamHint  `json:"hint,omitempty"`
	From  []TeamFrom `json:"from"`
	To    []TeamTo   `json:"to"`
	Links []TeamLink `json:"links"`
}

// teamCount is the topics of a team that an account reaches.
type teamCount struct {
	principal string
	team      int
	topics    int
}

// TeamRights counts, for every team of accounts, the topics of every team that
// it reads and writes, refusals and machines included. teams are the names of
// the teams in order; topicTeam is the team of each of q.Topics, empty without
// one; of gives the team of an account. Each account is judged alone, by its
// ACLs on topics and the refusals of User:*, then the topics of an account of a
// team are joined: the cost follows the accounts, not the topics. What User:*
// is given is not the accounts' own: it is counted under the side "everyone".
// q.Keep chooses accounts, those with an ACL it keeps, whose rights stay whole.
func (x *Index) TeamRights(q TopicRightsQuery, teams, topicTeam []string, of func(string) string) TeamRights {
	out := TeamRights{Topology: q.Topology, From: []TeamFrom{}, To: []TeamTo{}, Links: []TeamLink{}}
	var unteamed []string
	for _, p := range x.Principals() {
		if p == WildcardPrincipal {
			continue
		}
		out.Named++
		if of(p) != "" && slices.Contains(teams, of(p)) {
			out.Teamed++
		} else {
			unteamed = append(unteamed, p)
		}
	}
	if !q.Topology {
		return out
	}
	if out.Teamed == 0 {
		out.Hint = teamHint(unteamed, q.Topics, topicTeam, teams)
	}
	// Positions: the teams, then without a team; from has one more, for everyone.
	none := len(teams)
	index := func(name string) int {
		if i := slices.Index(teams, name); name != "" && i >= 0 {
			return i
		}
		return none
	}
	names := q.Topics
	teamOfTopic := make([]int, len(names))
	for i := range names {
		teamOfTopic[i] = none
		if i < len(topicTeam) {
			teamOfTopic[i] = index(topicTeam[i])
		}
	}
	// before[k][i] counts the topics of team k among the first i.
	before := make([][]int32, none+1)
	for k := range before {
		before[k] = make([]int32, len(names)+1)
	}
	for j := range before {
		for i, k := range teamOfTopic {
			before[j][i+1] = before[j][i]
			if j == k {
				before[j][i+1]++
			}
		}
	}
	counts := make([]int, none+1)
	for k := range counts {
		counts[k] = int(before[k][len(names)])
	}
	// count gives, for each team of topics, those of a run of names.
	count := func(lo, hi int, into []int) {
		for k := range into {
			into[k] += int(before[k][hi] - before[k][lo])
		}
	}

	everyone := none + 1 // the position of "everyone" among the sides from
	accounts := make([]int, none+2)
	type reached struct {
		spans [2][][2]int // by right: write, read
		by    [2][]teamCount
	}
	bySide := make([]reached, none+2)
	var refused []ACL
	for _, id := range x.byPrincipal[WildcardPrincipal] {
		if a := x.acls[id]; a.Permission == Deny && a.ResourceType == Topic {
			refused = append(refused, a)
		}
	}
	rights := [2]Operation{Write, Read}
	rightNames := [2]string{"write", "read"}
	judge := func(p string, side int) {
		var own []ACL
		for _, id := range x.byPrincipal[p] {
			own = append(own, x.acls[id])
		}
		if q.Keep != nil && !slices.ContainsFunc(own, q.Keep) {
			return
		}
		accounts[side]++
		var topicACLs []ACL
		for _, a := range own {
			if a.ResourceType == Topic {
				topicACLs = append(topicACLs, a)
			}
		}
		if p != WildcardPrincipal {
			topicACLs = append(topicACLs, refused...)
		}
		for r, op := range rights {
			res := read(op, topicACLs, names, false)
			if res.permitted == 0 {
				continue
			}
			bySide[side].spans[r] = append(bySide[side].spans[r], res.spans...)
			per := make([]int, none+1)
			for _, s := range res.spans {
				count(s[0], s[1], per)
			}
			for k, n := range per {
				if n > 0 {
					bySide[side].by[r] = append(bySide[side].by[r], teamCount{p, k, n})
				}
			}
		}
	}
	for _, p := range x.Principals() {
		if p == WildcardPrincipal || q.Settings.is(p) {
			continue
		}
		side := index(of(p))
		judge(p, side)
	}
	if len(x.byPrincipal[WildcardPrincipal]) > 0 {
		judge(WildcardPrincipal, everyone)
	}

	for i, name := range teams {
		out.From = append(out.From, TeamFrom{Kind: TeamTeam, Name: name, Accounts: accounts[i]})
		out.To = append(out.To, TeamTo{Kind: TeamTeam, Name: name, Topics: counts[i]})
	}
	fromAt := map[int]int{}
	for i := range teams {
		fromAt[i] = i
	}
	if accounts[none] > 0 {
		fromAt[none] = len(out.From)
		out.From = append(out.From, TeamFrom{Kind: TeamNone, Accounts: accounts[none]})
	}
	if accounts[everyone] > 0 {
		fromAt[everyone] = len(out.From)
		out.From = append(out.From, TeamFrom{Kind: TeamEveryone, Name: WildcardPrincipal, Accounts: accounts[everyone]})
	}
	toAt := make([]int, none+1)
	for i := range teams {
		toAt[i] = i
	}
	if counts[none] > 0 {
		toAt[none] = len(out.To)
		out.To = append(out.To, TeamTo{Kind: TeamNone, Topics: counts[none]})
	}

	for side := range bySide {
		from, ok := fromAt[side]
		if !ok {
			continue
		}
		for r := range rights {
			// The topics of the side, each once whatever the accounts that give it.
			spans := bySide[side].spans[r]
			slices.SortFunc(spans, func(a, b [2]int) int { return cmp.Compare(a[0], b[0]) })
			total := make([]int, none+1)
			for i := 0; i < len(spans); {
				lo, hi := spans[i][0], spans[i][1]
				for i++; i < len(spans) && spans[i][0] <= hi; i++ {
					hi = max(hi, spans[i][1])
				}
				count(lo, hi, total)
			}
			// The accounts by team of topics, the most topics first.
			byTo := make([][]teamCount, none+1)
			for _, c := range bySide[side].by[r] {
				byTo[c.team] = append(byTo[c.team], c)
			}
			for k, n := range total {
				if n == 0 || counts[k] == 0 {
					continue
				}
				who := byTo[k]
				slices.SortFunc(who, func(a, b teamCount) int {
					return cmp.Or(cmp.Compare(b.topics, a.topics), cmp.Compare(a.principal, b.principal))
				})
				link := TeamLink{From: from, To: toAt[k], Right: rightNames[r],
					Topics: n, Accounts: len(who), Who: []TeamWho{}}
				for _, w := range who[:min(len(who), MaxTeamWho)] {
					link.Who = append(link.Who, x.teamWho(w, rights[r], names, before[k], refused))
				}
				out.Links = append(out.Links, link)
			}
		}
	}
	slices.SortFunc(out.Links, func(a, b TeamLink) int {
		return cmp.Or(cmp.Compare(a.From, b.From), cmp.Compare(a.To, b.To), cmp.Compare(b.Right, a.Right))
	})
	return out
}

// teamWho names the ACL of an account that gives it the most topics of a team, each judged alone with the denials that apply
// to the account: an ACL whose topics are all refused opens none, even where another ACL opens them from another machine.
// before counts the topics of the team among the first ones.
func (x *Index) teamWho(c teamCount, op Operation, names []string, before []int32, refused []ACL) TeamWho {
	w := TeamWho{Principal: c.principal, Topics: c.topics, Pattern: Literal, Name: Wildcard}
	against := slices.Clip(refused)
	if c.principal == WildcardPrincipal {
		against = nil
	}
	for _, id := range x.byPrincipal[c.principal] {
		if a := x.acls[id]; a.ResourceType == Topic && a.Permission == Deny {
			against = append(against, a)
		}
	}
	best := int32(-1)
	for _, id := range x.byPrincipal[c.principal] {
		a := x.acls[id]
		if a.ResourceType != Topic || a.Permission != Allow || !applies(a, op) {
			continue
		}
		n := int32(0)
		for _, s := range read(op, append(slices.Clip(against), a), names, false).spans {
			n += before[s[1]] - before[s[0]]
		}
		if n > best {
			best, w.Pattern, w.Name = n, a.Pattern, a.Name
		}
	}
	return w
}

// firstWord cuts a name at its first '.', '-' or '_': the word, and the separator that ends it; none when the name has no separator
// or starts with one.
func firstWord(name string) (string, string) {
	i := strings.IndexAny(name, ".-_")
	if i <= 0 {
		return "", ""
	}
	return name[:i], name[i : i+1]
}

// teamHint finds the rule that would give a team to most accounts without one: a word that starts the names of at least two of them
// and the topics of one team only. The most accounts win, then the alphabet.
func teamHint(principals, topics, topicTeam, teams []string) *TeamHint {
	owner := map[string]string{}
	mixed := map[string]bool{}
	for i, name := range topics {
		if i >= len(topicTeam) || topicTeam[i] == "" || !slices.Contains(teams, topicTeam[i]) {
			continue
		}
		word, _ := firstWord(name)
		if word == "" {
			continue
		}
		if was, ok := owner[word]; ok && was != topicTeam[i] {
			mixed[word] = true
		}
		owner[word] = topicTeam[i]
	}
	count := map[string]int{}
	for _, p := range principals {
		name := p
		if i := strings.Index(p, ":"); i >= 0 {
			name = p[i+1:]
		}
		if word, sep := firstWord(name); word != "" && owner[word] != "" && !mixed[word] {
			count[word+sep]++
		}
	}
	var best *TeamHint
	for prefix, n := range count {
		word, _ := firstWord(prefix)
		if n < 2 {
			continue
		}
		if best == nil || n > best.Accounts || (n == best.Accounts && prefix < best.Prefix) {
			best = &TeamHint{Prefix: prefix, Accounts: n, Team: owner[word]}
		}
	}
	return best
}
