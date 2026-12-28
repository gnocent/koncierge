package clusters

import (
	"koncierge/internal/dashboard"
	"koncierge/internal/diag"
)

// withMeans gives the mean size of a message beside a rate of messages (the client writes the bytes from it): to each object of a
// block, and to the thread and the calendar, which name one. For a topic it is the mean size of its messages, for a consumer group
// what it reads in bytes over what it reads in messages. Of one cluster, live only, and never when a part of it is not known: no
// figure, not a zero.
func (h *handlers) withMeans(b dashboard.Block, out *blockData) {
	if (b.Form != "thread" && b.Measure != "topic_rate" && b.Measure != "group_read") || len(b.Clusters) != 1 || (b.Object != dashboard.ObjTopic && b.Object != dashboard.ObjGroup) {
		return
	}
	c, ok := h.reg.Get(b.Clusters[0])
	if !ok || c.coll == nil {
		return
	}
	snap := c.coll.Latest()
	if snap.Topology == nil || snap.Offsets == nil {
		return
	}
	means := c.topicMeans(snap.Topology, snap.Offsets)
	var lags map[string][]diag.GroupLag // by group, those that the block shows only
	if b.Object == dashboard.ObjGroup {
		lags = make(map[string][]diag.GroupLag, len(out.Objects)+1)
		for _, o := range out.Objects {
			lags[o.Name] = nil
		}
		for _, n := range b.Select.Names {
			lags[n] = nil
		}
		live := c.coll.Live()
		for _, l := range live.Lags {
			if _, shown := lags[l.Group]; shown {
				lags[l.Group] = append(lags[l.Group], l)
			}
		}
		for g, rows := range lags {
			lags[g] = withoutIdleRates(rows, snap.Topology, live.Manual, true)
		}
	}
	mean := func(name string) *float64 {
		if b.Object == dashboard.ObjGroup {
			return groupMean(lags[name], means)
		}
		if m, ok := means[name]; ok && m > 0 {
			f := float64(m)
			return &f
		}
		return nil
	}
	for i := range out.Objects {
		out.Objects[i].MeanSize = mean(out.Objects[i].Name)
	}
	if len(b.Select.Names) == 0 {
		return
	}
	if out.Thread != nil {
		out.Thread.MeanSize = mean(b.Select.Names[0])
	}
	if out.Calendar != nil {
		out.Calendar.MeanSize = mean(b.Select.Names[0])
	}
}

// groupMean is what a group reads in bytes over what it reads in messages; nil when a topic it reads has no mean size or no speed.
func groupMean(rows []diag.GroupLag, means map[string]int64) *float64 {
	var o groupOut
	o.addBytes(rows, means)
	var read float64
	for _, l := range rows {
		if !l.RateUnknown {
			read += l.Rate
		}
	}
	if o.ReadBytes == nil || o.BytesPartial || read <= 0 {
		return nil
	}
	m := *o.ReadBytes / read
	return &m
}
