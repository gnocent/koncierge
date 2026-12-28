package clusters

import (
	"fmt"
	"net/http"
	"slices"
	"strings"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/model"
	"koncierge/internal/source"
)

// topicScope is what the filters by another object keep of the topics: those of a consumer group (group=G), those with a replica on one
// of some brokers (broker=1,2). The list of the topics, its curves and its partitioning take the same ones, so that they tell the same topics.
type topicScope struct {
	group   string
	ofGroup map[string]bool
	brokers []int32
}

// topicScopeOf reads the filters of the request. in is the reading of the view when the caller has it already; nil: it is read here, and
// only for a group.
func (c *Cluster) topicScopeOf(r *http.Request, v *view, in *diag.Input) (topicScope, error) {
	s := topicScope{group: r.URL.Query().Get("group")}
	var err error
	if s.brokers, err = brokersParam(r); err != nil || s.group == "" {
		return s, err
	}
	if in == nil {
		read, err := c.input(r.Context(), v)
		if err != nil {
			return s, err
		}
		in = &read
	}
	// The topics of a group are those of its row in the list of the groups: assigned to a member, or with a position.
	s.ofGroup = map[string]bool{}
	if g := v.Topology.Group(s.group); g != nil {
		var snap *collector.Snapshot
		if v.Live {
			snap = &v.Snapshot
		}
		for _, t := range summarizeGroup(g, snap, nil).Topics {
			s.ofGroup[t] = true
		}
	}
	for _, l := range in.Lags {
		if l.Group == s.group {
			s.ofGroup[l.Topic] = true
		}
	}
	return s, nil
}

// keeps says whether the filters let the topic through.
func (s topicScope) keeps(tp *source.Topic) bool {
	if s.group != "" && !s.ofGroup[tp.Name] {
		return false
	}
	return len(s.brokers) == 0 || slices.ContainsFunc(tp.Partitions, func(p source.Partition) bool {
		return slices.ContainsFunc(p.Replicas, func(id int32) bool { return slices.Contains(s.brokers, id) })
	})
}

// key tells one scope from another, for an answer that is kept by question.
func (s topicScope) key() string { return fmt.Sprintf("%q %v", s.group, s.brokers) }

// topicMatches is the free filter on a topic: its name, its family or its team contains the text (q, lower case, not empty: the family and
// the team of a topic are not looked for when nothing is asked).
func topicMatches(q, name, family, team string) bool {
	return slices.ContainsFunc([]string{name, family, team}, func(s string) bool { return strings.Contains(strings.ToLower(s), q) })
}

// familyKeeper is the free filter on a family: its name, or the name or the team of one of its topics (the internal ones apart) contains
// the text. A family kept is kept whole.
func familyKeeper(q string, topics []*source.Topic, families *model.Families, teamOf func(string) string) func(family string) bool {
	if q == "" {
		return func(string) bool { return true }
	}
	found := map[string]bool{}
	for _, tp := range topics {
		if f := families.Topic(tp.Name); !tp.Internal && !found[f] && topicMatches(q, tp.Name, "", teamOf(tp.Name)) {
			found[f] = true
		}
	}
	return func(f string) bool { return found[f] || strings.Contains(strings.ToLower(f), q) }
}
