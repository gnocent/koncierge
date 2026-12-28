package clusters

import (
	"slices"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// cleanupReaders gives, by topic, the consumer groups that have a commit, a lag or an assigned partition on it. known is
// false when one of them may be missing: positions not read, groups not listed, or a group that nothing tells the topics of.
func cleanupReaders(din diag.Input, off *source.OffsetsSample) (map[string][]string, bool) {
	out := map[string][]string{}
	add := func(topic, group string) { out[topic] = append(out[topic], group) }
	if off != nil {
		for group, topics := range off.Commits {
			for topic := range topics {
				add(topic, group)
			}
		}
	}
	for _, l := range din.Lags {
		add(l.Topic, l.Group)
	}
	for _, g := range din.Topology.Groups {
		for _, m := range g.Members {
			for topic := range m.Assigned {
				add(topic, g.Name)
			}
		}
	}
	// A live consumer group with no position, lag or partition may be rebalancing over positions it keeps elsewhere: it
	// may read any topic. The groups of Connect and of the registries have members and read none.
	read := map[string]bool{}
	for _, groups := range out {
		for _, g := range groups {
			read[g] = true
		}
	}
	mute := slices.ContainsFunc(din.Topology.Groups, func(g source.Group) bool {
		return len(g.Members) > 0 && (g.ProtocolType == "consumer" || g.ProtocolType == "") && !read[g.Name]
	})
	for topic, groups := range out {
		slices.Sort(groups)
		out[topic] = slices.Compact(groups)
	}
	known := off != nil && !commitsUnread(off) && len(off.GroupErrors) == 0 && !mute && !diag.ReadersUnknown(din)
	return out, known
}
