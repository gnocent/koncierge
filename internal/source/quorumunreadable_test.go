package source

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
)

var (
	denied      = fmt.Errorf("%w: %w", kafkaclient.ErrNoQuorum, kafkaclient.ErrQuorumDenied)
	unavailable = kafkaclient.ErrNoQuorum // the brokers do not know the request: ZooKeeper
	unread      = fmt.Errorf("%w: %w", kafkaclient.ErrQuorumUnread, context.DeadlineExceeded)
	held        = fmt.Errorf("%w: %w", kafkaclient.ErrQuorumHeld, context.DeadlineExceeded)
)

// features4 are the features of a cluster at metadata.version 4.0-IV0, which only a KRaft cluster has.
func features4() *kafkaclient.Features {
	return &kafkaclient.Features{Levels: map[string]int16{kafkaclient.MetadataVersionFeature: kafkaclient.MetadataVersion40}}
}

// feed gives the verdict of n cycles that read the quorum with err.
func feed(w *quorumRead, n int, err error, f *kafkaclient.Features) *QuorumUnreadable {
	var got *QuorumUnreadable
	for range n {
		got = w.note(nil, err, f)
	}
	return got
}

// A quorum that a cluster refuses is unreadable at the first cycle: the refusal proves at once that the cluster is KRaft and
// that the quorum is not read, and waiting would only miss the cycles after each restart. It goes at the first reading that
// succeeds. For another cause (a quorum read before, a cluster at 4.0) the three cycles stay: one failure is a controller
// that is elected.
func TestARefusedQuorumIsUnreadableAtTheFirstCycleAndItEndsWhenRead(t *testing.T) {
	var w quorumRead
	got := w.note(nil, denied, nil)
	if got == nil || !got.Denied || got.Cycles != 1 {
		t.Fatalf("cycle 1: %+v, want unreadable, denied, 1 cycle", got)
	}
	if got := w.note(nil, denied, nil); got == nil || got.Cycles != 2 {
		t.Errorf("cycle 2: %+v, want it to stand", got)
	}
	if got := w.note(readable(), nil, nil); got != nil {
		t.Errorf("read: %+v, want it gone", got)
	}
	if got := w.note(nil, denied, nil); got == nil || got.Cycles != 1 {
		t.Errorf("a refusal after the reading: %+v, the count starts again", got)
	}
	var other quorumRead
	for i := 1; i <= 2; i++ {
		if got := other.note(nil, unread, features4()); got != nil {
			t.Fatalf("cycle %d of a failure that is no refusal: %+v, want nothing before the third", i, got)
		}
	}
	if got := other.note(nil, unread, features4()); got == nil || got.Denied || got.Cycles != 3 {
		t.Errorf("cycle 3 of a failure that is no refusal: %+v", got)
	}
}

// Without a proof that the cluster is KRaft, nothing is said: a request that the brokers do not know (ZooKeeper) is no
// quorum to read, and a quorum that fails for another cause on a cluster that has not shown it is KRaft stays unsaid.
func TestNothingIsSaidOfTheQuorumWithoutAProofOfKRaft(t *testing.T) {
	for name, err := range map[string]error{"unknown request": unavailable, "unread": unread, "held": held} {
		var w quorumRead
		if got := feed(&w, 10, err, nil); got != nil {
			t.Errorf("%s, no feature: %+v", name, got)
		}
		old := &kafkaclient.Features{Levels: map[string]int16{kafkaclient.MetadataVersionFeature: kafkaclient.MetadataVersion40 - 1}}
		if got := feed(&w, 10, err, old); got != nil {
			t.Errorf("%s, metadata.version before 4.0: %+v", name, got)
		}
	}
	// An unknown request is never KRaft, whatever the features say or the readings before it said.
	var w quorumRead
	w.note(readable(), nil, nil)
	if got := feed(&w, 10, unavailable, features4()); got != nil {
		t.Errorf("unknown request: %+v", got)
	}
}

// A quorum read once in the session, or a cluster at version 4.0 or later (which is KRaft only), is proof enough: the
// quorum that is then not read for three cycles is unreadable, with no cause to name unless it is a refusal.
func TestAQuorumReadBeforeOrAClusterAt4IsKRaftEnough(t *testing.T) {
	var w quorumRead
	w.note(readable(), nil, nil)
	if got := feed(&w, 3, unread, nil); got == nil || got.Denied {
		t.Errorf("read before, then not: %+v", got)
	}
	var v quorumRead
	if got := feed(&v, 3, unread, features4()); got == nil || got.Denied {
		t.Errorf("version 4.0: %+v", got)
	}
}

