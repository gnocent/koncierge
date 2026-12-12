package source

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/kafkaclient"
)

// A step that asks every broker lasts as long as its slowest one: a broker that
// is listed but does not answer must cost one step, not the cycle. These tests
// wait for that delay in real time, hence the skip with -short and the parallel
// runs. Without the bound, the client alone waits about 30 s on a mute broker:
// 10 s for an answer, then again until RetryTimeout (25 s) is spent.
const (
	// slack is what a loaded machine may add to the delay of a step.
	slack = 8 * time.Second
	// muteNode is the broker that stops answering.
	muteNode = int32(1)
)

func slowTest(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("waits for the delay of a step")
	}
	t.Parallel()
}

// mute leaves unanswered, until the test ends, the requests of a key that reach
// a broker and that only accepts: the broker stays listed and connected, like
// one that is stuck. Only the requests that where says yes are muted.
func mute(t *testing.T, fc *kfake.Cluster, key kmsg.Key, where func(kmsg.Request) bool) {
	t.Helper()
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	fc.ControlKey(int16(key), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		if fc.CurrentNode() == muteNode && where(req) {
			fc.SleepControl(func() { <-release })
			return nil, fmt.Errorf("muted"), true
		}
		return nil, nil, false
	})
}

func always(kmsg.Request) bool { return true }

// A broker that does not answer DescribeLogDirs leaves the log dirs of the
// others, and the absence is said.
func TestAMuteBrokerLeavesTheOtherLogDirs(t *testing.T) {
	slowTest(t)
	fc, k := onFake(t, KafkaOptions{}, kfake.NumBrokers(3), kfake.SeedTopics(3, "a", "b"))
	mute(t, fc, kmsg.DescribeLogDirs, always)
	start := time.Now()
	topo, err := k.Topology(context.Background())
	took := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if took > kafkaclient.StepTimeout+slack {
		t.Errorf("the reading took %s for a step of %s", took.Round(time.Millisecond), kafkaclient.StepTimeout)
	}
	if len(topo.Topics) != 2 || len(topo.Brokers) != 3 {
		t.Errorf("%d topics, %d brokers", len(topo.Topics), len(topo.Brokers))
	}
	read, lost := map[int32]bool{}, map[int32]bool{}
	for _, d := range topo.LogDirs {
		if d.Err == "" {
			read[d.Broker] = true
		} else {
			lost[d.Broker] = true
		}
	}
	if !read[0] || !read[2] || read[muteNode] || !lost[muteNode] {
		t.Errorf("log dirs read %v, lost %v", read, lost)
	}
	sizes := map[int32]bool{}
	for _, s := range topo.ReplicaSizes {
		sizes[s.Broker] = true
	}
	if !sizes[0] || !sizes[2] {
		t.Errorf("replica sizes of %v", sizes)
	}
	if joined := strings.Join(topo.Errors, "|"); !strings.Contains(joined, fmt.Sprintf("log dirs of broker %d", muteNode)) {
		t.Errorf("the absence is not said: %v", topo.Errors)
	}
}

