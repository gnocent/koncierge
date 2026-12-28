// Package streams deduces the Kafka Streams applications of a cluster from what the readings
// already hold: the groups, the names of the topics, the positions of the groups. Nothing is
// asked of Kafka and nothing is read in the applications, so what is deduced is a reading of
// names and positions, and says how sure it is: a topic that proves a relation makes it
// certain, a name alone makes it probable.
//
// The package takes plain inputs and has no dependence on the rest of the program.
package streams

import (
	"slices"
	"sort"
	"strings"
)

// The suffixes of the internal topics of an application: <application.id>-<name>-changelog
// and <application.id>-<name>-repartition.
const (
	changelogSuffix   = "-changelog"
	repartitionSuffix = "-repartition"
)

// The assignor that Kafka Streams declares to its group, under the protocol type consumer.
const (
	consumerProtocolType = "consumer"
	streamAssignor       = "stream"
)

// Confidence says how sure an application is.
type Confidence string

const (
	// Certain: the group declares the assignor stream, or has positions on a topic repartition
	// of its own name.
	Certain Confidence = "certain"
	// Probable: only the names of topics say it.
	Probable Confidence = "probable"
)

// Basis is what makes an application certain or probable.
const (
	BasisAssignor = "assignor" // the group declares the assignor stream
	BasisCommits  = "commits"  // the group has positions on its repartition topics
	BasisNames    = "names"    // only the names of the internal topics
)

// What cannot be seen, said in codes that the screen words. The first three are always said:
// they hold for every application.
const (
	BlindStatelessNodes     = "stateless_nodes"          // filters, maps... leave no trace in Kafka
	BlindStoresWithoutLog   = "stores_without_changelog" // a store whose logging is off has no topic
	BlindSubtopologiesMin   = "subtopologies_minimum"    // the number of sub-topologies is a minimum
	BlindWritesUnseen       = "written_unseen"           // no producer is attributed to the application
	BlindStructureUnknown   = "structure_unknown"        // no internal topic: nothing to build a structure on
	BlindNoPositionsOnLinks = "links_unproven"           // no position on a repartition: its reader is supposed
	BlindChainOrder         = "chain_order"              // two repartitions or more: the order of the chain is that of the names
)

// Topic is one topic of the cluster.
type Topic struct {
	Name       string
	Partitions int
	// Internal is a topic that Kafka keeps for itself (__consumer_offsets), not the internal
	// topics of an application, which Kafka does not mark.
	Internal bool
}

// Group is one consumer group.
type Group struct {
	Name         string
	State        string
	ProtocolType string
	Protocol     string
	Members      int
	// Reads are the topics the group has positions on or is assigned.
	Reads []string
}

// Lag is the lag of a group on a topic, in messages.
type Lag struct {
	Group string
	Topic string
	Lag   int64
}

// Input is what the deduction works on.
type Input struct {
	Topics []Topic
	Groups []Group
	// Lags are the lags of the groups by topic; LagsKnown is false when they could not be told
	// (a date without positions), then no lag is given.
	Lags      []Lag
	LagsKnown bool
	// Written maps an application to the topics that a producer attributed to it is known to
	// write. Nil when no producer is known: the outputs are then not seen. Only what is
	// already held is given: the deduction asks for nothing.
	Written map[string][]string
	// SeenGroups are the names of the groups seen in the last 15 days, the ones that are gone included: a group
	// that is gone does not give its topics to a shorter name.
	SeenGroups []string
	// Abandoned are the internal topics left by an old topology: out of everything that is computed.
	Abandoned map[string]bool
}

