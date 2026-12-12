package clusters

import (
	"net/url"

	"koncierge/internal/diag"
)

func init() {
	builders["retention_risk.extend"] = perItem(extendRetention)
	builders["retention_risk.skip"] = perItem(skipStalled)
	builders["group_stuck.skip"] = perItem(skipStalled)
	builders["growing_lag.partitions"] = perItem(morePartitions)
	builders["members_unbalanced.partitions"] = perItem(evenPartitions)
	builders["stopped_with_lag.delete"] = perItem(deleteAbandoned)
}

func esc(s string) string { return url.PathEscape(s) }

// extendRetention lengthens the retention of the topic of a group that the retention is about to catch: the one with the least time
// left. It pushes the date back, it removes nothing: the new retention is at least half as long again, and covers the time missing
// to empty the lag when the group empties it (the lag does not rise), rounded up to a whole day. A retention in bytes that is set
// grows in the same proportion; local.retention.ms (tiered storage) is never touched.
func extendRetention(rc *remedyCtx, is FleetIssue, it diag.Item) (Prepared, bool) {
	var row *diag.GroupLag
	var left int64
	for i := range rc.in.Lags {
		g := &rc.in.Lags[i]
		if g.Group != it.Name || !diag.AtRisk(*g) || g.Retention <= 0 {
			continue
		}
		var age int64
		if g.Behind != nil {
			age = g.Behind.Age()
		}
		if l := g.Retention - age; row == nil || l < left || (l == left && g.Topic < row.Topic) {
			row, left = g, l
		}
	}
	if row == nil {
		return Prepared{Reason: reasonNotSeen}, true
	}
	tp := rc.in.Topology.Topic(row.Topic)
	if tp == nil {
		return Prepared{Reason: reasonNotSeen}, true
	}
	cur := row.Retention
	next := cur + cur/2
	params := map[string]any{"topic": row.Topic, "from_ms": cur}
	if it.DrainMs > 0 && it.Trend != diag.TrendRising {
		missing := max(it.DrainMs-left, 0)
		params["missing_ms"] = missing
		next = max(next, cur+missing+missing/2)
	}
	next = ceilDay(next)
	params["to_ms"] = next
	cfg := map[string]*string{"retention.ms": msString(next)}
	if tp.RetentionBytes > 0 {
		cfg["retention.bytes"] = msString(scaled(tp.RetentionBytes, next, cur))
	}
	// The room it costs, as Koncierge estimates it: what the topic takes in over the added time, for every copy.
	if bps := bytesPerSecond(rc, row.Topic); bps > 0 {
		copies := int64(1)
		if len(tp.Partitions) > 0 {
			copies = int64(len(tp.Partitions[0].Replicas))
		}
		params["extra_bytes"] = int64(bps * float64(next-cur) / 1000 * float64(copies))
	}
	return Prepared{Kind: actTopicConfig, Body: &actionBody{Kind: actTopicConfig, Topic: row.Topic, Config: cfg}, Page: "t/" + esc(row.Topic), Params: params}, true
}

// bytesPerSecond is what a topic takes in, from its rate over the last 24 hours (the speed of the last readings when the series
// does not go back that far) and the mean size of its messages; 0 when either is unknown.
func bytesPerSecond(rc *remedyCtx, topic string) float64 {
	if r, ok := rc.rates24[topic]; ok && r > 0 {
		return r * float64(rc.in.Means[topic])
	}
	if rc.in.RateUnknown[topic] {
		return 0
	}
	return rc.in.Rates[topic] * float64(rc.in.Means[topic])
}

// skipStalled jumps over the first message of the partition of the group that has not moved for the longest: the jump of the
// crossing, with its preview (a group with members is refused there, and says so). Without a partition named by the stalls (only
// the captures judged the group), no gesture.
func skipStalled(rc *remedyCtx, is FleetIssue, it diag.Item) (Prepared, bool) {
	for _, s := range rc.in.Activity[it.Name].Stalled {
		if s.Partition == nil {
			continue
		}
		body := &actionBody{Kind: actOffsetsSkip, Group: it.Name, Parts: []topicParts{{Topic: s.Topic, Partitions: []int32{*s.Partition}}}, To: "shift:+1"}
		return Prepared{Kind: actOffsetsSkip, Body: body, Page: "g/" + esc(it.Name) + "/t/" + esc(s.Topic),
			Params: map[string]any{"topic": s.Topic, "partition": *s.Partition}}, true
	}
	return Prepared{}, false
}

