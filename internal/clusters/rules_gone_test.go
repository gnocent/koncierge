package clusters

import (
	"testing"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
	"koncierge/internal/hostmetrics"
	"koncierge/internal/rules"
	"koncierge/internal/source"
)

// A broker taken out of the topology and a topic that is deleted leave a rule; a topic that exists but is not read does not.
func TestARemovedBrokerAndADeletedTopicAreGone(t *testing.T) {
	topo := &source.Topology{At: 1000, Brokers: []source.Broker{{ID: 1}}, Topics: []source.Topic{{Name: "kept"}}}
	s := &ruleSources{now: 1000, v: &view{Topology: topo}, agents: &collector.Agents{BrokersOn: true}}
	broker := s.gone(&rules.Rule{Def: rules.Metric{Name: "broker.network_idle", Scope: rules.ScopeBroker}})
	if !broker("2") || broker("1") {
		t.Errorf("broker: 2 gone %v, 1 gone %v", broker("2"), broker("1"))
	}
	topic := s.gone(&rules.Rule{Def: rules.Metric{Name: rules.TopicProduced, Scope: rules.ScopeTopic}})
	if !topic("deleted") || topic("kept") {
		t.Errorf("topic: deleted gone %v, kept gone %v", topic("deleted"), topic("kept"))
	}
}

// Agents taken out of the configuration measure nothing any more: what a rule on them held leaves, and is not "no longer measured" for ever.
func TestWhatAnAgentTakenOutMeasuredIsGone(t *testing.T) {
	s := &ruleSources{now: 1000, v: &view{Topology: &source.Topology{At: 1000, Brokers: []source.Broker{{ID: 1}}}}, agents: &collector.Agents{}}
	if gone := s.gone(&rules.Rule{Def: rules.Metric{Name: "broker.process_cpu", Scope: rules.ScopeBroker}}); !gone("1") {
		t.Error("the CPU of a broker is kept without an agent of the brokers")
	}
	if gone := s.gone(&rules.Rule{Def: rules.Metric{Name: "host.cpu_busy", Scope: rules.ScopeHost}}); !gone("kafka-a") {
		t.Error("the CPU of a machine is kept without an agent of the machines")
	}
	// The restarts are read in the log of the metadata: no agent needed.
	if gone := s.gone(&rules.Rule{Def: rules.Metric{Name: rules.BrokerRestarts24h, Scope: rules.ScopeBroker}}); gone("1") {
		t.Error("the restarts of a broker leave with the agents")
	}
}

