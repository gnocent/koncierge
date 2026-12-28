package source

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
)

func onFake(t *testing.T, o KafkaOptions, opts ...kfake.Opt) (*kfake.Cluster, *Kafka) {
	t.Helper()
	fc, err := kfake.NewCluster(opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	cl, err := kafkaclient.New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	k := NewKafka(cl, o)
	t.Cleanup(k.Close)
	return fc, k
}

// configsAsked counts the resources of the DescribeConfigs requests, by type.
func configsAsked(fc *kfake.Cluster) (topics, brokers *atomic.Int64) {
	topics, brokers = new(atomic.Int64), new(atomic.Int64)
	fc.ControlKey(int16(kmsg.DescribeConfigs), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		for _, r := range req.(*kmsg.DescribeConfigsRequest).Resources {
			if r.ResourceType == kmsg.ConfigResourceTypeTopic {
				topics.Add(1)
			} else {
				brokers.Add(1)
			}
		}
		return nil, nil, false
	})
	return topics, brokers
}

// A topology reading holds no lock across its requests: forget and
// RefreshConfigs, called by the handlers and the moves, do not wait for it.
func TestReadingDoesNotHoldTheCaches(t *testing.T) {
	fc, k := onFake(t, KafkaOptions{}, kfake.NumBrokers(1), kfake.SeedTopics(1, "t"))
	var armed atomic.Bool
	entered, release := make(chan struct{}, 8), make(chan struct{})
	fc.ControlKey(int16(kmsg.ListGroups), func(kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		if armed.Load() {
			entered <- struct{}{}
			select {
			case <-release:
			case <-time.After(10 * time.Second):
			}
		}
		return nil, nil, false
	})
	armed.Store(true)
	read := make(chan error, 1)
	go func() {
		_, err := k.Topology(context.Background())
		read <- err
	}()
	<-entered
	done := make(chan struct{})
	go func() {
		defer close(done)
		k.forget("t")
		k.RefreshConfigs()
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Error("forget waited for the reading")
	}
	armed.Store(false)
	close(release)
	if err := <-read; err != nil {
		t.Fatal(err)
	}
	<-done
}

// A topic changed during a reading may have been read before the change: the
// next reading asks it again.
func TestChangeDuringAReadingIsAskedAgain(t *testing.T) {
	fc, k := onFake(t, KafkaOptions{}, kfake.NumBrokers(1), kfake.SeedTopics(1, "t", "u"))
	ctx := context.Background()
	if _, err := k.Topology(ctx); err != nil {
		t.Fatal(err)
	}
	// The next reading asks t for want of a value, and t changes after that.
	k.forget("t")
	k.changedAt["t"] = time.Now().Add(-time.Hour)
	var armed atomic.Bool
	fc.ControlKey(int16(kmsg.ListGroups), func(kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		if armed.CompareAndSwap(true, false) {
			k.forget("t") // between the configurations and the end of the reading
		}
		return nil, nil, false
	})
	armed.Store(true)
	if _, err := k.Topology(ctx); err != nil {
		t.Fatal(err)
	}
	k.mu.Lock()
	k.changedAt["t"] = time.Now().Add(-time.Hour) // the next reading comes long after
	k.mu.Unlock()
	topics, _ := configsAsked(fc)
	if _, err := k.Topology(ctx); err != nil {
		t.Fatal(err)
	}
	if n := topics.Load(); n != 1 {
		t.Errorf("%d topics asked again", n)
	}
}

// A topic that left the list stays a topic while nobody could say whether it
// is gone: one hidden stays hidden, another is not checked, and none reads as
// deleted.
func TestUncheckedTopicsAreNotGone(t *testing.T) {
	fc, k := onFake(t, KafkaOptions{}, kfake.NumBrokers(1), kfake.SeedTopics(1, "a", "b"))
	ctx := context.Background()
	if _, err := k.Topology(ctx); err != nil {
		t.Fatal(err)
	}
	k.listed, k.hidden = append(k.listed, "c"), []string{"c"} // out of reach last time
	admin, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...))
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	if _, err := kadm.NewClient(admin).DeleteTopics(ctx, "b"); err != nil {
		t.Fatal(err)
	}
	var lose atomic.Bool
	lose.Store(true)
	fc.ControlKey(int16(kmsg.Metadata), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		for _, tp := range req.(*kmsg.MetadataRequest).Topics {
			if lose.Load() && tp.Topic != nil && *tp.Topic == "b" {
				return nil, errors.New("past the read timeout"), true
			}
		}
		return nil, nil, false
	})
	short, cancel := context.WithTimeout(ctx, 2*time.Second) // the client keeps trying
	defer cancel()
	topo, err := k.Topology(short)
	if err != nil {
		t.Fatal(err)
	}
	if b := topo.Topic("b"); b == nil || b.Err != "not checked" {
		t.Errorf("b: %+v", b)
	}
	if c := topo.Topic("c"); c == nil || c.Err != "undescribable" || !c.Undescribable {
		t.Errorf("c: %+v", c)
	}
	if !strings.Contains(strings.Join(topo.Errors, "|"), "metadata: 2 topics not checked") {
		t.Errorf("not said: %v", topo.Errors)
	}
	lose.Store(false)
	if topo, err = k.Topology(ctx); err != nil {
		t.Fatal(err)
	}
	if topo.Topic("b") != nil || topo.Topic("c") != nil {
		t.Errorf("checked, and still there: %v", topo.TopicNames())
	}
}

