package clusters

import (
	"slices"
	"strings"

	"koncierge/internal/chronicle"
	"koncierge/internal/source"
)

// Kinds and relations of the neighbours that a topology does not hold: they come from the last readings of Connect, of the
// registry and of the ACL.
const (
	kindSchema = "schema"
	kindACL    = "acl"

	relTiedTo    = "tied_to"    // a schema subject named after the topic, a connector that writes or reads it
	relCoveredBy = "covered_by" // the events of the ACL that cover the object
)

// topicLinks gives the connectors (by connectorTopics) and the schema subjects (by topicsOfSubject) that tie to a topic. An ACL is
// no neighbour: its name is that of a resource, and what covers a topic is told by the events of ACL, not by the objects.
func topicLinks(topo *source.Topology, topic string, connectors map[string][]string, subjects []string) (near []chronicle.Near) {
	for key, topics := range connectors {
		if slices.Contains(topics, topic) {
			near = append(near, chronicle.Near{Object: chronicle.Object{Kind: chronicle.KindConnector, Name: key}, Relation: relTiedTo})
		}
	}
	for _, s := range subjects {
		if names, _ := topicsOfSubject(topo, s); slices.Contains(names, topic) {
			near = append(near, chronicle.Near{Object: chronicle.Object{Kind: kindSchema, Name: s}, Relation: relTiedTo})
		}
	}
	slices.SortFunc(near, func(a, b chronicle.Near) int {
		return strings.Compare(a.Kind+"/"+a.Name, b.Kind+"/"+b.Name)
	})
	return near
}

// connectGroup is the consumer group of a sink connector: the one its configuration sets (consumer.override.group.id, read by
// connectorGroups), else "connect-" and its name (the default of Connect). A source has none ("" in groups).
func connectGroup(key string, groups map[string]string) string {
	if g, ok := groups[key]; ok {
		return g
	}
	_, name, _ := strings.Cut(key, "/")
	return "connect-" + name
}

// connectLinks gives what ties a connector to its topics and to its consumer group, and a group to the connectors that it is the
// consumer group of (arbitrage 5). A topology has none of it, as for topicLinks.
func connectLinks(topo *source.Topology, self chronicle.Object, connectors map[string][]string, groups map[string]string) (near []chronicle.Near) {
	switch self.Kind {
	case chronicle.KindConnector:
		for _, t := range connectors[self.Name] {
			near = append(near, chronicle.Near{Object: chronicle.Object{Kind: chronicle.KindTopic, Name: t}, Relation: relTiedTo})
		}
		if topo != nil {
			if g := connectGroup(self.Name, groups); g != "" && slices.ContainsFunc(topo.Groups, func(x source.Group) bool { return x.Name == g }) {
				near = append(near, chronicle.Near{Object: chronicle.Object{Kind: chronicle.KindGroup, Name: g}, Relation: relTiedTo})
			}
		}
	case chronicle.KindGroup:
		for key := range connectors {
			if connectGroup(key, groups) == self.Name {
				near = append(near, chronicle.Near{Object: chronicle.Object{Kind: chronicle.KindConnector, Name: key}, Relation: relTiedTo})
			}
		}
	}
	slices.SortFunc(near, func(a, b chronicle.Near) int {
		return strings.Compare(a.Kind+"/"+a.Name, b.Kind+"/"+b.Name)
	})
	return near
}
