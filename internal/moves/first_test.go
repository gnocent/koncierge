package moves

import (
	"slices"
	"testing"

	"koncierge/internal/store"
)

// A topic of thousands of partitions is tried on the throttle of its first lot, which Kafka can take: the whole plan
// would name more than a value can hold, and would be refused for the wrong reason.
func TestFirstThrottleOfAHugeTopicFitsInAValue(t *testing.T) {
	var items []store.MoveItem
	for p := range int32(5000) {
		items = append(items, store.MoveItem{Topic: "huge", Partition: p, Before: []int32{1, 2}, After: []int32{1, 3}, Bytes: int64(p)})
	}
	topics, brokers := FirstThrottle(items, 0)
	th, ok := topics["huge"]
	if !ok || th.Leader == "" || th.Follower == "" {
		t.Fatalf("%+v", topics)
	}
	if len(th.Leader) > valueBytes+1000 || len(th.Follower) > valueBytes+1000 {
		t.Errorf("a value of %d and %d bytes", len(th.Leader), len(th.Follower))
	}
	if all := throttled(items)["huge"]; len(all.Leader) <= 32_767 {
		t.Fatalf("the whole plan would fit (%d): the test proves nothing", len(all.Leader))
	}
	if !slices.Equal(brokers, []int32{1, 2, 3}) {
		t.Errorf("brokers %v", brokers)
	}
}
