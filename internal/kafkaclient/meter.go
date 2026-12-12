package kafkaclient

import (
	"cmp"
	"slices"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// BrokerLoad is what the collection has asked of a broker since the start.
type BrokerLoad struct {
	Broker   int32
	Requests int64
	Written  int64 // bytes
	Read     int64 // bytes
	Throttle time.Duration
}

// meter counts what a client asks of each broker, as franz-go reports it. It
// says what Koncierge weighs on a cluster, and that a broker asks it to slow
// down.
type meter struct {
	mu      sync.Mutex
	brokers map[int32]*BrokerLoad
	until   time.Time // when the longest delay a broker asked for is over
	// toControllers counts the requests that go to the controllers (the quorum, the reassignments) that
	// were written to a broker: one that was written reached an established connection.
	toControllers int64
}

var (
	_ kgo.HookBrokerWrite    = (*meter)(nil)
	_ kgo.HookBrokerRead     = (*meter)(nil)
	_ kgo.HookBrokerThrottle = (*meter)(nil)
)

func (m *meter) of(id int32) *BrokerLoad {
	b := m.brokers[id]
	if b == nil {
		b = &BrokerLoad{Broker: id}
		m.brokers[id] = b
	}
	return b
}

// OnBrokerWrite implements kgo.HookBrokerWrite.
func (m *meter) OnBrokerWrite(meta kgo.BrokerMetadata, key int16, bytesWritten int, _, _ time.Duration, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err == nil && (key == int16(kmsg.DescribeQuorum) || key == int16(kmsg.ListPartitionReassignments)) {
		m.toControllers++
	}
	b := m.of(meta.NodeID)
	b.Requests++
	b.Written += int64(bytesWritten)
}

// OnBrokerRead implements kgo.HookBrokerRead.
func (m *meter) OnBrokerRead(meta kgo.BrokerMetadata, _ int16, bytesRead int, _, _ time.Duration, _ error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.of(meta.NodeID).Read += int64(bytesRead)
}

// OnBrokerThrottle implements kgo.HookBrokerThrottle.
func (m *meter) OnBrokerThrottle(meta kgo.BrokerMetadata, throttle time.Duration, _ bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.of(meta.NodeID).Throttle += throttle
	if end := time.Now().Add(throttle); end.After(m.until) {
		m.until = end
	}
}

// Load gives what was asked of each broker, in the order of their ids.
func (c *Client) Load() []BrokerLoad {
	c.meter.mu.Lock()
	defer c.meter.mu.Unlock()
	out := make([]BrokerLoad, 0, len(c.meter.brokers))
	for _, b := range c.meter.brokers {
		out = append(out, *b)
	}
	slices.SortFunc(out, func(a, b BrokerLoad) int { return cmp.Compare(a.Broker, b.Broker) })
	return out
}

// Throttled gives how long is left of the longest delay a broker asked for, 0 once
// it is over. Reading it takes nothing away: the loops of the collection each look
// at it, and each one must see it.
func (c *Client) Throttled() time.Duration {
	c.meter.mu.Lock()
	defer c.meter.mu.Unlock()
	return max(time.Until(c.meter.until), 0)
}

// sentToControllers counts the requests for the controllers that were written to a broker so far.
func (m *meter) sentToControllers() int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.toControllers
}