func compiled(t *testing.T, spec rules.Spec) *rules.Rule {
	t.Helper()
	r, err := rules.Compile(spec)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// An object that the rule no longer aims at (except, match, brokers) is gone, the alert does not stay open on it.
func TestAnObjectTakenOutOfTheRuleIsGone(t *testing.T) {
	topo := &source.Topology{At: 1000, Brokers: []source.Broker{{ID: 1}, {ID: 2}}, Topics: []source.Topic{{Name: "kept"}, {Name: "tmp.x"}}}
	s := &ruleSources{now: 1000, v: &view{Topology: topo}, agents: &collector.Agents{BrokersOn: true, HostsOn: true, Hosts: []collector.HostAgent{{Name: "a", Brokers: []int32{2}, ValuesAt: 1000}}}}
	f := 1.0
	topic := s.gone(compiled(t, rules.Spec{Name: "t", Metric: rules.TopicBytes, Op: ">", Value: &f, Except: "^tmp"}))
	if !topic("tmp.x") || topic("kept") {
		t.Errorf("except: tmp.x gone %v, kept gone %v", topic("tmp.x"), topic("kept"))
	}
	broker := s.gone(compiled(t, rules.Spec{Name: "b", Metric: "broker.network_idle", Op: "<", Value: &f, Brokers: []int32{1}}))
	if !broker("2") || broker("1") {
		t.Errorf("brokers: 2 gone %v, 1 gone %v", broker("2"), broker("1"))
	}
	host := s.gone(compiled(t, rules.Spec{Name: "h", Metric: rules.HostCPUBusy, Op: ">", Value: &f, Brokers: []int32{1}}))
	if !host("a") {
		t.Error("a machine of the brokers that the rule does not aim at is kept")
	}
}

// A topic whose size limit is removed or that is compacted has no fill to measure; one whose configuration is not read does not.
func TestATopicWithoutASizeLimitAnyMoreIsGone(t *testing.T) {
	topo := &source.Topology{At: 1000, Topics: []source.Topic{
		{Name: "limited", RetentionBytes: 100}, {Name: "unlimited", RetentionBytes: -1}, {Name: "unread", ConfigUnread: true}}}
	s := &ruleSources{now: 1000, v: &view{Topology: topo}}
	gone := s.gone(&rules.Rule{Def: rules.Metric{Name: rules.TopicFillRatio, Scope: rules.ScopeTopic}})
	if gone("limited") || !gone("unlimited") || gone("unread") {
		t.Errorf("limited %v, unlimited %v, unread %v", gone("limited"), gone("unlimited"), gone("unread"))
	}
}

// A group that has no lag line while the positions were just read is gone; before the positions are read, it is not.
func TestAGroupWithoutLagAfterReadingThePositionsIsGone(t *testing.T) {
	topo := &source.Topology{At: 1000, Groups: []source.Group{{Name: "g"}, {Name: "old"}}}
	snap := collector.Snapshot{Offsets: &source.OffsetsSample{At: 1000}}
	s := &ruleSources{now: 1000, v: &view{Topology: topo, Snapshot: snap}, in: diag.Input{Lags: []diag.GroupLag{{Group: "g", Lag: 3}}}}
	gone := s.gone(&rules.Rule{Def: rules.Metric{Name: rules.GroupLagMessages, Scope: rules.ScopeGroup}})
	if gone("g") || !gone("old") {
		t.Errorf("g %v, old %v", gone("g"), gone("old"))
	}
	s = &ruleSources{now: 1000, v: &view{Topology: topo}}
	if s.gone(&rules.Rule{Def: rules.Metric{Name: rules.GroupLagMessages, Scope: rules.ScopeGroup}})("old") {
		t.Error("the positions are not read: the group is not measured, not gone")
	}
}

// A machine that answers without its processor or its flows (two readings needed) is not gone; a mount point it no longer
// reports is.
func TestAMachineWithoutItsProcessorIsNotGone(t *testing.T) {
	host := collector.HostAgent{Name: "a", ValuesAt: 1000, Values: map[hostmetrics.Key]float64{{Metric: collector.HostFSUsed, Item: "/data"}: 0.5}}
	s := &ruleSources{now: 1000, v: &view{}, agents: &collector.Agents{HostsOn: true, Hosts: []collector.HostAgent{host}}}
	if s.gone(&rules.Rule{Def: rules.Metric{Name: rules.HostCPUBusy, Scope: rules.ScopeHost}})("a") {
		t.Error("the CPU of a machine that answers is gone")
	}
	if s.gone(&rules.Rule{Def: rules.Metric{Name: rules.HostNetReceive, Scope: rules.ScopeHost}})("a") {
		t.Error("the flow of a machine that answers is gone")
	}
	fs := s.gone(&rules.Rule{Def: rules.Metric{Name: rules.HostFSUsed, Scope: rules.ScopeHost}})
	if fs("a:/data") || !fs("a:/old") {
		t.Errorf("/data gone %v, /old gone %v", fs("a:/data"), fs("a:/old"))
	}
}

// A group whose positions could not be read (coordinator mute, share group unreadable) has no lag line but is not gone.
func TestAGroupWhosePositionsFailedIsNotGone(t *testing.T) {
	topo := &source.Topology{At: 1000, Groups: []source.Group{{Name: "g"}, {Name: "mute"}}}
	snap := collector.Snapshot{Offsets: &source.OffsetsSample{At: 1000, GroupErrors: map[string]string{"mute": "coordinator 2 is not available"}}}
	s := &ruleSources{now: 1000, v: &view{Topology: topo, Snapshot: snap}, in: diag.Input{Lags: []diag.GroupLag{{Group: "g", Lag: 3}}}}
	gone := s.gone(&rules.Rule{Def: rules.Metric{Name: rules.GroupLagMessages, Scope: rules.ScopeGroup}})
	if gone("mute") {
		t.Error("a group that cannot be read is gone")
	}
}
