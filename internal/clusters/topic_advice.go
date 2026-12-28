package clusters

import (
	"context"
	"slices"
	"strconv"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// topicAdvice gives the pill of the page of a topic and what to do about it. d is its distribution, nil at a past date.
// A topology or positions older than five minutes, or not read, are not advised on.
func (c *Cluster) topicAdvice(v *view, in diag.Input, tp *source.Topic, o *topicOut, silent bool, d *distribution, reads func(*source.Group) func(string, int32) diag.PartitionRead) (diag.ObjectState, []diag.Advice) {
	f := diag.TopicAdviceFacts{Topic: tp, Status: o.status, Past: !v.Live, Silent: silent,
		UserTopic: o.Nature == NatureUser, Compacted: o.Compacted, Team: o.Team}
	if !v.Live {
		return diag.TopicAdvice(in, f)
	}
	now := c.clk.Now().UnixMilli()
	f.Stale = !recent(now, v.Topology.At) || v.Snapshot.Offsets == nil || !recent(now, v.Snapshot.Offsets.At)
	if o.Usual != nil && o.Usual.Rate != nil {
		f.Rate, f.Usual = o.Usual.Rate.Now, o.Usual.Rate.Value
	}
	f.QuorumLost = diag.QuorumLost(in)
	if c.coll != nil {
		f.Incomplete = c.coll.Health().ReadingIncomplete != nil
		f.QuorumLost = f.QuorumLost || c.coll.ClusterChange() != nil
	}
	f.Connectors = map[string]string{}
	for connector, group := range c.connectorGroups() {
		if old, ok := f.Connectors[group]; !ok || connector < old {
			f.Connectors[group] = connector
		}
	}
	written := v.partitionRate()
	f.Unbalanced = map[string]bool{}
	f.Written, f.Reads = written, map[string]func(string, int32) diag.PartitionRead{}
	for _, name := range o.status.Bad {
		if g := v.Topology.Group(name); g != nil {
			if len(g.Members) > 0 && !f.Stale {
				f.Reads[name] = reads(g)
			}
			state := diag.MemberBalance(g, written).State
			f.Unbalanced[name] = state == diag.BalanceUnbalanced || state == diag.BalanceIdle
		}
	}
	if z, ok := diag.TopicSizes(v.Topology)[tp.Name]; ok {
		f.Bytes = &z.Bytes
	}
	if d != nil {
		for _, b := range d.RuleBroken {
			f.RuleBroken = append(f.RuleBroken, b.Partition)
		}
		f.Heavy, f.HeavyShare = heavyProduced(d)
	}
	return diag.TopicAdvice(in, f)
}

// memberReads gives what the page of a group reads of its partitions, live; nil when the pace could not be read.
func (h *handlers) memberReads(ctx context.Context, c *Cluster, v *view, in diag.Input, g *source.Group) func(string, int32) diag.PartitionRead {
	all := h.positionsOf(ctx, c, v, g, ownerOf(g), "")
	o := v.Snapshot.Offsets
	var rows []diag.GroupLag
	for _, l := range in.Lags {
		if l.Group == g.Name {
			rows = append(rows, l)
		}
	}
	withRetentionLeft(all, rows, func(topic string) map[int32]collector.Bracket { return c.commitDatesOf(g.Name, topic) }, o.At)
	return readOf(all)
}

// heavyProduced gives the partitions that stand out by what is produced into them, three at most, and their share of it.
func heavyProduced(d *distribution) (ids []int32, share float64) {
	i := slices.IndexFunc(d.Axes, func(a distAxis) bool { return a.Key == "produced" })
	if i < 0 {
		return nil, 0
	}
	axis, total, held := d.Axes[i], 0.0, 0.0
	values := map[string]float64{}
	for _, v := range axis.Values {
		values[v.ID] = v.Value
		total += v.Value
	}
	for _, id := range axis.Outliers[:min(len(axis.Outliers), 3)] {
		if n, err := strconv.ParseInt(id, 10, 32); err == nil {
			ids = append(ids, int32(n))
			held += values[id]
		}
	}
	if total <= 0 {
		return nil, 0
	}
	return ids, held / total
}