// A quorum read before whose request the controllers hold is the loss (QuorumLost) that says it, not an unreadable one;
// and no broker asked is no word of the quorum.
func TestAQuorumThatWasReadAndIsHeldIsNotUnreadable(t *testing.T) {
	var w quorumRead
	w.note(readable(), nil, nil)
	if got := feed(&w, 10, held, nil); got != nil {
		t.Errorf("held after a reading: %+v", got)
	}
	var v quorumRead
	feed(&v, 2, denied, nil)
	if got := v.note(nil, kafkaclient.ErrNoBroker, nil); got != nil {
		t.Errorf("no broker asked: %+v", got)
	}
	if got := v.note(nil, denied, nil); got == nil {
		t.Error("the third refusal, with one cycle in which no broker was asked: unreadable expected")
	}
}

// topologies reads n topologies of the cluster in cycles, and gives the last.
func topologies(t *testing.T, k *Kafka, n int) *Topology {
	t.Helper()
	var topo *Topology
	for range n {
		ctx, cancel := context.WithTimeout(kafkaclient.Cycle(context.Background()), 30*time.Second)
		var err error
		topo, err = k.Topology(ctx)
		cancel()
		if err != nil {
			t.Fatal(err)
		}
	}
	return topo
}

// quorumFake is a cluster whose brokers list DescribeQuorum (as a KRaft cluster does) and answer it as answer says, which
// the function it returns changes.
func quorumFake(t *testing.T, answer func(resp *kmsg.DescribeQuorumResponse)) (*Kafka, func(func(resp *kmsg.DescribeQuorumResponse))) {
	t.Helper()
	fc, err := kfake.NewCluster(kfake.NumBrokers(3), kfake.SeedTopics(1, "events"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	fc.ControlKey(int16(kmsg.ApiVersions), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.ApiVersionsResponse)
		for _, k := range []kmsg.Key{kmsg.ApiVersions, kmsg.Metadata, kmsg.DescribeQuorum} {
			ak := kmsg.NewApiVersionsResponseApiKey()
			ak.ApiKey, ak.MaxVersion = int16(k), 2
			if k == kmsg.ApiVersions {
				ak.MaxVersion = 3
			}
			resp.ApiKeys = append(resp.ApiKeys, ak)
		}
		return resp, nil, true
	})
	var now atomic.Pointer[func(*kmsg.DescribeQuorumResponse)]
	now.Store(&answer)
	fc.ControlKey(int16(kmsg.DescribeQuorum), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.DescribeQuorumResponse)
		(*now.Load())(resp)
		return resp, nil, true
	})
	cl, err := kafkaclient.New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	k := NewKafka(cl, KafkaOptions{})
	t.Cleanup(k.Close)
	return k, func(f func(*kmsg.DescribeQuorumResponse)) { now.Store(&f) }
}

func refuse(resp *kmsg.DescribeQuorumResponse) { resp.ErrorCode = kerr.ClusterAuthorizationFailed.Code }

func answerQuorum(resp *kmsg.DescribeQuorumResponse) {
	topic := kmsg.NewDescribeQuorumResponseTopic()
	topic.Topic = "__cluster_metadata"
	p := kmsg.NewDescribeQuorumResponseTopicPartition()
	p.LeaderID = 3000
	for _, id := range []int32{3000, 3001, 3002} {
		r := kmsg.NewDescribeQuorumResponseTopicPartitionReplicaState()
		r.ReplicaID = id
		p.CurrentVoters = append(p.CurrentVoters, r)
	}
	topic.Partitions = append(topic.Partitions, p)
	resp.Topics = append(resp.Topics, topic)
}

// Through the source, on a cluster that refuses DescribeQuorum: the topology says the quorum is unreadable at the first
// cycle, with the refusal as the cause; it no longer says it once the quorum is read.
func TestAClusterThatRefusesTheQuorumIsUnreadableAtTheFirstCycle(t *testing.T) {
	k, answer := quorumFake(t, refuse)
	topo := topologies(t, k, 1)
	if u := topo.QuorumUnreadable; u == nil || !u.Denied || u.Cycles != 1 || topo.Quorum != nil {
		t.Fatalf("cycle 1: %+v", u)
	}
	answer(answerQuorum)
	if topo := topologies(t, k, 1); topo.QuorumUnreadable != nil || topo.Quorum == nil || len(topo.Quorum.Voters) != 3 {
		t.Errorf("the quorum is read: %+v, %+v", topo.QuorumUnreadable, topo.Quorum)
	}
}

// A cluster whose brokers do not know DescribeQuorum (ZooKeeper) has no quorum to read, and nothing is said of it.
func TestAClusterThatDoesNotKnowTheQuorumSaysNothingOfIt(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(3), kfake.SeedTopics(1, "events"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	cl, err := kafkaclient.New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	k := NewKafka(cl, KafkaOptions{})
	t.Cleanup(k.Close)
	for i := 1; i <= 5; i++ {
		if topo := topologies(t, k, 1); topo.QuorumUnreadable != nil || topo.Quorum != nil {
			t.Fatalf("cycle %d: %+v", i, topo.QuorumUnreadable)
		}
	}
}
