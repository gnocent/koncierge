package streams

import (
	"regexp"
	"sort"
	"strings"
)

// The markers of the names that Kafka Streams generates (KSTREAM-AGGREGATE-STATE-STORE-0000000003): an internal
// topic that carries one of them is the application's own, whatever the groups say.
var generatedMarkers = []string{"KSTREAM-", "KTABLE-"}

// attachment is the application that an internal topic belongs to.
type attachment struct {
	app string
	// generated: the name carries KSTREAM- or KTABLE- right after the application's id, so the relation is sure.
	generated bool
	// supposed: found by the longest prefix only, while a group seen in the history could be the owner too.
	supposed bool
}

// generatedApp is the application named before a generated part of the name: "orders-enricher" for
// "orders-enricher-KSTREAM-AGGREGATE-STATE-STORE-0000000003". "" when the name has no such part after a first segment.
func generatedApp(base string) string {
	best := -1
	for _, m := range generatedMarkers {
		if i := strings.Index(base, "-"+m); i > 0 && (best < 0 || i < best) {
			best = i
		}
	}
	if best < 0 {
		return ""
	}
	return base[:best]
}

// attach finds the application of an internal topic, given without its suffix. present are the groups of now,
// seen the names of the groups of the last 15 days (the present ones included). A group that is gone does not
// give its topics to a shorter group that is there: the longest prefix is searched among both. ok is false when
// the name tells nothing (no generated part, no prefix that is a group).
func attach(base string, present map[string]*Group, seen seenIndex) (a attachment, ok bool) {
	if app := generatedApp(base); app != "" {
		// These names are too unusual to prove an application nobody knows.
		if fkBase.MatchString(base) && !seen.names[app] {
			return attachment{}, false
		}
		return attachment{app: app, generated: true}, true
	}
	for i := len(base) - 2; i > 0; i-- {
		if base[i] != '-' {
			continue
		}
		p := base[:i]
		_, isPresent := present[p]
		if !isPresent && !seen.names[p] {
			continue
		}
		a = attachment{app: p}
		// the rest of the name starts like the extension of another group seen: the owner may be that one
		rest := base[i+1:]
		first, _, _ := strings.Cut(rest, "-")
		for _, g := range seen.below[p] {
			if strings.HasPrefix(g, base[:i+1]+first) {
				a.supposed = true
				break
			}
		}
		return a, true
	}
	return attachment{}, false
}

// Loose is an internal topic whose application has no group now: what an application that went away has left,
// or a topic of an application that is not seen. Repartition tells the kind (else a changelog).
type Loose struct {
	Topic       string
	App         string
	Repartition bool
	// Generated: the name carries KSTREAM- or KTABLE-, so the application is sure; else it is the name of a group
	// seen in the last 15 days. A name with neither is never listed.
	Generated bool
}

// Unattached lists the internal topics of the input whose application has no present group, sorted by topic.
// Topics that Abandoned names are listed too: the caller says what to do with them.
func Unattached(in Input) []Loose {
	present := make(map[string]*Group, len(in.Groups))
	for i := range in.Groups {
		present[in.Groups[i].Name] = &in.Groups[i]
	}
	seen := seenSet(in)
	var out []Loose
	for i := range in.Topics {
		name := in.Topics[i].Name
		base, repartition, ok := internalBase(name)
		if !ok {
			continue
		}
		a, ok := attach(base, present, seen)
		if !ok || present[a.app] != nil {
			continue
		}
		out = append(out, Loose{Topic: name, App: a.app, Repartition: repartition, Generated: a.generated})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Topic < out[j].Topic })
	return out
}

// seenIndex holds the groups seen in 15 days: by name, and under each prefix of their name cut at a dash.
type seenIndex struct {
	names map[string]bool
	below map[string][]string
}

func seenSet(in Input) seenIndex {
	x := seenIndex{names: make(map[string]bool, len(in.Groups)+len(in.SeenGroups)), below: map[string][]string{}}
	add := func(g string) {
		if x.names[g] {
			return
		}
		x.names[g] = true
		for i := 1; i < len(g)-1; i++ {
			if g[i] == '-' {
				x.below[g[:i]] = append(x.below[g[:i]], g)
			}
		}
	}
	for _, g := range in.Groups {
		add(g.Name)
	}
	for _, g := range in.SeenGroups {
		add(g)
	}
	return x
}

// The topics of a join by foreign key are repartition topics that end in -topic.
var (
	fkTopic = regexp.MustCompile(`-KTABLE-FK-JOIN-SUBSCRIPTION-(REGISTRATION|RESPONSE)-\d+-topic$`)
	fkBase  = regexp.MustCompile(`-KTABLE-FK-JOIN-SUBSCRIPTION-(REGISTRATION|RESPONSE)-\d+$`)
)

// IsRepartition tells a topic that Kafka Streams repartitions through, by its name.
func IsRepartition(name string) bool {
	return strings.HasSuffix(name, repartitionSuffix) || fkTopic.MatchString(name)
}

// internalBase cuts the suffix of an internal topic.
func internalBase(name string) (base string, repartition, ok bool) {
	switch {
	case fkTopic.MatchString(name):
		return strings.TrimSuffix(name, "-topic"), true, true
	case strings.HasSuffix(name, changelogSuffix):
		return strings.TrimSuffix(name, changelogSuffix), false, true
	case strings.HasSuffix(name, repartitionSuffix):
		return strings.TrimSuffix(name, repartitionSuffix), true, true
	}
	return "", false, false
}

// AppOfTopic is the application an internal topic belongs to, by attach: the groups of now and those seen in 15 days
// are searched alike. "" when the name tells nothing.
func AppOfTopic(topic string, present, seen []string) string {
	return TopicAttacher(present, seen)(topic)
}

// TopicAttacher is AppOfTopic for many topics of the same groups: the index of the groups is built once.
func TopicAttacher(present, seen []string) func(topic string) string {
	groups := make(map[string]*Group, len(present))
	in := Input{SeenGroups: seen}
	for _, p := range present {
		groups[p] = &Group{Name: p}
		in.Groups = append(in.Groups, Group{Name: p})
	}
	set := seenSet(in)
	return func(topic string) string {
		base, _, ok := internalBase(topic)
		if !ok {
			return ""
		}
		a, ok := attach(base, groups, set)
		if !ok {
			return ""
		}
		return a.app
	}
}

// MayBeApp says whether a group can be a Kafka Streams application: it joined with the assignor of Streams, or an
// internal topic starts with its name and a dash (attach never gives a topic to a group whose name is not one of its
// prefixes). False is sure: the page of the group then needs neither the groups seen nor the deduction.
func MayBeApp(protocolType, protocol, group string, topics []string) bool {
	if protocolType == consumerProtocolType && protocol == streamAssignor {
		return true
	}
	for _, t := range topics {
		if _, _, ok := internalBase(t); ok && strings.HasPrefix(t, group+"-") {
			return true
		}
	}
	return false
}
