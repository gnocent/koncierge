package sim

import (
	"slices"
	"time"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// ELRFeature is the feature that makes a Kafka 4.x cluster keep the eligible leader replicas.
const ELRFeature = "eligible.leader.replicas.version"

// PinnedPartition fixes the state of a partition as the cluster reports it, whatever its brokers
// do: the leader, the ISR and, as a Kafka 4.x with the ELR feature finalized tells them, the
// eligible leader replicas and the last known ones (never nil there: read, and possibly empty).
// A partition is not elected again while it is pinned, so a preset uses it for a state to show,
// not one to run: the production goes on, the reading says what is pinned.
type PinnedPartition struct {
	Topic        string
	Partition    int32
	Leader       int32 // -1: offline
	ISR          []int32
	ELR          []int32
	LastKnownELR []int32
}

// kafka4Cluster gives the preset kafka4 the cluster of Kafka 4.x: finalized features and eligible leader replicas (the dedicated controllers that do not answer are the presets controllers-down and controllers-down2, controllers.go; the isolated broker is the preset fenced, below).
func kafka4Cluster(s *Spec) {
	s.Features = &kafkaclient.Features{
		Levels: map[string]int16{
			"metadata.version": 33, ELRFeature: 1, "group.version": 1,
			"share.version": 2, "streams.version": 1, "transaction.version": 2,
		},
		MetadataVersion: "4.4-IV2",
	}
	// Five partitions in the five states of the ELR (maquette kafka4 §3), RF 3, min ISR 2.
	const orders = "prod.paiements.ordres-v2"
	s.Topics = append(s.Topics, TopicSpec{
		Name: orders, MinISR: 2, Messages: 8_400_000,
		Assignment: [][]int32{{1, 2, 3}, {1, 2, 3}, {1, 2, 3}, {1, 2, 3}, {1, 2, 3}},
	})
	s.Pinned = append(s.Pinned,
		PinnedPartition{Topic: orders, Partition: 0, Leader: 1, ISR: []int32{1, 2, 3}},                         // healthy
		PinnedPartition{Topic: orders, Partition: 1, Leader: 1, ISR: []int32{1}, ELR: []int32{2}},              // under the min ISR, 2 can take over
		PinnedPartition{Topic: orders, Partition: 2, Leader: -1, ELR: []int32{2, 3}, LastKnownELR: []int32{2}}, // offline, 2 or 3 bring it back
		PinnedPartition{Topic: orders, Partition: 3, Leader: -1, LastKnownELR: []int32{1}},                     // offline, no ELR: only 1 can
		PinnedPartition{Topic: orders, Partition: 4, Leader: -1, ELR: []int32{3}},                              // offline, 3 brings it back
	)
}

// readELR applies what the spec says of the ELR to a reading (mu held): the pinned partitions take
// their state, and, as the source of a real cluster does, a topic that has a partition without a
// leader or under its min ISR has the ELR of all its partitions read, empty when it holds none.
// Nothing is added to a cluster that announces no ELR feature.
func (c *Cluster) readELR(t *source.Topology) {
	if len(c.pinned) == 0 && !c.features.AtLeast(ELRFeature, 1) {
		return
	}
	for _, pin := range c.pinned {
		tp := t.Topic(pin.Topic)
		if tp == nil || int(pin.Partition) >= len(tp.Partitions) {
			continue
		}
		p := &tp.Partitions[pin.Partition]
		p.Leader, p.ISR = pin.Leader, orEmpty(pin.ISR)
		p.ELR, p.LastKnownELR = orEmpty(pin.ELR), orEmpty(pin.LastKnownELR)
	}
	if !c.features.AtLeast(ELRFeature, 1) {
		return
	}
	for i := range t.Topics {
		tp := &t.Topics[i]
		degraded := false
		for _, p := range tp.Partitions {
			degraded = degraded || p.Leader < 0 || int32(len(p.ISR)) < max(tp.MinISR, 1)
		}
		if !degraded {
			continue
		}
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			p.ELR, p.LastKnownELR = orEmpty(p.ELR), orEmpty(p.LastKnownELR)
		}
	}
}

// orEmpty is never nil: a list that was read.
func orEmpty(ids []int32) []int32 {
	if ids == nil {
		return []int32{}
	}
	return ids
}

// fencedAfter is when the preset fenced sets its two brokers aside.
const fencedAfter = 5 * time.Minute

// fencedSpec is small with broker 4 isolated and broker 9 lost, side by side on the map: the first
// still runs (the metadata does not list it, it answers when it is reached directly), the second is
// stopped. It is a preset of its own: an isolated broker in kafka4 would add problems to a cluster
// that other specs read. The two are set aside after five minutes, to be started in the past
// (sim_replay): both were listed before, so that the map knows their hosts and racks.
func fencedSpec() Spec {
	s := smallSpec()
	s.Script = append(s.Script, Step{After: fencedAfter, Do: func(c *Cluster) {
		_ = c.BrokerFenced(4)
		_ = c.BrokerDown(9)
	}})
	return s
}

// BrokerFenced isolates a broker: it runs and answers when it is reached directly, but the
// controller has set it aside. The reading does not list it, tells it in Topology.Fenced, and, as
// for a stopped broker, it leads no partition and its replicas are out of the ISR. BrokerUp brings
// it back to the metadata.
func (c *Cluster) BrokerFenced(id int32) error {
	if err := c.BrokerDown(id); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !slices.Contains(c.fenced, id) {
		c.fenced = append(c.fenced, id)
		slices.Sort(c.fenced)
	}
	return nil
}

// readFenced tells the isolated brokers that are still set aside (mu held), from the moment they
// were: with their address, their rack and the answer of DescribeCluster that marks them fenced.
func (c *Cluster) readFenced(t *source.Topology) {
	for _, id := range c.fenced {
		b := c.byID[id]
		if b == nil || b.up {
			continue
		}
		yes := true
		t.Fenced = append(t.Fenced, source.Fenced{ID: id, Host: b.host, Port: b.port, Rack: b.rack, Since: b.downSince.UnixMilli(), IsFenced: &yes})
	}
}
