package kafkaclient

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/config"
)

// silentCluster is a broker that takes the first Produce request and never answers it, as one that
// dies or is cut off with a request in flight: the connection stays open and says nothing. The
// channel it returns is fed when the broker has received a Produce, which is what makes the request
// "in flight": the tests check it after the call.
func silentCluster(t *testing.T) (*Client, <-chan struct{}) {
	t.Helper()
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, "t"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	received := make(chan struct{}, 1)
	fc.Control(func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		if req.Key() == int16(kmsg.Produce) {
			select {
			case received <- struct{}{}:
			default:
			}
			<-release
			return nil, nil, true
		}
		return nil, nil, false
	})
	cl, err := New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	return cl, received
}

// requestReceived fails the test if the broker never received the Produce: the call would then have
// ended at its deadline with nothing in flight, and the test would prove nothing.
func requestReceived(t *testing.T, received <-chan struct{}) {
	t.Helper()
	select {
	case <-received:
	default:
		t.Fatal("the broker never received the Produce request: the test proves nothing")
	}
}

// waitsFor runs call and fails the test if it is still blocked after the guard: the context of a
// call ends it, even when the broker dies with a request in flight.
func waitsFor(t *testing.T, call func() error) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- call() }()
	select {
	case err := <-done:
		return err
	case <-time.After(20 * time.Second):
		t.Fatal("the call is still blocked 20 s after its start, the deadline of its context being 3 s")
		return nil
	}
}

// Found by the real recipe: the broker of a replay went away with a Produce request in flight and the
// call never came back, whatever its context: the idempotent producer of franz-go does not give up
// a request it has sent unless it is told it may.
func TestProduceBatchComesBackAtItsDeadlineWhenTheBrokerSaysNothingInFlight(t *testing.T) {
	cl, received := silentCluster(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err := waitsFor(t, func() error {
		return cl.ProduceBatch(ctx, []*kgo.Record{{Topic: "t", Partition: 0, Value: []byte("v")}}, true)
	})
	requestReceived(t, received)
	var pw *PartialWrite
	if !errors.As(err, &pw) || pw.Acked != 0 || !errors.Is(err, context.DeadlineExceeded) ||
		!strings.Contains(err.Error(), "0 of 1 records acknowledged, the others may be written or not") {
		t.Errorf("the call: %v", err)
	}
}

func TestProduceComesBackAtItsDeadlineWhenTheBrokerSaysNothingInFlight(t *testing.T) {
	cl, received := silentCluster(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err := waitsFor(t, func() error {
		_, _, err := cl.Produce(ctx, &kgo.Record{Topic: "t", Partition: 0, Value: []byte("v")}, true)
		return err
	})
	requestReceived(t, received)
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "may be written all the same") {
		t.Errorf("the call: %v", err)
	}
}

// T11.39: a target that refuses the connections (its listener is closed, the broker is down) must not
// keep a lot beyond its deadline: the replay counts a failure only if the step comes back in time.
func TestProduceBatchComesBackShortlyAfterItsDeadlineWhenTheConnectionsAreRefused(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, "t"))
	if err != nil {
		t.Fatal(err)
	}
	addrs := fc.ListenAddrs()
	fc.Close() // the port is closed: every connection is refused
	cl, err := New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: addrs})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	const deadline = 3 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), deadline)
	defer cancel()
	start := time.Now()
	err = cl.ProduceBatch(ctx, []*kgo.Record{{Topic: "t", Partition: 0, Value: []byte("v")}}, true)
	late := time.Since(start) - deadline
	t.Logf("ProduceBatch came back %v after its deadline: %v", late, err)
	var pw *PartialWrite
	if !errors.As(err, &pw) || pw.Acked != 0 {
		t.Errorf("the call: %v", err)
	}
	if late > 5*time.Second {
		t.Errorf("the call came back %v after its deadline of %v", late, deadline)
	}
}
