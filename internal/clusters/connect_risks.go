package clusters

import (
	"koncierge/internal/connect"
	"koncierge/internal/source"
)

// The risky configurations of the connectors of a cluster (CON-20): the pure function of internal/connect, fed with what the
// background reading holds (the last reading of each Connect cluster, the topology, the subjects of the registry). Nothing here asks
// Connect, Kafka or the registry.

// riskFactsOf gives the facts around the connectors. subjectType says the type of the subject registered for a topic ("" when none is
// known); topo is nil while the topology is not read, which leaves every topic unknown.
func riskFactsOf(topo *source.Topology, subjectType func(topic string) string) connect.RiskFacts {
	if topo == nil {
		return connect.RiskFacts{}
	}
	facts := connect.RiskFacts{TopologyRead: true, Topics: make(map[string]connect.TopicFact, len(topo.Topics)), Brokers: len(topo.Brokers)}
	for i := range topo.Topics {
		tp := &topo.Topics[i]
		f := connect.TopicFact{Partitions: len(tp.Partitions), RetentionMs: tp.RetentionMs, RetentionRead: tp.RetentionRead && !tp.ConfigUnread}
		for j, p := range tp.Partitions {
			if j == 0 || len(p.Replicas) < f.Replication {
				f.Replication = len(p.Replicas)
			}
		}
		if subjectType != nil {
			f.SubjectType = subjectType(tp.Name)
		}
		facts.Topics[tp.Name] = f
	}
	return facts
}

// subjectTypeOf is the type of the value subject of a topic (<topic>-value) as the last detail read of the registry says it; "" when
// the subject is not listed, not detailed or deleted.
func (c *Cluster) subjectTypeOf(topic string) string {
	s := &c.schemaSt
	s.mu.Lock()
	defer s.mu.Unlock()
	if st := s.subject[topic+"-value"]; st != nil && st.ReadMs > 0 && !st.Detail.Deleted() {
		return st.Detail.Type
	}
	return ""
}

// connectRisks lists the risks of every connector of every Connect cluster of the cluster, from the last readings.
func (c *Cluster) connectRisks() ([]connect.Risk, bool) {
	var entries []connect.Entry
	for _, cc := range c.connects {
		for _, cn := range cc.snapshot().list {
			entries = append(entries, connect.Entry{Connect: cc.cfg.Name, Connector: cn})
		}
	}
	var topo *source.Topology
	if c.coll != nil {
		topo = c.coll.Latest().Topology
	}
	risks := connect.Risks(entries, riskFactsOf(topo, c.subjectTypeOf))
	if risks == nil {
		risks = []connect.Risk{}
	}
	return risks, topo != nil
}
