package clusters

import (
	"testing"

	"koncierge/internal/source"
)

// A minimum above the copies is a setting to review where the brokers bound it (Kafka 3.7 and later), a refusal before.
func TestTopicSummaryServesAMinimumAboveItsCopiesOnlyWhereTheBrokersBoundIt(t *testing.T) {
	tp := &source.Topic{Name: "a", MinISR: 3, Partitions: []source.Partition{
		{ID: 0, Leader: 1, Replicas: []int32{1, 2}, ISR: []int32{1, 2}},
	}}
	for _, c := range []struct {
		bounded bool
		min     int32
		want    bool
	}{{true, 3, true}, {false, 3, false}, {true, 2, false}} {
		tp.MinISR = c.min
		if got := summarizeTopic(tp, nil, c.bounded).MinUnreachable; got != c.want {
			t.Errorf("bounded %v, minimum %d: %v, want %v", c.bounded, c.min, got, c.want)
		}
	}
}
