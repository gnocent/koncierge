package clusters

import (
	"errors"
	"regexp"
	"slices"
	"strings"

	"koncierge/internal/model"
)

// What a rule of a team would do, on the names that the last reading of each cluster holds. A team owns by the first
// pattern that matches in the order of the configuration: a rule of a team takes from the teams after it, never from
// those before. Nothing is written here.

const (
	rulePrefix = "prefix"
	ruleName   = "name"
	ruleGiven  = "given"

	ruleSample     = 5
	rulePatternMax = 500
)

var errRulePattern = errors.New("invalid pattern")

// ruleObjects are the topics (not the internal ones) and the groups of a cluster; Unread when it was never read,
// GroupsIncomplete when a coordinator did not answer at the last reading and groups may be missing.
type ruleObjects struct {
	Cluster          string
	Unread           bool
	GroupsIncomplete bool
	// StaleAt is the date of the reading when it is old, 0 otherwise.
	StaleAt        int64
	Topics, Groups []string
}

type ruleGain struct {
	Cluster string   `json:"cluster"`
	N       int      `json:"n"`
	Names   []string `json:"names"`
}

type ruleTake struct {
	Team    string   `json:"team"`
	Cluster string   `json:"cluster"`
	N       int      `json:"n"`
	Names   []string `json:"names"`
}

type ruleEffect struct {
	Kind    string `json:"kind"`
	Pattern string `json:"pattern"`
	// Starts is what a prefix rule takes: the name up to its first dot or dash, included.
	Starts   string `json:"starts,omitempty"`
	Proposed bool   `json:"proposed,omitempty"`
	// Covers says that the rule matches the object asked.
	Covers bool `json:"covers"`
	// Gains are the objects of no team that it takes, Takes those it takes from a team placed after.
	Gains []ruleGain `json:"gains"`
	Takes []ruleTake `json:"takes"`
	// Kept counts the objects it matches that a team placed before keeps.
	Kept int `json:"kept"`
}

type ruleAnswer struct {
	Rules []ruleEffect `json:"rules"`
	// NewTeam says that the team does not exist: it would come last and takes from nobody.
	NewTeam bool     `json:"new_team,omitempty"`
	Unread  []string `json:"unread,omitempty"`
	// GroupsIncomplete names the clusters where consumer groups may be missing, for the rule of one.
	GroupsIncomplete []string `json:"groups_incomplete,omitempty"`
	// Partial says that some clusters are not counted; the caller sets it, without naming them.
	Partial bool `json:"partial,omitempty"`
}

// ruleTrial tries rules on the same clusters. It keeps who owns each name and what each pattern did, which a page of
// proposals asks for again and again.
type ruleTrial struct {
	teams    *model.Teams
	clusters []ruleObjects
	owners   map[teamObjectRef]string
	effects  map[[3]string]ruleEffect
}

func newRuleTrial(teams *model.Teams, clusters []ruleObjects) *ruleTrial {
	return &ruleTrial{teams: teams, clusters: clusters, owners: map[teamObjectRef]string{}, effects: map[[3]string]ruleEffect{}}
}

func (t *ruleTrial) owner(kind, name string) string {
	ref := teamObjectRef{kind, name}
	owner, known := t.owners[ref]
	if !known {
		if kind == objGroup {
			owner = t.teams.Group(name)
		} else {
			owner = t.teams.Topic(name)
		}
		t.owners[ref] = owner
	}
	return owner
}

// teamRuleEffects says what a rule that gives object (objTopic or objGroup) to team would do. team may be empty: the
// rule then has to suit any team, and takes from whoever owns. Without a pattern, the two that can be proposed.
func teamRuleEffects(teams *model.Teams, object teamObjectRef, team, pattern string, clusters []ruleObjects) (ruleAnswer, error) {
	return newRuleTrial(teams, clusters).try(object, team, pattern)
}

