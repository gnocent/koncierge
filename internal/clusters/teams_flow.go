package clusters

import (
	"slices"
	"sort"

	"koncierge/internal/diag"
	"koncierge/internal/model"
)

// The flow of the teams (S-8): for each team, what is written to its topics and who reads it. It is computed from
// what the collection already holds, the written rate of each topic (diag.Input.Rates) and the read rate of each
// pair of group and topic (diag.GroupLag.Rate), both in msg/s. No read of the cluster is added.

// flowTop bounds the topics and the groups that a team draws; the others are counted.
const flowTop = 5

// flowRead is what one group reads of one drawn topic.
type flowRead struct {
	Topic string  `json:"topic"`
	Rate  float64 `json:"rate"`
	// RateUnknown says that the rate is not measured: the 0 of Rate means nothing.
	RateUnknown bool `json:"rate_unknown,omitempty"`
}

// flowGroup is a group that reads the topics of a team.
type flowGroup struct {
	Name string `json:"name"`
	// Team is the team of the group, empty when it has none; Other is true when it is not the team drawn.
	Team  string  `json:"team,omitempty"`
	Other bool    `json:"other,omitempty"`
	Rate  float64 `json:"rate"`
	// RateUnknown says that none of its reads is measured.
	RateUnknown bool `json:"rate_unknown,omitempty"`
	// Reads is the rate read on each topic drawn.
	Reads []flowRead `json:"reads"`
}

// flowTopic is a topic of a team and what is written to it.
type flowTopic struct {
	Name        string  `json:"name"`
	Rate        float64 `json:"rate"`
	RateUnknown bool    `json:"rate_unknown,omitempty"`
}

// teamFlow is the flow of one team; Name is empty for what no team owns.
type teamFlow struct {
	Name string `json:"name"`
	// Written is the rate written to all its topics, the drawn or not.
	Written float64 `json:"written"`
	// WrittenUnknown says that it has topics and that the rate of none is measured.
	WrittenUnknown bool        `json:"written_unknown,omitempty"`
	Topics         []flowTopic `json:"topics"`
	// MoreTopics counts the topics beyond the drawn ones.
	MoreTopics int         `json:"more_topics"`
	Groups     []flowGroup `json:"groups"`
	// MoreGroups counts the groups beyond the drawn ones.
	MoreGroups int `json:"more_groups"`
}

// teamsFlow draws the teams of the configuration, then what no team owns. topics are the names that count (the
// internal ones are not in them). It is nil when the written rates are not known.
func teamsFlow(teams *model.Teams, topics []string, lags []diag.GroupLag, rates map[string]float64, unknown map[string]bool) []teamFlow {
	if rates == nil {
		return nil
	}
	names := append(append([]string{}, teams.Names()...), "")
	byTeam := map[string][]flowTopic{}
	for _, tp := range topics {
		o := teams.Topic(tp)
		rate, ok := rates[tp]
		byTeam[o] = append(byTeam[o], flowTopic{tp, rate, !ok || unknown[tp]})
	}
	out := make([]teamFlow, 0, len(names))
	for _, name := range names {
		all := byTeam[name]
		sortBy(all, func(a, b flowTopic) (float64, float64, string, string) { return a.Rate, b.Rate, a.Name, b.Name })
		f := teamFlow{Name: name, Topics: []flowTopic{}, Groups: []flowGroup{}}
		for _, tp := range all {
			f.Written += tp.Rate
		}
		f.WrittenUnknown = len(all) > 0 && !slices.ContainsFunc(all, func(tp flowTopic) bool { return !tp.RateUnknown })
		f.Topics = append(f.Topics, all[:min(len(all), flowTop)]...)
		f.MoreTopics = len(all) - len(f.Topics)
		drawn := map[string]bool{}
		for _, tp := range f.Topics {
			drawn[tp.Name] = true
		}
		owns := map[string]bool{}
		for _, tp := range all {
			owns[tp.Name] = true
		}
		groups := map[string]*flowGroup{}
		for _, l := range lags {
			if !owns[l.Topic] {
				continue
			}
			g := groups[l.Group]
			if g == nil {
				team := teams.Group(l.Group)
				g = &flowGroup{Name: l.Group, Team: team, Other: team != name, RateUnknown: true, Reads: []flowRead{}}
				groups[l.Group] = g
			}
			rate := 0.0
			if !l.RateUnknown {
				rate = l.Rate
			}
			g.Rate += rate
			g.RateUnknown = g.RateUnknown && l.RateUnknown
			if drawn[l.Topic] {
				g.Reads = append(g.Reads, flowRead{l.Topic, rate, l.RateUnknown})
			}
		}
		list := make([]flowGroup, 0, len(groups))
		for _, g := range groups {
			sort.Slice(g.Reads, func(i, j int) bool { return g.Reads[i].Topic < g.Reads[j].Topic })
			list = append(list, *g)
		}
		sortBy(list, func(a, b flowGroup) (float64, float64, string, string) { return a.Rate, b.Rate, a.Name, b.Name })
		f.Groups = list[:min(len(list), flowTop)]
		f.MoreGroups = len(list) - len(f.Groups)
		out = append(out, f)
	}
	return out
}

// sortBy puts the greatest rate first, then the name.
func sortBy[T any](s []T, key func(a, b T) (float64, float64, string, string)) {
	sort.Slice(s, func(i, j int) bool {
		ra, rb, na, nb := key(s[i], s[j])
		if ra != rb {
			return ra > rb
		}
		return na < nb
	})
}
