package clusters

import (
	"context"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/selfwatch"
	"koncierge/internal/source"
)

// RightsTargets gives the clusters whose authorized operations the health of Koncierge may ask of the brokers, in the order of the
// configuration. A cluster whose source does not answer that question (the simulator, but for the preset that plays a restricted account),
// or that did not start, has no reader: its rights are unknown.
func (r *Registry) RightsTargets() []selfwatch.RightsTarget {
	out := make([]selfwatch.RightsTarget, 0, len(r.list))
	for _, c := range r.list {
		out = append(out, c.rightsTarget())
	}
	return out
}

func (c *Cluster) rightsTarget() selfwatch.RightsTarget {
	t := selfwatch.RightsTarget{ID: c.Cfg.ID, Actions: c.Cfg.Actions.Enabled, SchemaTopic: c.schemaHistoryTopic(), SchemaDenied: c.schemaTopicDenied(), Account: c.principal()}
	if t.Account != "" && c.coll != nil {
		account := t.Account
		t.SuperUser = func() *bool { return superUserOf(c.coll.Latest().Topology, account) }
	}
	// "Recheck now" also tells the source to ask again, at its next cycle, for the objects that a broker refused (once an hour otherwise).
	if rc, ok := c.src.(source.Rechecker); ok {
		t.Recheck = rc.RecheckRefused
	}
	rr, ok := c.src.(source.RightsReader)
	if !ok || c.err != nil || c.coll == nil {
		return t
	}
	// Without a topology the groups are not known: the first reading waits for one (and a reading that was asked for before is made again).
	t.Ready = func() bool { return c.coll.Latest().Topology != nil }
	t.Read = func(ctx context.Context) (selfwatch.AuthorizedReading, error) {
		topo := c.coll.Latest().Topology
		ops, err := rr.AuthorizedOperations(ctx, describedGroups(topo))
		if err != nil {
			return selfwatch.AuthorizedReading{}, err
		}
		rd := readingOf(ops)
		rd.NoTopology = topo == nil
		return rd, nil
	}
	return t
}

// superUserOf says whether the account is in the super.users of the brokers: nil when they do not say, or when the account is not known.
func superUserOf(topo *source.Topology, account string) *bool {
	if account == "" {
		return nil
	}
	settings, _ := toldSettings(topo)
	return settings.SuperUser(account)
}

// describedGroups gives the names of the groups that the collection describes: a sample is drawn among them, by name, and the broker is asked
// nothing about the others. A group whose description failed or was refused (Undescribed) is not asked about again: that would be one more
// refusal in the log of the broker, for the sake of a sample.
func describedGroups(topo *source.Topology) []string {
	if topo == nil {
		return nil
	}
	var groups []string
	for _, g := range topo.Groups {
		if !g.Undescribed {
			groups = append(groups, g.Name)
		}
	}
	return groups
}

// readingOf turns what the client of Kafka reports into the plain values that the health judges.
func readingOf(ops *kafkaclient.AuthorizedOps) selfwatch.AuthorizedReading {
	if ops == nil {
		return selfwatch.AuthorizedReading{Err: "the brokers reported nothing"}
	}
	return selfwatch.AuthorizedReading{
		Err:     ops.Err,
		Cluster: ops.Cluster, ClusterKnown: ops.ClusterKnown,
		Topics: ops.Topics, TopicsKnown: ops.TopicsKnown,
		Groups: ops.Groups, GroupsKnown: ops.GroupsKnown, GroupsAsked: ops.GroupsAsked, GroupsTotal: ops.GroupsTotal,
	}
}
