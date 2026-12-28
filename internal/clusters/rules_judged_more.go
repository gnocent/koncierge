package clusters

import (
	"koncierge/internal/diag"
)

// measuredIf is the judgement of n objects, unmeasured when the pass has no value to judge them on.
func measuredIf(n int, has bool) judgement {
	if n == 0 {
		return judgement{}
	}
	return judgement{Watched: n, Unmeasured: !has}
}

// positionKinds are the problems judged on the committed positions, or on what is followed from them.
var positionKinds = []string{"stopped_with_lag", "growing_lag", "retention_risk", "group_late", "group_stuck", "group_rebalancing",
	"group_member_lagging", "members_unbalanced", "group_emptied", "group_no_position", "group_coordinator_lost", "no_reader", "producer_silent"}

// judgedMore adds to out the shipped problems about groups, topics, operations, the ecosystem and Koncierge itself.
func (c *Cluster) judgedMore(in diag.Input, out map[string]judgement) {
	topo := in.Topology
	groups, classic, consumer := len(topo.Groups), 0, 0
	for i := range topo.Groups {
		switch g := &topo.Groups[i]; {
		case g.Type == "consumer":
			consumer++
		case (g.Type == "" || g.Type == "classic") && g.ProtocolType != "":
			classic++
		}
	}
	lagged := measuredIf(groups, in.Lags != nil)
	out["stopped_with_lag"], out["growing_lag"], out["retention_risk"], out["group_late"] = lagged, lagged, lagged, lagged
	short := map[string]bool{} // the groups with a lag too young to have a trend
	for _, l := range in.Lags {
		if l.TrendUnknown {
			short[l.Group] = true
		}
	}
	if len(short) > 0 {
		out["growing_lag"] = judgement{Watched: max(groups-len(short), 0), Expected: groups, Unmeasured: true}
	}
	out["group_stuck"] = measuredIf(groups, len(in.Activity) > 0)
	out["group_rebalancing"] = measuredIf(groups, len(in.Rebalancing) > 0)
	out["group_member_lagging"] = measuredIf(consumer, len(in.Rebalancing) > 0)
	out["members_unbalanced"] = measuredIf(groups, len(in.Rates) > 0)
	out["group_emptied"] = measuredIf(groups, in.Seen != nil)
	out["group_no_position"] = watching(groups)
	out["group_coordinator_lost"] = watching(groups)
	out["eager_rebalances"] = watching(classic)

	topics, partitions := 0, 0
	for i := range topo.Topics {
		partitions += len(topo.Topics[i].Partitions)
		if !topo.Topics[i].Internal {
			topics++
		}
	}
	out["no_reader"] = measuredIf(topics, diag.NoReaderTopics(in) != nil)
	out["producer_silent"] = judgement{}
	if c.producerSilent().Enabled() && topics > 0 {
		out["producer_silent"] = valued(diag.JudgeableSilent(in)) // only a topic usually written to can fall silent
	}
	out["future_timestamp"] = judgement{}
	if c.futureAhead() > 0 {
		// No stamp ahead is the good case: what tells a measure is that stamps have been read at all.
		read, _, _ := c.coll.NewestTour()
		out["future_timestamp"] = measuredIf(topics, read > 0)
	}

	out["move_paused"], out["replay_paused"] = watching(1), watching(1)
	out["leadership_away"] = judgement{}
	if c.moves != nil {
		out["leadership_away"] = watching(partitions)
	}
	out["brokers_versions_mixed"] = judgement{}
	if len(topo.Brokers) > 1 {
		out["brokers_versions_mixed"] = valued(len(c.coll.Releases()))
	}

	c.judgedConnect(out)
	out["registry_unreachable"] = judgement{}
	if st := c.registryState(); st != nil {
		out["registry_unreachable"] = measuredIf(1, st.State != RegistryUnread)
	}
	rep := c.streamsLast()
	for _, k := range streamsCheckKinds {
		switch {
		case k.kind == diag.KindStreamsSingleCopy && len(topo.Brokers) < 2:
			out[k.kind] = judgement{}
		case rep == nil:
			out[k.kind] = judgement{Unmeasured: true}
		default:
			out[k.kind] = watching(len(rep.Apps))
		}
	}

	for _, kind := range []string{"collection_failed", "collection_partial", "storage_failed", "cluster_changed"} {
		out[kind] = watching(1)
	}
	out["quorum_unreadable"] = judgement{}
	if out["controller_lost"] != (judgement{}) { // KRaft
		out["quorum_unreadable"] = watching(1)
	}
	out["metadata_log_unreadable"] = judgement{}
	if c.coll.Health().MetaLog != nil {
		out["metadata_log_unreadable"] = watching(1)
	}
	out["cert_expiring"] = watching(len(c.coll.CertExpiries()))

	// Positions that are no longer read stay in the collection: the same age limit as the created rules.
	if o := c.coll.Latest().Offsets; o == nil || !recent(c.clk.Now().UnixMilli(), o.At) {
		for _, kind := range positionKinds {
			if j := out[kind]; j != (judgement{}) {
				j.Unmeasured = true
				out[kind] = j
			}
		}
	}
}

// judgedConnect judges the problems of the Kafka Connect clusters on their last readings.
func (c *Cluster) judgedConnect(out map[string]judgement) {
	tried, read := 0, 0
	connectors, dlq, counted := 0, 0, 0
	for _, cc := range c.connects {
		rd := cc.snapshot()
		if rd.tried {
			tried++
		}
		if rd.okAt != 0 && rd.err == nil {
			read++
		}
		connectors += len(rd.list)
		counted += len(rd.dlq)
		for _, cn := range rd.list {
			if dlqTopicOf(cn) != "" {
				dlq++
			}
		}
	}
	// One cluster left out, and nothing says that all is well.
	all := len(c.connects)
	out["connect_unreachable"] = measuredIf(all, tried == all)
	out["connect_worker_unusable"] = measuredIf(all, read == all)
	of := func(n int, has bool) judgement {
		if read < all {
			return judgement{Unmeasured: true}
		}
		return measuredIf(n, has)
	}
	out["connector_failed"] = of(connectors, true)
	out["connect_tasks_unassigned"] = of(connectors, true)
	out["connector_dlq"] = of(dlq, counted > 0)
}