// Application is one Kafka Streams application: a group, and the topics that go with it.
type Application struct {
	Name       string     `json:"name"` // application.id, the group
	Confidence Confidence `json:"confidence"`
	Basis      string     `json:"basis"`
	State      string     `json:"state"`
	Members    int        `json:"members"`
	// Subtopologies are at least Repartitions+1, chained by the repartitions: the sub-topology
	// i writes the repartition i and the sub-topology i+1 reads it. The order is that of the
	// names of the repartitions, a supposition for any name that does not carry its number.
	Subtopologies []Subtopology `json:"subtopologies"`
	Repartitions  []Repartition `json:"repartitions"`
	Stores        []Store       `json:"stores"`
	// Sources are the topics the application reads outside its own: the positions of its group
	// that are not on its internal topics. Which sub-topology reads them is not known.
	Sources []Source `json:"sources"`
	// Written are the topics that the application writes, when WrittenSeen; else they are not
	// seen.
	Written     []string `json:"written"`
	WrittenSeen bool     `json:"written_seen"`
	// Lag is the lag of the group on all its topics; LagKnown is false when no lag could be
	// told.
	Lag      int64 `json:"lag"`
	LagKnown bool  `json:"lag_known"`
	// LagLeftOut is the lag that the group has on the internal topics judged abandoned, which Lag leaves out (the
	// consumer group counts it, the application does not); LagLeftOutTopics is how many topics hold it. Both are 0 when
	// nothing is left out, and mean nothing when LagKnown is false.
	LagLeftOut       int64 `json:"lag_left_out"`
	LagLeftOutTopics int   `json:"lag_left_out_topics"`
	// BehindMs is the largest age of its sources and repartitions, Read and Produced the sums over its sources alone;
	// nil when not dated, and for a sum when a source is missing from it.
	BehindMs *int64 `json:"behind_ms"`
	// BehindJudged is false when a topic with unread messages has no age and no other is late: the delay is not known.
	BehindJudged bool      `json:"behind_judged"`
	Read         *float64  `json:"read"`
	Produced     *float64  `json:"produced"`
	Anomalies    []Anomaly `json:"anomalies"`
	// Blind says what is not seen (the Blind codes).
	Blind []string `json:"blind"`
	// Supposed are the internal topics attached by their prefix alone, while another group seen could own them.
	Supposed []string `json:"supposed,omitempty"`
}

// Subtopology is one sub-topology of the chain. Partitions is the partitions of what it reads
// (the largest of its sources for the first), 0 when not known.
type Subtopology struct {
	Index      int `json:"index"`
	Partitions int `json:"partitions"`
	// Reads is the repartition it reads, empty for the first.
	Reads string `json:"reads,omitempty"`
	// Stores are the names of its stores.
	Stores []string `json:"stores"`
}

// Repartition is a topic repartition and the link it makes between two sub-topologies.
type Repartition struct {
	Topic      string `json:"topic"`
	Name       string `json:"name"` // without the application and the suffix
	Partitions int    `json:"partitions"`
	From       int    `json:"from"` // the sub-topology that writes it (supposed)
	To         int    `json:"to"`   // the sub-topology that reads it
	// Certain says that the group has positions on it: someone reads it. Otherwise the reader
	// is supposed.
	Certain bool `json:"certain"`
	// Lag is that of the group on it, the lag of the sub-topology To; it means nothing when LagKnown is false (no
	// position of the group read on the topic).
	Lag      int64 `json:"lag"`
	LagKnown bool  `json:"lag_known"`
	// BehindMs is the age of the oldest message not read, nil when not dated.
	BehindMs *int64 `json:"behind_ms"`
}

// Store is a state store, known by its changelog.
type Store struct {
	Name       string `json:"name"`
	Changelog  string `json:"changelog"`
	Partitions int    `json:"partitions"`
	// Subtopology is the one that holds it: the one that reads the repartition of the same
	// name, or else, approximately (Approx), one of the same partitions, the first.
	Subtopology int  `json:"subtopology"`
	Approx      bool `json:"approx"`
}

// Source is a topic read from outside the application.
type Source struct {
	Topic      string `json:"topic"`
	Partitions int    `json:"partitions"`
	// Lag, LagKnown and BehindMs as in Repartition.
	Lag      int64  `json:"lag"`
	LagKnown bool   `json:"lag_known"`
	BehindMs *int64 `json:"behind_ms"`
	// Read and Produced are what the group reads and what is written to the topic, in msg/s; nil when not measured.
	Read     *float64 `json:"read"`
	Produced *float64 `json:"produced"`
}

// Anomaly is a topic repartition, private to its application, that another group reads.
type Anomaly struct {
	Topic string `json:"topic"`
	Group string `json:"group"`
	Lag   int64  `json:"lag"`
}

// candidate is an application being deduced.
type candidate struct {
	group        *Group
	repartitions []string
	changelogs   []string
	supposed     []string
}

