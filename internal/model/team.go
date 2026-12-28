package model

import (
	"regexp"

	"koncierge/internal/config"
)

// Teams says which team owns a topic, a group or a principal: the first team,
// in the order of the configuration, one of whose patterns matches its name.
// What no team claims is owned by none (the empty name). The zero value, and
// nil, own nothing.
type Teams struct {
	teams []teamRules
}

type teamRules struct {
	name                       string
	topics, groups, principals []*regexp.Regexp
}

// NewTeams compiles the patterns of the teams; one that does not compile is
// skipped, the configuration having been validated at startup.
func NewTeams(cfg []config.Team) *Teams {
	ts := &Teams{}
	for _, c := range cfg {
		ts.teams = append(ts.teams, teamRules{name: c.Name, topics: compile(c.Topics), groups: compile(c.Groups), principals: compile(c.Principals)})
	}
	return ts
}

func compile(patterns []string) []*regexp.Regexp {
	var out []*regexp.Regexp
	for _, p := range patterns {
		if re, err := regexp.Compile(p); err == nil {
			out = append(out, re)
		}
	}
	return out
}

// Names lists the teams, in the order of the configuration.
func (ts *Teams) Names() []string {
	if ts == nil {
		return nil
	}
	out := make([]string, len(ts.teams))
	for i, t := range ts.teams {
		out[i] = t.name
	}
	return out
}

// Topic returns the team of a topic, empty when it has none.
func (ts *Teams) Topic(name string) string {
	team, _ := ts.TopicRule(name)
	return team
}

// Group returns the team of a consumer group.
func (ts *Teams) Group(name string) string {
	team, _ := ts.GroupRule(name)
	return team
}

// Principal returns the team of a principal, written as Kafka does (User:alice).
func (ts *Teams) Principal(name string) string {
	team, _ := ts.PrincipalRule(name)
	return team
}

// TopicRule returns the team of a topic and the pattern that took it, both empty when it has none.
func (ts *Teams) TopicRule(name string) (team, pattern string) {
	return ts.of(name, func(t *teamRules) []*regexp.Regexp { return t.topics })
}

// GroupRule is TopicRule for a consumer group.
func (ts *Teams) GroupRule(name string) (team, pattern string) {
	return ts.of(name, func(t *teamRules) []*regexp.Regexp { return t.groups })
}

// PrincipalRule is TopicRule for a principal.
func (ts *Teams) PrincipalRule(name string) (team, pattern string) {
	return ts.of(name, func(t *teamRules) []*regexp.Regexp { return t.principals })
}

func (ts *Teams) of(name string, patterns func(*teamRules) []*regexp.Regexp) (string, string) {
	if ts == nil {
		return "", ""
	}
	for i := range ts.teams {
		for _, re := range patterns(&ts.teams[i]) {
			if re.MatchString(name) {
				return ts.teams[i].name, re.String()
			}
		}
	}
	return "", ""
}