// A broker that does not answer DescribeConfigs for its own configuration is
// said and keeps its last values, the others are read, and the next reading
// asks again. The steps that follow wait a few seconds more on the connection
// of that broker, which the client kills 10 s after the request it holds.
func TestAMuteBrokerKeepsItsLastBrokerConfig(t *testing.T) {
	slowTest(t)
	fc, k := onFake(t, KafkaOptions{}, kfake.NumBrokers(3), kfake.SeedTopics(1, "a"))
	ctx := context.Background()
	first, err := k.Topology(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range first.Brokers {
		if b.Config == nil {
			t.Fatalf("broker %d: no configuration before the test", b.ID)
		}
	}
	mute(t, fc, kmsg.DescribeConfigs, func(req kmsg.Request) bool {
		for _, r := range req.(*kmsg.DescribeConfigsRequest).Resources {
			if r.ResourceType == kmsg.ConfigResourceTypeBroker {
				return true
			}
		}
		return false
	})
	k.mu.Lock()
	k.brokerCfgAt = time.Time{} // the brokers are due again
	k.mu.Unlock()
	start := time.Now()
	topo, err := k.Topology(ctx)
	took := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if took > kafkaclient.StepTimeout+12*time.Second {
		t.Errorf("the reading took %s for a step of %s", took.Round(time.Millisecond), kafkaclient.StepTimeout)
	}
	for _, b := range topo.Brokers {
		if b.Config == nil {
			t.Errorf("broker %d lost its configuration", b.ID)
		}
	}
	want := fmt.Sprintf("broker configs: broker %d: context deadline exceeded", muteNode)
	if joined := strings.Join(topo.Errors, "|"); !strings.Contains(joined, want) {
		t.Errorf("the absence is not said: %v", topo.Errors)
	}
	if !k.brokerCfgAt.IsZero() {
		t.Error("a broker lost is not asked again")
	}
}

// A leader that does not answer ListOffsets leaves the end offsets of the
// partitions of the others. The broker answers after the delay of the step, so
// that the request that follows on its connection is not held for good.
func TestAMuteLeaderLeavesTheOtherEndOffsets(t *testing.T) {
	slowTest(t)
	fc, k := silentLeaderOnce(t)
	topics := []string{"a", "b", "c"}
	start := time.Now()
	s, err := k.Offsets(context.Background(), topics, nil)
	took := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if took > kafkaclient.StepTimeout+slack {
		t.Errorf("the reading took %s for a step of %s", took.Round(time.Millisecond), kafkaclient.StepTimeout)
	}
	led := 0
	for _, topic := range topics {
		for p := range int32(3) {
			_, ok := s.End[topic][p]
			if fc.LeaderFor(topic, p) == muteNode {
				led++
				if ok {
					t.Errorf("%s/%d, led by the mute broker, has an end offset", topic, p)
				}
			} else if !ok {
				t.Errorf("%s/%d lost its end offset", topic, p)
			}
			// Only the start offsets of the leader that kept silent may be missing.
			if _, ok := s.Start[topic][p]; !ok && fc.LeaderFor(topic, p) != muteNode {
				t.Errorf("%s/%d lost its start offset", topic, p)
			}
		}
	}
	if led == 0 {
		t.Fatal("the mute broker leads no partition: the test says nothing")
	}
	if joined := strings.Join(s.Errors, "|"); !strings.Contains(joined, fmt.Sprintf("end offsets: broker %d", muteNode)) {
		t.Errorf("the absence is not said: %v", s.Errors)
	}
}

// A coordinator that does not answer OffsetFetch leaves the commits of the
// groups of the others, and its own groups are named: their actions on offsets
// stay blocked.
func TestAMuteCoordinatorLeavesTheOtherCommits(t *testing.T) {
	slowTest(t)
	fc, k := onFake(t, KafkaOptions{}, kfake.NumBrokers(3), kfake.SeedTopics(1, "t"))
	var slow, fine string
	for i := 0; slow == "" || fine == ""; i++ {
		name := fmt.Sprintf("group-%d", i)
		if fc.CoordinatorFor(name) == muteNode {
			slow = cmp.Or(slow, name)
		} else {
			fine = cmp.Or(fine, name)
		}
	}
	ctx := context.Background()
	for _, g := range []string{slow, fine} {
		if err := k.OffsetsCommit(ctx, g, map[string]map[int32]int64{"t": {0: 0}}); err != nil {
			t.Fatal(err)
		}
	}
	mute(t, fc, kmsg.OffsetFetch, always)
	start := time.Now()
	s, err := k.Offsets(ctx, []string{"t"}, []string{slow, fine})
	took := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if took > kafkaclient.StepTimeout+slack {
		t.Errorf("the reading took %s for a step of %s", took.Round(time.Millisecond), kafkaclient.StepTimeout)
	}
	if _, ok := s.Commits[fine]["t"][0]; !ok {
		t.Errorf("the commits of %s are lost: %v %v", fine, s.Commits, s.Errors)
	}
	if _, said := s.GroupErrors[slow]; !said {
		t.Errorf("%s is not named: %v", slow, s.GroupErrors)
	}
	if _, said := s.GroupErrors[fine]; said {
		t.Errorf("%s is named: %v", fine, s.GroupErrors)
	}
}

// silentLeaderOnce makes the mute broker keep silent for its first ListOffsets
// only, then answer, and gives the cluster with its source. The leaders are
// placed, one partition in three to each broker: kfake draws them at random,
// and the mute broker led nothing in about one run out of 40, so that no
// request reached it.
func silentLeaderOnce(t *testing.T) (*kfake.Cluster, *Kafka) {
	t.Helper()
	fc, k := onFake(t, KafkaOptions{}, kfake.NumBrokers(3), kfake.SeedTopics(3, "a", "b", "c"))
	for _, topic := range []string{"a", "b", "c"} {
		for p := range int32(3) {
			if err := fc.MoveTopicPartition(topic, p, p); err != nil { // the nodes are numbered from 0
				t.Fatal(err)
			}
		}
	}
	var once atomic.Bool
	fc.ControlKey(int16(kmsg.ListOffsets), func(kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		if fc.CurrentNode() == muteNode && once.CompareAndSwap(false, true) {
			fc.SleepControl(func() { time.Sleep(kafkaclient.StepTimeout + time.Second) })
		}
		return nil, nil, false
	})
	return fc, k
}

// Only a cycle sets a silent broker aside: an action calls Offsets without one,
// and a broker slow in one of its steps is still asked in the next ones.
func TestOffsetsOutsideACycleSetNoBrokerAside(t *testing.T) {
	slowTest(t)
	fc, k := silentLeaderOnce(t)
	s, err := k.Offsets(context.Background(), []string{"a", "b", "c"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Mute) != 0 {
		t.Errorf("brokers set aside outside a cycle: %v", s.Mute)
	}
	led := 0
	for _, topic := range []string{"a", "b", "c"} {
		for p := range int32(3) {
			if fc.LeaderFor(topic, p) != muteNode {
				continue
			}
			led++
			if _, ok := s.Start[topic][p]; !ok {
				t.Errorf("%s/%d, led by the broker that was slow, has no start offset: it was asked no more", topic, p)
			}
		}
	}
	if led == 0 {
		t.Fatal("the mute broker leads no partition: the test says nothing")
	}
}

// In a cycle (the collector opens one), the same broker is set aside.
func TestOffsetsInACycleSetTheSilentBrokerAside(t *testing.T) {
	slowTest(t)
	_, k := silentLeaderOnce(t)
	s, err := k.Offsets(kafkaclient.Cycle(context.Background()), []string{"a", "b", "c"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Mute) != 1 || s.Mute[0] != muteNode {
		t.Errorf("brokers set aside %v, want [%d]", s.Mute, muteNode)
	}
}
