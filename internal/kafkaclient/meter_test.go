package kafkaclient

import (
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

// A delay that a broker asked for is seen by every loop of the collection that
// asks, the topology's and the offsets': the first to look does not take it from
// the other, and it ends when its time is over.
func TestAThrottleIsSeenByEveryReader(t *testing.T) {
	c := &Client{meter: &meter{brokers: map[int32]*BrokerLoad{}}}
	if got := c.Throttled(); got != 0 {
		t.Fatalf("a delay out of nothing: %s", got)
	}
	c.meter.OnBrokerThrottle(kgo.BrokerMetadata{NodeID: 1}, 40*time.Second, true)
	c.meter.OnBrokerThrottle(kgo.BrokerMetadata{NodeID: 2}, 10*time.Second, true) // the longest counts
	first, second := c.Throttled(), c.Throttled()
	if first < 39*time.Second || first > 40*time.Second {
		t.Errorf("the first loop sees %s of 40 s", first)
	}
	if second < 39*time.Second || second > first {
		t.Errorf("the second loop sees %s, the first saw %s: one took it from the other", second, first)
	}
	if got := c.Load()[0].Throttle; got != 40*time.Second {
		t.Errorf("the sum for broker 1: %s", got)
	}

	// A delay that is over is no longer asked for.
	c = &Client{meter: &meter{brokers: map[int32]*BrokerLoad{}}}
	c.meter.OnBrokerThrottle(kgo.BrokerMetadata{NodeID: 1}, 20*time.Millisecond, true)
	time.Sleep(60 * time.Millisecond)
	if got := c.Throttled(); got != 0 {
		t.Errorf("a delay that ended: %s", got)
	}
}
