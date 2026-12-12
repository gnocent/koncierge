package sim

import (
	"fmt"
	"slices"
	"sort"
	"time"
)

// ChangeTopology plays a change of the topology of an application of Kafka Streams (a new version of its code): the
// topics in retired are no longer written (the leftovers of the old topology: they stay, with no producer), the
// repartitions among them are no longer read by the group (no partition dealt, its position stays where it was left
// and is still read), the topics in added are created, and those among them in read join what the group
// reads. A topic that nobody reads and that is written is a repartition that grows: GrowingRepartition.
func (c *Cluster) ChangeTopology(app string, retired []string, added []TopicSpec, read []string) error {
	c.mu.Lock()
	g := c.byGroup[app]
	c.mu.Unlock()
	if g == nil {
		return fmt.Errorf("sim: unknown group %q", app)
	}
	for _, name := range retired {
		if err := c.SetTopicRate(name, 0); err != nil {
			return err
		}
	}
	for _, ts := range added {
		if err := c.CreateTopic(ts); err != nil {
			return err
		}
	}
	c.sync()
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	c.reanchor(g, now)
	// A retired topic that the group reads is no longer dealt to any member, and its positions stay where they were
	// left: the group is Stable, no partition is assigned, the position does not move (the repartition is abandoned).
	for _, name := range retired {
		if tp := c.byName[name]; tp != nil && slices.Contains(g.topics, name) {
			if g.idle == nil {
				g.idle = map[string]bool{}
			}
			if g.frozen == nil {
				g.frozen = map[tpart]bool{}
			}
			if g.frozenAt.IsZero() {
				g.frozenAt = now.Truncate(g.period())
			}
			g.idle[name] = true
			for i := range tp.parts {
				g.frozen[tpart{name, tp.parts[i].id}] = true
			}
		}
	}
	for _, name := range read {
		tp := c.byName[name]
		if tp == nil {
			return fmt.Errorf("sim: unknown topic %q", name)
		}
		g.topics = append(g.topics, name)
		g.anchors[name] = c.initialAnchors(g, tp, now)
	}
	sort.Strings(g.topics)
	c.rebalanced(g, now, g.memberIDs, g.memberIDs)
	return nil
}

// GrowingRepartition is a repartition that nobody reads and that is still written: its start stands still (nothing
// is purged, as in a topology that no instance runs any more) and its end goes on. messages is the rate over the topic.
func GrowingRepartition(name string, partitions int, messages float64) TopicSpec {
	return TopicSpec{Name: name, Partitions: partitions, RF: 3, RateMsgsPerSec: messages, MsgBytes: 1024, Retention: 90 * 24 * time.Hour}
}
