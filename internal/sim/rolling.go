package sim

import (
	"fmt"
	"time"
)

// Rolling restart of the preset rolling: the first machine stops after rollingStart, stays stopped rollingDown, and the next
// one stops rollingEvery after the previous one stopped (the time to catch up in between).
const (
	rollingStart = 30 * time.Second
	rollingDown  = 45 * time.Second
	rollingEvery = 150 * time.Second
)

// rollingSpec is a cluster of twelve brokers on three racks of two machines of two brokers, whose operator restarts the six
// machines one after the other (the scenario of an operation declared in Koncierge, v31, F2): each is stopped 45 s, then its
// replicas catch up. The automatic rebalance of the leaders is off, so the leaders do not come back by themselves; a topic has a
// minimum equal to its factor (ledger: any machine stopped puts its partitions under it, the case the advice counts apart).
func rollingSpec() Spec {
	s := Spec{
		Seed:              7,
		MachinesPerRack:   2,
		BrokersPerMachine: 2,
		BrokerConfig:      map[string]string{"auto.leader.rebalance.enable": "false"},
		Topics: []TopicSpec{
			{Name: "__consumer_offsets", Partitions: 50, RF: 3, Compact: true, Internal: true},
			{Name: "orders", Partitions: 24, RF: 3, Messages: 20000, MsgBytes: 1024},
			{Name: "clickstream", Partitions: 24, RF: 3, RateMsgsPerSec: 60},
			{Name: "ledger", Partitions: 6, RF: 3, MinISR: 3, Messages: 600},
		},
		Groups: []GroupSpec{{Name: "billing", Topics: []string{"orders"}, Members: 2}},
	}
	for i, m := range []string{"kafka-a1", "kafka-a2", "kafka-b1", "kafka-b2", "kafka-c1", "kafka-c2"} {
		name := m
		at := rollingStart + time.Duration(i)*rollingEvery
		s.Script = append(s.Script,
			Step{After: at, Do: func(c *Cluster) { _ = c.MachineDown(name) }},
			Step{After: at + rollingDown, Do: func(c *Cluster) { _ = c.MachineUp(name) }})
	}
	return s
}

// SetBrokerConfig changes a key of the configuration of a broker, as an operator would: the next reading shows it.
func (c *Cluster) SetBrokerConfig(id int32, key, value string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	b := c.byID[id]
	if b == nil {
		return fmt.Errorf("sim: unknown broker %d", id)
	}
	b.config[key] = value
	return nil
}