// A refresh of the configurations that lost one batch is a refresh all the
// same: the next reading asks the topics of that batch, not all of them again.
func TestLostBatchIsAskedAlone(t *testing.T) {
	names := make([]string, 1200)
	for i := range names {
		names[i] = fmt.Sprintf("batch.%05d", i)
	}
	kept := names[1100] // in the second batch of 1000
	fc, k := onFake(t, KafkaOptions{ConfigInterval: time.Hour}, kfake.NumBrokers(1), kfake.SeedTopics(1, names...))
	var lose atomic.Bool
	var topics atomic.Int64
	fc.ControlKey(int16(kmsg.DescribeConfigs), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resources := req.(*kmsg.DescribeConfigsRequest).Resources
		if resources[0].ResourceType != kmsg.ConfigResourceTypeTopic {
			return nil, nil, false
		}
		topics.Add(int64(len(resources)))
		if lose.Load() && slices.ContainsFunc(resources, func(r kmsg.DescribeConfigsRequestResource) bool { return r.ResourceName == kept }) {
			return nil, errors.New("past the read timeout"), true
		}
		return nil, nil, false
	})
	lose.Store(true)
	short, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	topo, err := k.Topology(short)
	if err != nil {
		t.Fatal(err)
	}
	if !topo.Topic(kept).ConfigUnread || topo.Topic(names[0]).ConfigUnread {
		t.Fatalf("lost %v, read %v", topo.Topic(kept), topo.Topic(names[0]))
	}
	lose.Store(false)
	topics.Store(0)
	if topo, err = k.Topology(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := topics.Load(); n != 200 {
		t.Errorf("%d topics asked after a lost batch of 200", n)
	}
	if topo.Topic(kept).ConfigUnread {
		t.Errorf("still unread: %+v", topo.Topic(kept))
	}
	topics.Store(0)
	if _, err = k.Topology(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := topics.Load(); n != 0 {
		t.Errorf("%d topics asked once all was read", n)
	}
}

// A throttle rate is a broker configuration: setting it has the next reading
// take the brokers' configurations again, not those of every topic.
func TestThrottleBrokersRefreshesTheBrokersOnly(t *testing.T) {
	clk := clock.NewManual(time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC))
	fc, k := onFake(t, KafkaOptions{Clock: clk, ConfigInterval: time.Hour}, kfake.NumBrokers(1), kfake.SeedTopics(1, "t", "u"))
	ctx := context.Background()
	if _, err := k.Topology(ctx); err != nil {
		t.Fatal(err)
	}
	clk.Advance(time.Minute)
	topics, brokers := configsAsked(fc)
	_ = k.ThrottleBrokers(ctx, []int32{0}, 1000) // what the fake broker makes of it does not matter
	if _, err := k.Topology(ctx); err != nil {
		t.Fatal(err)
	}
	if topics.Load() != 0 || brokers.Load() == 0 {
		t.Errorf("asked %d topics and %d brokers", topics.Load(), brokers.Load())
	}
}

