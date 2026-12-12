package kafkaclient

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/config"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// controllerKnown makes the brokers of fc say, in ApiVersions, that they know the request for the quorum
// and the one for the reassignments, which a broker holds when the controllers have lost their majority
// (it forwards them to a controller that does not answer).
func controllerKnown(fc *kfake.Cluster) {
	fc.ControlKey(int16(kmsg.ApiVersions), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.ApiVersionsResponse)
		for _, k := range []kmsg.Key{kmsg.ApiVersions, kmsg.Metadata, kmsg.DescribeQuorum, kmsg.ListPartitionReassignments} {
			ak := kmsg.NewApiVersionsResponseApiKey()
			ak.ApiKey = int16(k)
			ak.MaxVersion = 2
			switch k {
			case kmsg.ApiVersions:
				ak.MaxVersion = 3
			case kmsg.ListPartitionReassignments:
				ak.MaxVersion = 0
			}
			resp.ApiKeys = append(resp.ApiKeys, ak)
		}
		return resp, nil, true
	})
}

// holdKey leaves a request unanswered for a second, far more than the delay of the tests, and counts it.
func holdKey(fc *kfake.Cluster, key kmsg.Key) *atomic.Int32 {
	var n atomic.Int32
	fc.ControlKey(int16(key), func(kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		n.Add(1)
		fc.SleepControl(func() { time.Sleep(time.Second) })
		return nil, fmt.Errorf("held"), true
	})
	return &n
}

// A request for the reassignments goes to the controller as the one for the quorum does: with the
// controllers out of their majority, a broker holds it. It has the short delay and sets no broker aside,
// as that delay does not tell that the brokers say nothing.
func TestAReassignmentsRequestThatIsHeldSetsNoBrokerAside(t *testing.T) {
	t.Parallel()
	fc, cl := fake(t)
	cl.quorumWait = 200 * time.Millisecond
	controllerKnown(fc)
	held := holdKey(fc, kmsg.ListPartitionReassignments)
	ctx := Cycle(context.Background())
	if _, err := cl.Metadata(ctx); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if _, err := cl.Reassignments(ctx); err == nil {
		t.Fatal("the reassignments answered")
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("the reading took %v: the delay of each broker is 200 ms, not the 15 s of a step", d)
	}
	if held.Load() == 0 {
		t.Error("no request reached a broker")
	}
	if mute := Mute(ctx); len(mute) != 0 {
		t.Errorf("silent brokers: %v", mute)
	}
	if _, err := cl.Metadata(ctx); err != nil { // the steps that follow still ask every broker
		t.Fatal(err)
	}
}

// When the quorum has just failed in the cycle, the reassignments, which the same controllers hold, are not
// asked at all: the cycle does not wait for them, and the last moves stand.
func TestReassignmentsAreSkippedWhenTheQuorumJustFailed(t *testing.T) {
	t.Parallel()
	fc, cl := fake(t)
	cl.quorumWait = 100 * time.Millisecond
	controllerKnown(fc)
	holdKey(fc, kmsg.DescribeQuorum)
	reassign := holdKey(fc, kmsg.ListPartitionReassignments)
	ctx := Cycle(context.Background())
	if _, err := cl.Metadata(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := cl.Quorum(ctx); err == nil {
		t.Fatal("the quorum answered")
	}
	start := time.Now()
	_, err := cl.Reassignments(ctx)
	if !errors.Is(err, ErrQuorumDown) {
		t.Fatalf("reassignments: %v, want ErrQuorumDown", err)
	}
	if reassign.Load() != 0 || time.Since(start) > 50*time.Millisecond {
		t.Errorf("%d requests, %v: nothing was to be asked", reassign.Load(), time.Since(start))
	}
	// Another cycle starts over, and a call made outside a cycle (an action) is never skipped.
	if _, err := cl.Reassignments(Cycle(context.Background())); errors.Is(err, ErrQuorumDown) {
		t.Errorf("the next cycle: %v", err)
	}
	if _, err := cl.Reassignments(context.Background()); errors.Is(err, ErrQuorumDown) {
		t.Errorf("outside a cycle: %v", err)
	}
}

// A request that a broker holds, for the quorum, must not hold the others: a broker handles the requests of a
// connection one after the other, so the one that waits for the controllers is sent on a connection of its
// own, and the steps of the other loops (the offsets, the groups) are not delayed by it.
func TestAHeldQuorumRequestDoesNotDelayTheOtherRequests(t *testing.T) {
	t.Parallel()
	fc, cl := fake(t)
	cl.quorumWait = 100 * time.Millisecond
	quorumKnown(fc)
	holdQuorum(fc) // a second
	ctx := Cycle(context.Background())
	if _, err := cl.Metadata(ctx); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := cl.Quorum(ctx); done <- err }()
	time.Sleep(30 * time.Millisecond) // the request is held by the brokers
	start := time.Now()
	for range 3 {
		if _, err := cl.Metadata(Cycle(context.Background())); err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(start); d > 300*time.Millisecond {
		t.Errorf("three readings of the metadata took %v behind a request for the quorum that is held", d)
	}
	if err := <-done; err == nil {
		t.Error("the quorum answered")
	}
}

// The request for the quorum, carried on a connection of its own, is read as before, in a cycle and outside one.
func TestTheQuorumIsReadOnItsOwnConnection(t *testing.T) {
	t.Parallel()
	fc, cl := fake(t)
	quorumKnown(fc)
	fc.ControlKey(int16(kmsg.DescribeQuorum), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.DescribeQuorumResponse)
		topic := kmsg.NewDescribeQuorumResponseTopic()
		topic.Topic = "__cluster_metadata"
		p := kmsg.NewDescribeQuorumResponseTopicPartition()
		p.LeaderID = 3000
		p.CurrentVoters = []kmsg.DescribeQuorumResponseTopicPartitionReplicaState{replica(3000, -1), replica(3001, 1_700_000_001_000), replica(3002, 1_700_000_002_000)}
		topic.Partitions = append(topic.Partitions, p)
		resp.Topics = append(resp.Topics, topic)
		return resp, nil, true
	})
	for _, ctx := range []context.Context{context.Background(), Cycle(context.Background())} {
		if _, err := cl.Metadata(ctx); err != nil {
			t.Fatal(err)
		}
		q, err := cl.Quorum(ctx)
		if err != nil || q.LeaderID != 3000 || len(q.Voters) != 3 {
			t.Errorf("quorum %+v, %v", q, err)
		}
	}
}

// A quorum that does not answer is asked to a few brokers, not to each of them: every broker holds the
// request the same way, and a cluster of 300 brokers must not pay the delay 300 times in a cycle.
func TestAQuorumThatDoesNotAnswerIsAskedToAFewBrokersOnly(t *testing.T) {
	t.Parallel()
	fc, err := kfake.NewCluster(kfake.NumBrokers(6), kfake.SeedTopics(1, "a"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	cl, err := New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	cl.quorumWait = 100 * time.Millisecond
	controllerKnown(fc)
	held := holdKey(fc, kmsg.DescribeQuorum)
	ctx := Cycle(context.Background())
	if _, err := cl.Metadata(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := cl.Quorum(ctx); err == nil {
		t.Fatal("the quorum answered")
	}
	if n := held.Load(); n != quorumTries {
		t.Errorf("%d brokers were asked for the quorum, %d expected", n, quorumTries)
	}
	if mute := Mute(ctx); len(mute) != 0 {
		t.Errorf("silent brokers: %v", mute)
	}
}