// Deduce gives the applications of the cluster, sorted by name. Its cost follows the size of
// the input: the topics that end like internal topics find their application by the prefixes
// of their name, looked up among the names of the groups; groups and topics are never crossed.
func Deduce(in Input) []Application {
	groups := make(map[string]*Group, len(in.Groups))
	for i := range in.Groups {
		groups[in.Groups[i].Name] = &in.Groups[i]
	}
	cands := map[string]*candidate{}
	get := func(g *Group) *candidate {
		c := cands[g.Name]
		if c == nil {
			c = &candidate{group: g}
			cands[g.Name] = c
		}
		return c
	}
	owner := map[string]string{} // internal topic -> application
	seen := seenSet(in)
	for i := range in.Topics {
		name := in.Topics[i].Name
		base, repartition, ok := internalBase(name)
		if !ok || in.Abandoned[name] {
			continue
		}
		a, ok := attach(base, groups, seen)
		if !ok {
			continue
		}
		g := groups[a.app]
		if g == nil {
			continue
		}
		c := get(g)
		if repartition {
			c.repartitions = append(c.repartitions, name)
		} else {
			c.changelogs = append(c.changelogs, name)
		}
		if a.supposed {
			c.supposed = append(c.supposed, name)
		}
		owner[name] = g.Name
	}
	for i := range in.Groups {
		if g := &in.Groups[i]; g.ProtocolType == consumerProtocolType && g.Protocol == streamAssignor {
			get(g)
		}
	}
	if len(cands) == 0 {
		return nil
	}

	// The readers of the repartitions that are not their application.
	anomalies := map[string][]Anomaly{}
	strangers := map[string]bool{}
	for i := range in.Groups {
		g := &in.Groups[i]
		for _, t := range g.Reads {
			if app, ok := owner[t]; ok && app != g.Name && IsRepartition(t) {
				anomalies[app] = append(anomalies[app], Anomaly{Topic: t, Group: g.Name})
				strangers[g.Name] = true
			}
		}
	}

	// The lags of the applications, and of the groups that read what they should not.
	lags := map[string]map[string]int64{}
	leftOut := map[string]map[string]int64{} // by group: the lag of the abandoned topics, which the lags above leave out
	if in.LagsKnown {
		for _, l := range in.Lags {
			if cands[l.Group] == nil && !strangers[l.Group] {
				continue
			}
			if in.Abandoned[l.Topic] {
				if cands[l.Group] != nil && l.Lag > 0 {
					if leftOut[l.Group] == nil {
						leftOut[l.Group] = map[string]int64{}
					}
					leftOut[l.Group][l.Topic] += l.Lag
				}
				continue
			}
			m := lags[l.Group]
			if m == nil {
				m = map[string]int64{}
				lags[l.Group] = m
			}
			m[l.Topic] += l.Lag
		}
	}

	topics := make(topicIndex, len(in.Topics))
	for i := range in.Topics {
		topics[in.Topics[i].Name] = &in.Topics[i]
	}

	out := make([]Application, 0, len(cands))
	for _, c := range cands {
		app := build(c, in, lags, anomalies[c.group.Name], topics)
		for _, l := range leftOut[app.Name] {
			app.LagLeftOut += l
			app.LagLeftOutTopics++
		}
		out = append(out, app)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// short is the name of an internal topic without its application and its suffix.
func short(topic, app, suffix string) string {
	return strings.TrimSuffix(strings.TrimPrefix(topic, app+"-"), suffix)
}

// topicIndex finds a topic by its name.
type topicIndex map[string]*Topic

func (x topicIndex) partitions(name string) int {
	if t := x[name]; t != nil {
		return t.Partitions
	}
	return 0
}

// kafkaInternal is a topic that Kafka keeps for itself.
func (x topicIndex) kafkaInternal(name string) bool {
	t := x[name]
	return t != nil && t.Internal
}

func build(c *candidate, in Input, lags map[string]map[string]int64, strange []Anomaly, topics topicIndex) Application {
	g := c.group
	app := Application{Name: g.Name, State: g.State, Members: g.Members, LagKnown: in.LagsKnown,
		Sources: []Source{}, Written: []string{}, Anomalies: []Anomaly{}}
	lagOf := lags[g.Name]
	slices.Sort(c.repartitions)
	slices.Sort(c.changelogs)
	if len(c.supposed) > 0 {
		slices.Sort(c.supposed)
		app.Supposed = c.supposed
	}

	// What the group reads, split into its own repartitions and the topics of others.
	own := map[string]bool{}
	for _, t := range c.repartitions {
		own[t] = true
	}
	for _, t := range c.changelogs {
		own[t] = true
	}
	reads := map[string]bool{}
	for _, t := range g.Reads {
		reads[t] = true
	}

	// The chain of sub-topologies and its links.
	app.Repartitions = make([]Repartition, len(c.repartitions))
	repartIndex := map[string]int{} // short name -> index of the repartition
	proven := 0
	for i, t := range c.repartitions {
		r := Repartition{Topic: t, Name: short(t, g.Name, repartitionSuffix), Partitions: topics.partitions(t),
			From: i, To: i + 1, Certain: reads[t]}
		r.Lag, r.LagKnown = lagOf[t]
		if r.Certain {
			proven++
		}
		app.Repartitions[i] = r
		repartIndex[r.Name] = i
	}
	app.Subtopologies = make([]Subtopology, len(c.repartitions)+1)
	for i := range app.Subtopologies {
		app.Subtopologies[i] = Subtopology{Index: i, Stores: []string{}}
		if i > 0 {
			app.Subtopologies[i].Reads = c.repartitions[i-1]
			app.Subtopologies[i].Partitions = app.Repartitions[i-1].Partitions
		}
	}

	// Sources: the topics read outside its own internal topics.
	for t := range reads {
		if own[t] || in.Abandoned[t] || topics.kafkaInternal(t) {
			continue
		}
		s := Source{Topic: t, Partitions: topics.partitions(t)}
		s.Lag, s.LagKnown = lagOf[t]
		app.Sources = append(app.Sources, s)
		app.Subtopologies[0].Partitions = max(app.Subtopologies[0].Partitions, topics.partitions(t))
	}
	slices.SortFunc(app.Sources, func(a, b Source) int { return strings.Compare(a.Topic, b.Topic) })

	// Stores: the changelogs, held by the sub-topology that reads the repartition of the same
	// name, else by a supposition.
	app.Stores = make([]Store, len(c.changelogs))
	for i, t := range c.changelogs {
		s := Store{Name: short(t, g.Name, changelogSuffix), Changelog: t, Partitions: topics.partitions(t)}
		if k, ok := repartIndex[s.Name]; ok {
			s.Subtopology = k + 1
		} else {
			s.Approx = len(app.Subtopologies) > 1
			for _, st := range app.Subtopologies {
				if s.Partitions > 0 && st.Partitions == s.Partitions {
					s.Subtopology = st.Index
					break
				}
			}
		}
		app.Stores[i] = s
		sub := &app.Subtopologies[s.Subtopology]
		sub.Stores = append(sub.Stores, s.Name)
	}

	// Confidence.
	switch {
	case g.ProtocolType == consumerProtocolType && g.Protocol == streamAssignor:
		app.Confidence, app.Basis = Certain, BasisAssignor
	case proven > 0:
		app.Confidence, app.Basis = Certain, BasisCommits
	default:
		app.Confidence, app.Basis = Probable, BasisNames
	}

	// Lag, outputs, anomalies.
	for _, l := range lagOf {
		app.Lag += l
	}
	if w := in.Written[g.Name]; len(w) > 0 {
		for _, t := range w {
			if !own[t] {
				app.Written = append(app.Written, t)
			}
		}
		slices.Sort(app.Written)
		app.Written = slices.Compact(app.Written)
		app.WrittenSeen = len(app.Written) > 0
	}
	for _, a := range strange {
		a.Lag = lags[a.Group][a.Topic]
		app.Anomalies = append(app.Anomalies, a)
	}
	slices.SortFunc(app.Anomalies, func(a, b Anomaly) int {
		if d := strings.Compare(a.Topic, b.Topic); d != 0 {
			return d
		}
		return strings.Compare(a.Group, b.Group)
	})

	app.Blind = []string{BlindStatelessNodes, BlindStoresWithoutLog, BlindSubtopologiesMin}
	if !app.WrittenSeen {
		app.Blind = append(app.Blind, BlindWritesUnseen)
	}
	if len(c.repartitions) == 0 && len(c.changelogs) == 0 {
		app.Blind = append(app.Blind, BlindStructureUnknown)
	}
	if len(c.repartitions) > proven {
		app.Blind = append(app.Blind, BlindNoPositionsOnLinks)
	}
	// A position on a repartition proves that the application reads it, not which sub-topology
	// writes it or reads it: with two or more, that is the order of the names.
	if len(c.repartitions) > 1 {
		app.Blind = append(app.Blind, BlindChainOrder)
	}
	return app
}