// A capture is dated when Kafka answered what it holds, not before the question:
// a reading that waits for a slow broker is not older than its answer.
func TestACaptureIsDatedWhenKafkaAnswered(t *testing.T) {
	begin := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)
	clk := clock.NewManual(begin)
	fc, k := onFake(t, KafkaOptions{Clock: clk}, kfake.NumBrokers(1), kfake.SeedTopics(1, "t"))
	ctx := context.Background()
	if _, err := k.Topology(ctx); err != nil { // the connection, its own requests
		t.Fatal(err)
	}
	var slow, slowEnds, slowGroups atomic.Bool
	fc.ControlKey(int16(kmsg.Metadata), func(kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		if slow.CompareAndSwap(true, false) {
			clk.Advance(10 * time.Second) // the answer comes late
		}
		return nil, nil, false
	})
	fc.ControlKey(int16(kmsg.ListOffsets), func(kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		if slowEnds.CompareAndSwap(true, false) {
			clk.Advance(10 * time.Second)
		}
		return nil, nil, false
	})
	fc.ControlKey(int16(kmsg.OffsetFetch), func(kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		if slowGroups.CompareAndSwap(true, false) {
			clk.Advance(10 * time.Second)
		}
		return nil, nil, false
	})

	slow.Store(true)
	asked := clk.Now()
	topo, err := k.Topology(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if want := asked.Add(10 * time.Second).UnixMilli(); topo.At != want {
		t.Errorf("topology dated %d, answered at %d", topo.At, want)
	}

	slowEnds.Store(true)
	asked = clk.Now()
	s, err := k.Offsets(ctx, []string{"t"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if s.Began != asked.UnixMilli() {
		t.Errorf("offsets began at %d, asked at %d", s.Began, asked.UnixMilli())
	}
	if want := asked.Add(10 * time.Second).UnixMilli(); s.At != want {
		t.Errorf("offsets dated %d, end offsets answered at %d", s.At, want)
	}
	if s.Done < s.At {
		t.Errorf("done %d before the date %d", s.Done, s.At)
	}

	// Without a topic there are no end offsets: the date is the end of the reading.
	slowGroups.Store(true)
	asked = clk.Now()
	if s, err = k.Offsets(ctx, []string{}, []string{"g"}); err != nil {
		t.Fatal(err)
	}
	if s.At != s.Done || s.Done != asked.Add(10*time.Second).UnixMilli() || s.Began != asked.UnixMilli() {
		t.Errorf("commits alone: began %d, at %d, done %d", s.Began, s.At, s.Done)
	}
}

// The retention of a topic that sets none is the broker's, which Kafka resolves
// from log.retention.ms, minutes or hours: the topic keeps the value in force,
// whatever sets it, and the broker keeps its minutes.
func TestATopicKeepsTheRetentionInForce(t *testing.T) {
	c := reduceTopicConfig(map[string]kafkaclient.ConfigValue{
		"retention.ms":   {Value: "3600000", Source: "STATIC_BROKER_CONFIG"},
		"cleanup.policy": {Value: "delete", Source: "DEFAULT_CONFIG"},
	})
	if c.retention != 3_600_000 || c.dynamic != nil {
		t.Errorf("from the broker: %+v", c)
	}
	c = reduceTopicConfig(map[string]kafkaclient.ConfigValue{"retention.ms": {Value: "1000", Source: "DYNAMIC_TOPIC_CONFIG"}})
	if c.retention != 1000 || c.dynamic["retention.ms"] != "1000" {
		t.Errorf("set on the topic: %+v", c)
	}
	if c = reduceTopicConfig(map[string]kafkaclient.ConfigValue{"retention.ms": {Value: "-1", Source: "DEFAULT_CONFIG"}}); c.retention != -1 {
		t.Errorf("infinite: %+v", c)
	}
	// A zero that was read is a value (nothing is kept), told from the zero of a retention that was not read.
	if c = reduceTopicConfig(map[string]kafkaclient.ConfigValue{"retention.ms": {Value: "0", Source: "DYNAMIC_TOPIC_CONFIG"}}); c.retention != 0 || !c.retentionRead {
		t.Errorf("zero read: %+v", c)
	}
	if c = reduceTopicConfig(map[string]kafkaclient.ConfigValue{"cleanup.policy": {Value: "delete", Source: "DEFAULT_CONFIG"}}); c.retentionRead {
		t.Errorf("not read: %+v", c)
	}

	_, k := onFake(t, KafkaOptions{}, kfake.NumBrokers(1), kfake.SeedTopics(1, "t"), kfake.BrokerConfigs(map[string]string{"log.retention.minutes": "30"}))
	topo, err := k.Topology(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := topo.Brokers[0].Config["log.retention.minutes"]; got != "30" {
		t.Errorf("minutes of the broker: %q (%v)", got, topo.Brokers[0].Config)
	}
}

// A record of the log of the metadata that sets the configuration of a topic has the next reading take
// that topic again, whatever the interval, and that one only; of a broker, the brokers' configurations
// again, though the last reading has just read them.
func TestAskConfigHasTheNextReadingTakeTheTopicOrTheBrokersAgain(t *testing.T) {
	clk := clock.NewManual(time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC))
	fc, k := onFake(t, KafkaOptions{Clock: clk, ConfigInterval: time.Hour}, kfake.NumBrokers(1), kfake.SeedTopics(1, "t", "u"))
	ctx := context.Background()
	if _, err := k.Topology(ctx); err != nil {
		t.Fatal(err)
	}
	clk.Advance(time.Minute)
	topics, brokers := configsAsked(fc)
	if _, err := k.Topology(ctx); err != nil {
		t.Fatal(err)
	}
	if topics.Load() != 0 || brokers.Load() != 0 {
		t.Fatalf("asked %d topics and %d brokers with nothing to ask", topics.Load(), brokers.Load())
	}
	k.AskConfig("t")
	k.AskConfig("nobody")         // a topic that is not there is not a request
	clk.Advance(25 * time.Second) // the capture comes long after the time a changed topic is read again
	if _, err := k.Topology(ctx); err != nil {
		t.Fatal(err)
	}
	if topics.Load() != 1 || brokers.Load() != 0 {
		t.Errorf("asked %d topics and %d brokers after AskConfig(t)", topics.Load(), brokers.Load())
	}
	clk.Advance(time.Minute) // past the time a changed topic is read again
	if _, err := k.Topology(ctx); err != nil {
		t.Fatal(err)
	}
	if topics.Load() != 1 {
		t.Errorf("asked %d topics: the topic is read again for a while, not forever", topics.Load())
	}
	// The brokers have just been read, and are read again all the same.
	k.RefreshConfigs()
	k.AskBrokerConfigs()
	if _, err := k.Topology(ctx); err != nil {
		t.Fatal(err)
	}
	before := brokers.Load()
	if before == 0 {
		t.Fatalf("the brokers were not asked again")
	}
	k.AskBrokerConfigs()
	if _, err := k.Topology(ctx); err != nil {
		t.Fatal(err)
	}
	if brokers.Load() == before {
		t.Errorf("the brokers read a moment ago were not asked again")
	}
}

// Asking does not wait for a reading in flight, and what is asked during a reading is read by the next:
// the reading may have taken the old value.
func TestAskConfigDoesNotWaitForAReadingAndIsNotLostByIt(t *testing.T) {
	fc, k := onFake(t, KafkaOptions{ConfigInterval: time.Hour}, kfake.NumBrokers(1), kfake.SeedTopics(1, "t", "u"))
	ctx := context.Background()
	if _, err := k.Topology(ctx); err != nil {
		t.Fatal(err)
	}
	k.mu.Lock()
	k.changedAt["t"] = time.Now().Add(-time.Hour) // long ago
	k.mu.Unlock()
	var armed atomic.Bool
	entered, release := make(chan struct{}, 8), make(chan struct{})
	fc.ControlKey(int16(kmsg.ListGroups), func(kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		if armed.Load() {
			entered <- struct{}{}
			select {
			case <-release:
			case <-time.After(10 * time.Second):
			}
		}
		return nil, nil, false
	})
	armed.Store(true)
	read := make(chan error, 1)
	go func() {
		_, err := k.Topology(ctx)
		read <- err
	}()
	<-entered
	done := make(chan struct{})
	go func() {
		defer close(done)
		k.AskConfig("t")
		k.AskBrokerConfigs()
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Error("asking waited for the reading")
	}
	armed.Store(false)
	close(release)
	if err := <-read; err != nil {
		t.Fatal(err)
	}
	topics, brokers := configsAsked(fc)
	if _, err := k.Topology(ctx); err != nil {
		t.Fatal(err)
	}
	if topics.Load() != 1 || brokers.Load() == 0 {
		t.Errorf("asked %d topics and %d brokers: what was asked during a reading is read by the next", topics.Load(), brokers.Load())
	}
}

// The topics known before the first reading are asked by name like those of a last reading: none reads as deleted
// for want of being listed.
func TestKnownTopicsBeforeTheFirstReading(t *testing.T) {
	_, k := onFake(t, KafkaOptions{}, kfake.NumBrokers(1), kfake.SeedTopics(1, "a"))
	k.KnowTopics([]string{"a", "gone"})
	if !slices.Equal(k.listed, []string{"a", "gone"}) {
		t.Fatalf("listed %v", k.listed)
	}
	if _, err := k.Topology(context.Background()); err != nil {
		t.Fatal(err)
	}
	k.KnowTopics([]string{"late"})
	if slices.Contains(k.listed, "late") {
		t.Errorf("a source that has read is not told: %v", k.listed)
	}
}