func (t *ruleTrial) try(object teamObjectRef, team, pattern string) (ruleAnswer, error) {
	teams, clusters := t.teams, t.clusters
	var out ruleAnswer
	out.NewTeam = team != "" && !slices.Contains(teams.Names(), team)
	for _, c := range clusters {
		if c.Unread {
			out.Unread = append(out.Unread, c.Cluster)
		}
		if c.GroupsIncomplete && object.Kind == objGroup {
			out.GroupsIncomplete = append(out.GroupsIncomplete, c.Cluster)
		}
	}
	effect := func(kind, pattern string) (ruleEffect, error) {
		key := [3]string{object.Kind, team, pattern}
		if e, ok := t.effects[key]; ok && kind == rulePrefix {
			return e, nil
		}
		re, err := regexp.Compile(pattern)
		if err != nil || len(pattern) > rulePatternMax {
			return ruleEffect{}, errRulePattern
		}
		e := t.effectOf(kind, re, object, team)
		if kind == rulePrefix {
			t.effects[key] = e // a prefix covers every object it is derived from
		}
		return e, nil
	}
	if pattern != "" {
		e, err := effect(ruleGiven, pattern)
		if err != nil {
			return ruleAnswer{}, err
		}
		out.Rules = []ruleEffect{e}
		return out, nil
	}
	name, err := effect(ruleName, "^"+regexp.QuoteMeta(object.Name)+"$")
	if err != nil {
		return ruleAnswer{}, err
	}
	name.Proposed = true
	// The first dot or dash after the first letter.
	if len(object.Name) > 1 {
		if i := strings.IndexAny(object.Name[1:], ".-"); i >= 0 {
			starts := object.Name[:i+2]
			prefix, err := effect(rulePrefix, "^"+regexp.QuoteMeta(starts))
			if err != nil {
				return ruleAnswer{}, err
			}
			prefix.Starts = starts
			prefix.Proposed = len(prefix.Takes) == 0
			name.Proposed = !prefix.Proposed
			out.Rules = append(out.Rules, prefix)
		}
	}
	out.Rules = append(out.Rules, name)
	return out, nil
}

// proposed is the rule to offer first.
func (a ruleAnswer) proposed() *ruleEffect {
	for i := range a.Rules {
		if a.Rules[i].Proposed {
			return &a.Rules[i]
		}
	}
	return nil
}

func (t *ruleTrial) effectOf(kind string, re *regexp.Regexp, object teamObjectRef, team string) ruleEffect {
	out := ruleEffect{Kind: kind, Pattern: re.String(), Covers: re.MatchString(object.Name), Gains: []ruleGain{}, Takes: []ruleTake{}}
	// The place of each team in the order: a team that does not exist comes after all of them.
	order := t.teams.Names()
	at := slices.Index(order, team)
	if at < 0 {
		at = len(order)
	}
	for _, c := range t.clusters {
		names := c.Topics
		if object.Kind == objGroup {
			names = c.Groups
		}
		var gained []string
		taken := map[string][]string{}
		for _, n := range names {
			if !re.MatchString(n) {
				continue
			}
			switch owner := t.owner(object.Kind, n); {
			case owner == "":
				gained = append(gained, n)
			case team == "":
				taken[owner] = append(taken[owner], n)
			case owner == team:
			case slices.Index(order, owner) < at:
				out.Kept++
			default:
				taken[owner] = append(taken[owner], n)
			}
		}
		if len(gained) > 0 {
			out.Gains = append(out.Gains, ruleGain{c.Cluster, len(gained), sampleNames(gained)})
		}
		for _, owner := range order {
			if from := taken[owner]; len(from) > 0 {
				out.Takes = append(out.Takes, ruleTake{owner, c.Cluster, len(from), sampleNames(from)})
			}
		}
	}
	return out
}

func sampleNames(names []string) []string {
	slices.Sort(names)
	return names[:min(len(names), ruleSample)]
}
