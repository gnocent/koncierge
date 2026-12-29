package clusters

import (
	"slices"
	"strconv"
	"strings"

	"koncierge/internal/collector"
	"koncierge/internal/rules"
	"koncierge/internal/source"
)

// stamp gives each reading the date at which its value was measured, so that a rule lasts between two measures and not
// between two steps that read the same one. A value that has no date of its own (a count of returns, a reading
// worked out from the series) keeps none, and counts at the date of the step.
func (s *ruleSources) stamp(r *rules.Rule, readings []rules.Reading) {
	if r.Relative() && r.Vs != rules.VsPeers {
		return
	}
	var dates map[string]int64
	var one int64
	switch r.Def.Scope {
	case rules.ScopeBroker:
		if r.Def.Name == rules.BrokerRestarts24h {
			return
		}
		dates = map[string]int64{}
		for _, b := range s.agentsNow().Brokers {
			dates[b.Name] = b.ValuesAt
		}
		// The time of a follower is that of the brokers that wait for it: its own agent may be mute, the alert goes on.
		if r.Def.Name == rules.BrokerSlowWriteMs {
			for id, at := range s.writesVerdict(r.Value).dates {
				name := strconv.Itoa(int(id))
				dates[name] = max(dates[name], at)
			}
		}
	case rules.ScopeHost:
		dates = map[string]int64{}
		for _, h := range s.agentsNow().Hosts {
			dates[h.Name] = h.ValuesAt
		}
	case rules.ScopeGroup:
		one = s.offsetsAt()
	default:
		if r.Def.Name == rules.TopicProduced {
			one = s.offsetsAt()
		} else if s.v.Topology != nil {
			one = s.v.Topology.At
		}
	}
	for i := range readings {
		if dates == nil {
			readings[i].At = one
			continue
		}
		host, _, _ := strings.Cut(readings[i].Object, ":")
		readings[i].At = dates[host]
	}
}

func (s *ruleSources) offsetsAt() int64 {
	if o := s.v.Snapshot.Offsets; o != nil {
		return o.At
	}
	return 0
}

// gone says, for a rule, whether an object that has no reading no longer is what the rule judges: an object that the rule
// does not aim at any more (its match, its exceptions, its brokers or its team changed), a broker that the topology no longer
// lists, a topic or a group that is no longer there, a machine that is no longer followed, or one that answers without it
// (a mount point, a disk or an interface that is gone), a topic that has no longer what the metric measures (its size limit
// removed), a group that has no lag any more, or any of them once the configuration reads no agent of its kind. What cannot be
// told (the topology or the machine not read now) is not gone: the object is not measured.
func (s *ruleSources) gone(r *rules.Rule) func(string) bool {
	topo := s.v.Topology
	known := topo != nil && s.fresh(topo.At)
	return func(object string) bool {
		switch r.Def.Scope {
		case rules.ScopeBroker:
			id, err := strconv.Atoi(object)
			if err == nil && !r.WantsBroker(int32(id)) {
				return true
			}
			// Nothing will measure it again: the configuration has no agent of the brokers any more.
			if r.Def.Name != rules.BrokerRestarts24h && !s.agentsNow().BrokersOn {
				return true
			}
			return err == nil && known && !slices.ContainsFunc(topo.Brokers, func(b source.Broker) bool { return int(b.ID) == id })
		case rules.ScopeHost:
			if !r.Wants(object) {
				return true
			}
			host, item, hasItem := strings.Cut(object, ":")
			agents := s.agentsNow()
			if !agents.HostsOn {
				return true
			}
			for _, h := range agents.Hosts {
				if h.Name != host {
					continue
				}
				if !r.WantsAny(h.Brokers) {
					return true
				}
				// The processor and the flows of a machine need two readings: a machine that answers without them is not gone.
				return hasItem && s.present(h.ValuesAt) && !hasItem0(h, item)
			}
			return len(agents.Hosts) > 0
		case rules.ScopeGroup:
			if !r.Wants(object) {
				return true
			}
			if s.offsetsFresh() {
				// A group whose positions could not be read has no lag line and is not gone: it is not measured.
				_, unread := s.v.Snapshot.Offsets.GroupErrors[object]
				if _, ok := s.groupSums()[object]; !ok && !unread {
					return true
				}
			}
			return known && !topo.GroupsIncomplete && !slices.ContainsFunc(topo.Groups, func(g source.Group) bool { return g.Name == object })
		default:
			if !r.Wants(object) {
				return true
			}
			if !known {
				return false
			}
			i := slices.IndexFunc(topo.Topics, func(t source.Topic) bool { return t.Name == object })
			// A topic whose size limit is removed, or that is compacted or tiered, has no fill to measure.
			return i < 0 || r.Def.Name == rules.TopicFillRatio && topicHasNoFill(&topo.Topics[i])
		}
	}
}

// hasItem0 says whether a machine reads anything of a mount point, a device or an interface.
func hasItem0(h collector.HostAgent, item string) bool {
	for k := range h.Values {
		if k.Item == item {
			return true
		}
	}
	return false
}

// topicHasNoFill says that the configuration of a topic, read, leaves it without a size limit that can be filled.
func topicHasNoFill(tp *source.Topic) bool {
	return !tp.ConfigUnread && (tp.RetentionBytes <= 0 || tp.RemoteStorage || isCompacted(tp))
}
