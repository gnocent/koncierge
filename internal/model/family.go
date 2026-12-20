package model

import (
	"regexp"
	"strings"

	"koncierge/internal/config"
)

// Default depths of a family, in segments of the name.
const (
	DefaultTopicDepth = 2
	DefaultGroupDepth = 1
)

// Families groups topics and consumer groups by their name.
type Families struct {
	depth, groupDepth int
	rules             []familyRule
}

type familyRule struct {
	re   *regexp.Regexp
	name string
}

// NewFamilies compiles the family rules of a cluster; a rule that does not
// compile is skipped, the configuration having been validated at startup.
func NewFamilies(cfg config.Families) *Families {
	f := &Families{depth: cfg.Depth, groupDepth: cfg.GroupDepth}
	if f.depth <= 0 {
		f.depth = DefaultTopicDepth
	}
	if f.groupDepth <= 0 {
		f.groupDepth = DefaultGroupDepth
	}
	for _, r := range cfg.Rules {
		if re, err := regexp.Compile(r.Match); err == nil {
			f.rules = append(f.rules, familyRule{re, r.Name})
		}
	}
	return f
}

// Topic returns the family of a topic: the first rule that matches, with
// its groups expanded in the name, else the first segments of the name.
func (f *Families) Topic(name string) string {
	fam, _ := f.TopicDeclared(name)
	return fam
}

// TopicDeclared is Topic and tells whether the family comes from a rule of the configuration (declared) rather than
// from the first segments of the name.
func (f *Families) TopicDeclared(name string) (family string, declared bool) {
	for _, r := range f.rules {
		if m := r.re.FindStringSubmatchIndex(name); m != nil {
			if out := r.re.ExpandString(nil, r.name, name, m); len(out) > 0 {
				return string(out), true
			}
		}
	}
	return prefix(name, f.depth), false
}

// Group returns the family of a consumer group.
func (f *Families) Group(name string) string { return prefix(name, f.groupDepth) }

// prefix keeps the first depth segments of a name separated by . - or _. A
// separator at the start belongs to the name (__consumer_offsets, _schemas).
func prefix(name string, depth int) string {
	start := len(name) - len(strings.TrimLeft(name, ".-_"))
	seen := 0
	for i := start; i < len(name); i++ {
		switch name[i] {
		case '.', '-', '_':
			if seen++; seen == depth {
				return name[:i]
			}
		}
	}
	return name
}
