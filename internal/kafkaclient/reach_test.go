package kafkaclient

import (
	"errors"
	"testing"

	"github.com/twmb/franz-go/pkg/kgo"
)

// The judgement of reach, on its own: what the hooks saw.
func TestReachJudgesTheBrokersTheReadNeeds(t *testing.T) {
	fail := errors.New("down")
	node := func(id int32) kgo.BrokerMetadata { return kgo.BrokerMetadata{NodeID: id} }
	leaders := func(ids ...int32) func() []int32 { return func() []int32 { return ids } }
	seed := func(i int32) int32 { return -2147483648 + i }

	t.Run("a seed down among the seeds, the leader not yet contacted", func(t *testing.T) {
		r := &reach{seeds: 3}
		r.OnBrokerConnect(node(seed(0)), 0, nil, fail)
		if err := r.failure(leaders(1)); err != nil {
			t.Error(err)
		}
	})
	t.Run("every seed down", func(t *testing.T) {
		r := &reach{seeds: 2}
		r.OnBrokerConnect(node(seed(0)), 0, nil, fail)
		r.OnBrokerConnect(node(seed(1)), 0, nil, fail)
		if err := r.failure(leaders(1)); !errors.Is(err, ErrUnreachable) {
			t.Error(err)
		}
		if err := r.failure(nil); !errors.Is(err, ErrUnreachable) {
			t.Error(err)
		}
	})
	t.Run("one leader of three down, another serves", func(t *testing.T) {
		r := &reach{seeds: 3}
		r.OnBrokerConnect(node(2), 0, nil, fail)
		r.OnBrokerRead(node(0), apiFetch, 0, 0, 0, nil)
		if err := r.failure(leaders(0, 1, 2)); err != nil {
			t.Error(err)
		}
	})
	t.Run("the only leader down", func(t *testing.T) {
		r := &reach{seeds: 3}
		r.OnBrokerConnect(node(1), 0, nil, fail)
		if err := r.failure(leaders(1)); !errors.Is(err, ErrUnreachable) {
			t.Error(err)
		}
	})
	t.Run("a broker down that the read does not need", func(t *testing.T) {
		r := &reach{seeds: 3}
		r.OnBrokerConnect(node(2), 0, nil, fail)
		if err := r.failure(leaders(0)); err != nil {
			t.Error(err)
		}
	})
	t.Run("a fetch answered clears the broker", func(t *testing.T) {
		r := &reach{seeds: 3}
		r.OnBrokerConnect(node(1), 0, nil, fail)
		r.OnBrokerRead(node(1), apiFetch, 0, 0, 0, nil)
		if err := r.failure(leaders(1)); err != nil {
			t.Error(err)
		}
	})
	t.Run("a seed that answers again", func(t *testing.T) {
		r := &reach{seeds: 1}
		r.OnBrokerConnect(node(seed(0)), 0, nil, fail)
		r.OnBrokerRead(node(seed(0)), 3, 0, 0, 0, nil) // metadata
		if err := r.failure(nil); err != nil {
			t.Error(err)
		}
	})
}