// morePartitions doubles the partitions of the topic where a group's lag grows the most, only when its members are at least as many as
// the partitions (so that the new ones can be read) and it is not a share group (which spreads by record, not by partition).
func morePartitions(rc *remedyCtx, is FleetIssue, it diag.Item) (Prepared, bool) {
	grp := rc.in.Topology.Group(it.Name)
	if grp == nil || grp.Type == "share" {
		return Prepared{}, false
	}
	var best *diag.GroupLag
	for i := range rc.in.Lags {
		if g := &rc.in.Lags[i]; g.Group == it.Name && g.Growing && (best == nil || g.Lag > best.Lag || (g.Lag == best.Lag && g.Topic < best.Topic)) {
			best = g
		}
	}
	if best == nil {
		return Prepared{Reason: reasonNotSeen}, true
	}
	tp := rc.in.Topology.Topic(best.Topic)
	if tp == nil {
		return Prepared{Reason: reasonNotSeen}, true
	}
	n := len(tp.Partitions)
	if n == 0 || len(grp.Members) < n {
		return Prepared{}, false
	}
	return Prepared{Kind: actTopicPartitions, Body: &actionBody{Kind: actTopicPartitions, Topic: best.Topic, Partitions: int32(2 * n)},
		Page: "t/" + esc(best.Topic), Params: map[string]any{"topic": best.Topic, "from": n, "to": 2 * n, "members": len(grp.Members)}}, true
}

// evenPartitions adds partitions to the only topic of a group whose members are unbalanced because the split in whole partitions
// allows no better: up to the next multiple of the number of members. A group of several topics, a share group and any other cause:
// no gesture (the assignor or the instances are changed outside Koncierge).
func evenPartitions(rc *remedyCtx, is FleetIssue, it diag.Item) (Prepared, bool) {
	grp := rc.in.Topology.Group(it.Name)
	if it.Cause != diag.CausePartitions || grp == nil || grp.Type == "share" || len(grp.Members) < 2 {
		return Prepared{}, false
	}
	topic := ""
	for i := range rc.in.Lags {
		if g := &rc.in.Lags[i]; g.Group == it.Name {
			if topic != "" && topic != g.Topic {
				return Prepared{}, false
			}
			topic = g.Topic
		}
	}
	if topic == "" {
		return Prepared{Reason: reasonNotSeen}, true
	}
	tp := rc.in.Topology.Topic(topic)
	if tp == nil {
		return Prepared{Reason: reasonNotSeen}, true
	}
	n, m := len(tp.Partitions), len(grp.Members)
	to := (n/m + 1) * m
	if n == 0 {
		return Prepared{}, false
	}
	return Prepared{Kind: actTopicPartitions, Body: &actionBody{Kind: actTopicPartitions, Topic: topic, Partitions: int32(to)},
		Page: "t/" + esc(topic), Params: map[string]any{"topic": topic, "from": n, "to": to, "members": m}}, true
}

// deleteAbandoned removes a group that nobody reads and whose position has not moved for longer than alerts.abandoned_days: only then.
func deleteAbandoned(rc *remedyCtx, is FleetIssue, it diag.Item) (Prepared, bool) {
	rows := 0
	for _, g := range rc.in.Lags {
		if g.Group != it.Name {
			continue
		}
		if !g.Abandoned {
			return Prepared{}, false
		}
		rows++
	}
	if rows == 0 {
		return Prepared{}, false
	}
	return Prepared{Kind: actGroupDelete, Body: &actionBody{Kind: actGroupDelete, Group: it.Name}, Page: "g/" + esc(it.Name)}, true
}
