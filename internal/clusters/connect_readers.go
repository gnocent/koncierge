package clusters

import (
	"cmp"
	"context"
	"slices"

	"koncierge/internal/connect"
	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// Who reads the topics of a connector (readers=1). Said from the input of the diagnosis; nothing is asked of Connect or of the cluster.

const (
	// connectTopicsDetailed bounds the topics of a connector whose readers are listed, connectReadersShown the readers of one.
	connectTopicsDetailed = 100
	connectReadersShown   = 20
)

// connectReaderOut is a consumer group that reads a topic of a connector; Own says it is the one of the sink.
type connectReaderOut struct {
	diag.TopicReader
	Own bool `json:"own,omitempty"`
	// Rate hides that of TopicReader: absent when the speed was not measured, which is not 0.
	Rate *float64 `json:"rate,omitempty"`
	// Loss is when the retention reaches what it has not read on the topic, or why that is not known; absent when nothing waits.
	Loss *diag.RetentionLeftOut `json:"loss,omitempty"`
}

// lossUnread is why a loss has no date when what waits was not read.
const lossUnread = "unread"

// lossOf is diag.RetentionLeft over the positions of a group, with what it does not say: that they were not all read, and that a
// retention by size may delete sooner. A known loss stands, read or not.
func lossOf(rows []diag.GroupLag, unread bool) *diag.RetentionLeftOut {
	out := diag.RetentionLeft(rows)
	bySize, hidden := false, ""
	for _, r := range rows {
		switch {
		case r.Unreadable != "":
			unread = true
			if hidden == "" || r.Topic < hidden {
				hidden = r.Topic
			}
		case r.Lag > 0 && r.BytesToo && !r.Compacted:
			bySize = true
		}
	}
	if unread && (out == nil || !out.Lost) {
		return &diag.RetentionLeftOut{Reason: lossUnread, Topic: hidden}
	}
	if out != nil {
		out.BytesToo = bySize
	}
	return out
}

// connectOthers counts the consumer groups, other than the one of the sink, that read the topics of a connector.
type connectOthers struct {
	Total int `json:"total"`
	Late  int `json:"late"`
}

// fillFlowReaders adds to the flows what the groups of the cluster say of their topics. Not done on the reading that follows a
// gesture, which is made again every second.
func (c *Cluster) fillFlowReaders(ctx context.Context, out *connectorOut, cn connect.Connector, readers bool) {
	if (cn.Type != connect.Source && !readers) || c.coll == nil || len(out.Flows) == 0 {
		return
	}
	snap := c.coll.Latest()
	if snap.Topology == nil {
		return
	}
	in, err := c.input(ctx, &view{Live: true, At: snap.Topology.At, Topology: snap.Topology, Snapshot: snap})
	if err != nil {
		c.log.Warn("connect: the readers of the topics could not be read", "cluster", c.Cfg.ID, "err", err)
		return
	}
	if cn.Type == connect.Source {
		markNoReader(out.Flows, in)
	}
	// Before the first reading of the positions, who reads is not known.
	if readers {
		addTopicFacts(out.Flows, in, snap.Offsets)
		if cn.Type == connect.Sink {
			out.Producers = c.sinkProducers(ctx, in.Topology, out.Flows)
		}
	}
	switch {
	case !readers:
	case snap.Offsets != nil:
		addTopicReaders(out, in)
	case cn.Type == connect.Sink:
		out.FirstLoss = &diag.RetentionLeftOut{Reason: lossUnread}
	}
}

// sinkProducers counts the distinct producers of the topics of a sink, from what is in memory (never waiting for a broker): nil
// unless every topic has answered, or beyond maxProducerPartitions partitions.
func (c *Cluster) sinkProducers(ctx context.Context, topo *source.Topology, flows []connectFlowOut) *int {
	topics, partitions := make([]string, len(flows)), 0
	for i, f := range flows {
		tp := topo.Topic(f.Topic)
		if tp == nil {
			return nil
		}
		topics[i], partitions = f.Topic, partitions+len(tp.Partitions)
	}
	if partitions > maxProducerPartitions {
		return nil
	}
	got := source.ProducerIDs(c.producers.latest(ctx, c.src, topics))
	if len(got) < len(topics) {
		return nil
	}
	ids := map[int64]bool{}
	for _, list := range got {
		for _, id := range list {
			ids[id] = true
		}
	}
	n := len(ids)
	return &n
}

// addTopicFacts says of each flow what its topic is. A compacted topic has no retention by age.
func addTopicFacts(flows []connectFlowOut, in diag.Input, off *source.OffsetsSample) {
	retention := map[string]int64{}
	for _, l := range in.Lags {
		if l.Retention > 0 {
			retention[l.Topic] = l.Retention
		}
	}
	for i := range flows {
		f := &flows[i]
		tp := in.Topology.Topic(f.Topic)
		if tp == nil {
			continue
		}
		f.Partitions, f.Compacted = len(tp.Partitions), isCompacted(tp)
		if off != nil {
			f.Kept = messagesKept(tp, off)
		}
		if m, ok := in.Means[f.Topic]; ok {
			f.MeanSize = &m
		}
		switch ms, ok := retention[f.Topic]; {
		case f.Compacted:
			f.RetentionMs = -1
		case ok:
			f.RetentionMs = ms
		case tp.ConfigUnread:
		case tp.RetentionMs == 0 && !tp.RetentionRead:
			f.RetentionMs = unresolvedRetentionMs(tp)
		default:
			f.RetentionMs = tp.RetentionMs
		}
	}
}

// addTopicReaders lists the readers of the topics of a connector, what is wrong first, its own always kept, and counts the others. A
// count of none is left out when groups may be missing.
func addTopicReaders(out *connectorOut, in diag.Input) {
	topics := make([]string, len(out.Flows))
	for i, f := range out.Flows {
		topics[i] = f.Topic
	}
	// One set aside from the judgements (stopped for days) still waits and loses: judged here, so that it counts late, is not
	// cut away, and keeps the date of its loss.
	in.Lags = slices.Clone(in.Lags)
	setAside := map[[2]string]bool{}
	for i, l := range in.Lags {
		if l.Abandoned && l.Lag > 0 {
			setAside[[2]string{l.Group, l.Topic}] = true
		}
		in.Lags[i].Abandoned = false
	}
	byTopic := diag.TopicReadersOf(in, topics)
	// Those that lost messages or were set aside come before the cut: a small lag would rank them after living ones.
	for topic, readers := range byTopic {
		rank := func(r diag.TopicReader) int {
			if r.Lost || setAside[[2]string{r.Group, topic}] {
				return 0
			}
			return 1
		}
		slices.SortStableFunc(readers, func(a, b diag.TopicReader) int { return cmp.Compare(rank(a), rank(b)) })
	}
	incomplete := in.Topology.GroupsIncomplete || in.GroupsMissing || in.Topology.GroupsHidden()

	late := map[string]bool{} // by consumer group, the others only
	for _, readers := range byTopic {
		for _, r := range readers {
			if r.Group != out.Group {
				late[r.Group] = late[r.Group] || r.Health == diag.StateWarn || r.Health == diag.StateBad
			}
		}
	}
	if len(late) > 0 || !incomplete {
		out.Others = &connectOthers{Total: len(late)}
		for _, l := range late {
			if l {
				out.Others.Late++
			}
		}
	}

	// The positions by consumer group and topic.
	rows := map[[2]string][]diag.GroupLag{}
	var own []diag.GroupLag
	for _, l := range in.Lags {
		if _, ok := byTopic[l.Topic]; ok {
			k := [2]string{l.Group, l.Topic}
			rows[k] = append(rows[k], l)
		}
		if out.Group != "" && l.Group == out.Group {
			own = append(own, l)
		}
	}
	lagMissing := out.Sink != nil && out.Sink.Lag == nil
	if out.Sink != nil {
		out.FirstLoss = lossOf(own, lagMissing)
	}

	for _, i := range detailedTopics(out.Flows, byTopic, out.Group) {
		f := &out.Flows[i]
		all := byTopic[f.Topic]
		f.ReadersPartial = incomplete
		if total := len(all); total > 0 || !incomplete {
			f.ReadersTotal = &total
		}
		shown := all[:min(len(all), connectReadersShown)]
		isOwn := func(r diag.TopicReader) bool { return out.Group != "" && r.Group == out.Group }
		if j := slices.IndexFunc(all, isOwn); j >= len(shown) {
			shown = append(slices.Clone(shown[:len(shown)-1]), all[j])
		}
		for _, r := range shown {
			mine := isOwn(r)
			// A reader without a lag (no position, or a lag not read) says so.
			pair := rows[[2]string{r.Group, f.Topic}]
			var speed *float64
			if len(pair) > 0 && !pair[0].RateUnknown && pair[0].Unreadable == "" {
				speed = &r.Rate
			}
			f.Readers = append(f.Readers, connectReaderOut{TopicReader: r, Own: mine, Rate: speed,
				Loss: lossOf(pair, r.Lag == nil || mine && lagMissing)})
		}
	}
	out.ReadersCut = max(len(out.Flows)-connectTopicsDetailed, 0)
}

// detailedTopics gives the flows to detail: those where the sink is late first, then those that receive the most.
func detailedTopics(flows []connectFlowOut, byTopic map[string][]diag.TopicReader, group string) []int {
	order := make([]int, len(flows))
	behind := make([]int, len(flows)) // 0: the sink is late there
	for i, f := range flows {
		order[i], behind[i] = i, 1
		if group == "" {
			continue
		}
		// A stopped group that is no longer judged has no health, and still waits.
		if slices.ContainsFunc(byTopic[f.Topic], func(r diag.TopicReader) bool {
			return r.Group == group && r.Health != diag.StateOK && r.Lag != nil && *r.Lag > 0
		}) {
			behind[i] = 0
		}
	}
	rate := func(i int) float64 {
		if r := flows[i].Rate; r != nil {
			return *r
		}
		return 0
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Or(cmp.Compare(behind[a], behind[b]), cmp.Compare(rate(b), rate(a))) })
	return order[:min(len(order), connectTopicsDetailed)]
}
