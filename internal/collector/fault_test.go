package collector

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/sasl"
	"github.com/twmb/franz-go/pkg/sasl/plain"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// onFake reads a fake broker through the real client and the real source:
// the requests are those a real Kafka would receive.
func onFake(t *testing.T, fc *kfake.Cluster, change func(*config.Cluster)) (*Cluster, *source.Kafka) {
	t.Helper()
	cfg := config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs(),
		Collect:   config.Collect{TopologyInterval: 30 * time.Second, OffsetsInterval: 15 * time.Second},
		Retention: config.Retention{Fine: time.Hour, Coarse: time.Hour, Aggregates: time.Hour, Topology: time.Hour}}
	if change != nil {
		change(&cfg)
	}
	cl, err := kafkaclient.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	src := source.NewKafka(cl, source.KafkaOptions{})
	t.Cleanup(src.Close)
	hist, err := store.OpenHistory(context.Background(), t.TempDir(), cfg.ID, clock.Real{}, cfg.Retention)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { hist.Close() })
	return New(cfg, src, hist, Options{Log: quiet()}), src
}

func newFake(t *testing.T, opts ...kfake.Opt) *kfake.Cluster {
	t.Helper()
	fc, err := kfake.NewCluster(opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	return fc
}

func topicNames(prefix string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("%s.%05d", prefix, i)
	}
	return out
}

// TestLoadOnABroker counts, at 100,000 partitions and on the broker's side,
// what a cycle asks: the figures of the documentation.
func TestLoadOnABroker(t *testing.T) {
	if testing.Short() || raceDetector {
		t.Skip("100,000 partitions, in measured time")
	}
	fc := newFake(t, kfake.NumBrokers(12), kfake.SeedTopics(4, topicNames("load", 25_000)...))
	var mu sync.Mutex
	seen := map[int16]int{}
	fc.Control(func(r kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		mu.Lock()
		seen[r.Key()]++
		mu.Unlock()
		return nil, nil, false
	})
	c, src := onFake(t, fc, nil)
	ctx := context.Background()

	start := time.Now()
	c.CollectTopology(ctx)
	capture := time.Since(start)
	topo := c.Latest().Topology
	if n := topo.Counts(); n.Partitions != 100_000 || n.Brokers != 12 {
		t.Fatalf("counts: %+v", n)
	}
	if capture > 30*time.Second {
		t.Errorf("a capture took %s", capture)
	}
	mu.Lock()
	seen = map[int16]int{}
	mu.Unlock()
	before := src.Load()
	const cycles = 4
	start = time.Now()
	for range cycles {
		c.CollectOffsets(ctx)
	}
	took := time.Since(start) / cycles
	if h := c.Health(); !h.LastOffsetsOK {
		t.Fatalf("offsets: %+v", h)
	}
	if took > 15*time.Second {
		t.Errorf("a cycle took %s", took)
	}

	var sent, written, read int64
	busiest := int64(0)
	for i, b := range src.Load() {
		n := b.Requests - before[i].Requests
		sent += n
		written += b.Written - before[i].Written
		read += b.Read - before[i].Read
		busiest = max(busiest, n)
	}
	mu.Lock()
	onBroker := 0
	for _, n := range seen {
		onBroker += n
	}
	mu.Unlock()
	if int64(onBroker) != sent {
		t.Errorf("the client counted %d requests, the brokers %d", sent, onBroker)
	}
	// Each read goes to each broker once, and at 15 s the rest is small.
	if perCycle := busiest / cycles; perCycle > 6 {
		t.Errorf("%d requests per cycle on the busiest broker", perCycle)
	}
	t.Logf("capture %s; offsets cycle %s: %d requests, %d on the busiest broker, %.1f MiB read, %.1f MiB written",
		capture.Round(time.Millisecond), took.Round(time.Millisecond), sent/cycles, busiest/cycles, float64(read)/cycles/(1<<20), float64(written)/cycles/(1<<20))
}

// counting counts the cycles of offsets and how many run at once.
type counting struct {
	source.Source
	cycles, running, most atomic.Int64
}

func (s *counting) Offsets(ctx context.Context, topics, groups []string) (*source.OffsetsSample, error) {
	n := s.running.Add(1)
	defer s.running.Add(-1)
	for {
		m := s.most.Load()
		if n <= m || s.most.CompareAndSwap(m, n) {
			break
		}
	}
	s.cycles.Add(1)
	return s.Source.Offsets(ctx, topics, groups)
}

// A broker ten times slower gets a collection that goes slower, with no cycle
// over another, and that comes back by itself.
func TestSlowBrokerSlowsTheCollection(t *testing.T) {
	fc := newFake(t, kfake.NumBrokers(3), kfake.SeedTopics(2, topicNames("slow", 10)...))
	var delay atomic.Int64
	fc.ControlKey(int16(kmsg.ListOffsets), func(kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		if d := time.Duration(delay.Load()); d > 0 {
			fc.SleepControl(func() { time.Sleep(d) })
		}
		return nil, nil, false
	})
	c, src := onFake(t, fc, func(cfg *config.Cluster) {
		cfg.Collect = config.Collect{TopologyInterval: time.Hour, OffsetsInterval: 40 * time.Millisecond}
	})
	s := &counting{Source: src}
	c.SetSource(s)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.Run(ctx)
	}()
	defer func() {
		cancel()
		<-done
	}()
	rate := func() float64 {
		first := s.cycles.Load()
		time.Sleep(1500 * time.Millisecond)
		return float64(s.cycles.Load()-first) / 1.5
	}
	waitUntil(t, 5*time.Second, "a first reading", func() bool { return c.Latest().Offsets != nil })
	normal := rate()
	delay.Store(int64(150 * time.Millisecond))
	time.Sleep(500 * time.Millisecond)
	slow := rate()
	if slow > normal/3 {
		t.Errorf("%.1f cycles a second under a slow broker, %.1f before", slow, normal)
	}
	if h := c.Health(); h.PacedMs == 0 {
		t.Errorf("not said: %+v", h)
	}
	delay.Store(0)
	waitUntil(t, 10*time.Second, "the normal pace", func() bool { return c.Health().PacedMs == 0 })
	if back := rate(); back < normal/2 {
		t.Errorf("%.1f cycles a second back to normal, %.1f before", back, normal)
	}
	if m := s.most.Load(); m != 1 {
		t.Errorf("%d cycles at once", m)
	}
}

func waitUntil(t *testing.T, limit time.Duration, what string, ok func() bool) {
	t.Helper()
	end := time.Now().Add(limit)
	for !ok() {
		if time.Now().After(end) {
			t.Fatalf("timeout: %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// fakeThrottle is a source a broker asks to slow down.
type fakeThrottle struct {
	source.Source
	wait time.Duration
}

func (s fakeThrottle) Throttled() time.Duration { return s.wait }

func TestThrottleSetsThePace(t *testing.T) {
	c := New(config.Cluster{ID: "c"}, fakeThrottle{wait: 40 * time.Second}, nil, Options{Log: quiet()})
	if got := c.pace(15*time.Second, 100*time.Millisecond); got != 40*time.Second {
		t.Errorf("pace: %s", got)
	}
	c = New(config.Cluster{ID: "c"}, fakeThrottle{wait: time.Hour}, nil, Options{Log: quiet()})
	if got := c.pace(15*time.Second, 0); got != paceLimit*15*time.Second {
		t.Errorf("pace is bounded: %s", got)
	}
	c = New(config.Cluster{ID: "c"}, fakeThrottle{}, nil, Options{Log: quiet()})
	if got := c.pace(15*time.Second, time.Second); got != 15*time.Second || c.Health().PacedMs != 0 {
		t.Errorf("a quiet cluster keeps its pace: %s", got)
	}
}

// A replay (sim_replay) runs on a clock thousands of times faster than the machine: a cycle of two milliseconds lasts
// minutes on it. If the collection slowed down on that, it would read nothing for a slice of five minutes of the
// replay, and a rule that compares with the day before would find a hole in its reference (rules.spec.ts, 18 November).
// Once the clock has caught up with the real one, the pace is the usual one.
func TestAReplayedClockKeepsThePaceUntilItCatchesUp(t *testing.T) {
	base := clock.NewManual(time.Date(2026, 11, 18, 5, 0, 0, 0, time.UTC))
	c := New(config.Cluster{ID: "c"}, fakeThrottle{}, nil, Options{Clock: clock.NewScaled(base, 72*time.Hour, 6000), Log: quiet()})
	if got := c.pace(15*time.Second, 10*time.Minute); got != 15*time.Second || c.Health().PacedMs != 0 {
		t.Errorf("a cycle of the replay slowed the collection down: %s", got)
	}
	base.Advance(time.Minute) // 72 hours at 6000 times take 43 seconds
	if got := c.pace(15*time.Second, 10*time.Minute); got != paceLimit*15*time.Second {
		t.Errorf("a slow cycle of the clock that has caught up: %s", got)
	}
}

// The last cycle of a replay begins in the past and ends in the present: timed on the clock of the replay, it seems to
// last minutes, and the collection stopped for up to twenty waits right when the page was opened.
func TestTheLastCycleOfAReplayDoesNotSlowTheCollectionDown(t *testing.T) {
	base := clock.NewManual(time.Date(2026, 11, 18, 5, 0, 0, 0, time.UTC))
	c := New(config.Cluster{ID: "c"}, fakeThrottle{}, nil, Options{Clock: clock.NewScaled(base, 72*time.Hour, 6000), Log: quiet()})
	over := func(context.Context) { base.Advance(time.Minute) } // 72 hours at 6000 times take 43 seconds
	if got := c.cycle(context.Background(), 15*time.Second, over, nil); got != 15*time.Second || c.Health().PacedMs != 0 {
		t.Errorf("the wait after the last cycle of the replay: %s", got)
	}
	slow := func(context.Context) { base.Advance(time.Minute) }
	if got := c.cycle(context.Background(), 15*time.Second, slow, nil); got != 3*time.Minute {
		t.Errorf("the wait after a cycle of a minute in the present: %s", got)
	}
}

// Configurations are asked by batches, a real Kafka failing on one request for
// thousands of topics, and a lost batch costs no value already known.
func TestConfigsByBatches(t *testing.T) {
	names := topicNames("batch", 2500)
	kept := names[2400]
	fc := newFake(t, kfake.NumBrokers(3), kfake.SeedTopics(1, names...))
	ctx := context.Background()
	admin, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	value := "1000"
	if _, err := kadm.NewClient(admin).AlterTopicConfigs(ctx, []kadm.AlterConfig{{Op: kadm.SetConfig, Name: "retention.ms", Value: &value}}, kept); err != nil {
		t.Fatal(err)
	}
	cl, err := kafkaclient.New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	src := source.NewKafka(cl, source.KafkaOptions{ConfigInterval: time.Nanosecond}) // a full read at each capture
	t.Cleanup(src.Close)

	var requests, biggest atomic.Int64
	var lose atomic.Bool
	fc.ControlKey(int16(kmsg.DescribeConfigs), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resources := req.(*kmsg.DescribeConfigsRequest).Resources
		if resources[0].ResourceType != kmsg.ConfigResourceTypeTopic {
			return nil, nil, false // the brokers, one request each
		}
		requests.Add(1)
		if n := int64(len(resources)); n > biggest.Load() {
			biggest.Store(n)
		}
		for _, r := range resources {
			if lose.Load() && r.ResourceName == kept {
				return nil, errors.New("past the read timeout"), true
			}
		}
		return nil, nil, false
	})

	topo, err := src.Topology(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n := biggest.Load(); n != 1000 || requests.Load() != 3 {
		t.Errorf("%d requests, the biggest for %d topics", requests.Load(), n)
	}
	if got := topo.Topic(kept).Config["retention.ms"]; got != value || len(topo.Errors) != 0 {
		t.Fatalf("retention %q, errors %v", got, topo.Errors)
	}

	lose.Store(true)
	short, cancel := context.WithTimeout(ctx, 2*time.Second) // the client keeps trying up to 10 s
	defer cancel()
	topo, err = src.Topology(short)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(topo.Errors, "|"), "topic configs") {
		t.Errorf("a lost batch is not said: %v", topo.Errors)
	}
	if got := topo.Topic(kept).Config["retention.ms"]; got != value {
		t.Errorf("a lost batch cost its value: %q", got)
	}
}

// A partial answer of one broker leaves the rest of the reading.
func TestOneBrokerFailsOneRequest(t *testing.T) {
	fc := newFake(t, kfake.NumBrokers(3), kfake.SeedTopics(2, topicNames("part", 10)...))
	fc.ControlKey(int16(kmsg.DescribeLogDirs), func(kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		if fc.CurrentNode() == 1 {
			return nil, errors.New("this broker does not answer that"), true
		}
		return nil, nil, false
	})
	c, _ := onFake(t, fc, nil)
	c.CollectTopology(context.Background())
	h := c.Health()
	topo := c.Latest().Topology
	if !h.LastTopologyOK || topo == nil || len(topo.Topics) != 10 {
		t.Fatalf("the reading is lost: %+v", h)
	}
	if h.PartialErrors == 0 || !strings.Contains(strings.Join(topo.Errors, "|"), "log dirs") {
		t.Errorf("not said: %+v", topo.Errors)
	}
}

func TestABrokerGoes(t *testing.T) {
	fc := newFake(t, kfake.NumBrokers(4), kfake.SeedTopics(4, topicNames("gone", 8)...))
	c, _ := onFake(t, fc, nil)
	ctx := context.Background()
	c.CollectTopology(ctx)
	c.CollectOffsets(ctx)
	if err := fc.RemoveNode(fc.CurrentNode() + 1); err != nil {
		if err2 := fc.RemoveNode(1); err2 != nil {
			t.Fatalf("%v, %v", err, err2)
		}
	}
	c.CollectTopology(ctx)
	c.CollectOffsets(ctx)
	if h := c.Health(); !h.LastTopologyOK || !h.LastOffsetsOK {
		t.Fatalf("after a broker left: %+v", h)
	}
	if n := c.Latest().Topology.Counts(); n.Brokers != 3 || n.Partitions != 32 {
		t.Errorf("counts: %+v", n)
	}
}

// A coordinator that moves leaves the commits readable.
func TestCoordinatorMoves(t *testing.T) {
	fc := newFake(t, kfake.NumBrokers(3), kfake.SeedTopics(2, "t"))
	cl, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...))
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	adm := kadm.NewClient(cl)
	ctx := context.Background()
	var offsets kadm.Offsets
	offsets.Add(kadm.Offset{Topic: "t", Partition: 0, At: 5, LeaderEpoch: -1})
	if err := adm.CommitAllOffsets(ctx, "g", offsets); err != nil {
		t.Fatal(err)
	}
	c, _ := onFake(t, fc, nil)
	c.CollectTopology(ctx)
	c.CollectOffsets(ctx)
	if v := c.Latest().Offsets.Commits["g"]["t"][0]; v != 5 {
		t.Fatalf("commit: %d", v)
	}
	fc.RehashCoordinators()
	c.CollectTopology(ctx)
	c.CollectOffsets(ctx)
	h := c.Health()
	if !h.LastOffsetsOK || c.Latest().Offsets.Commits["g"]["t"][0] != 5 {
		t.Errorf("after the move: %+v, %+v", h, c.Latest().Offsets.Commits)
	}
}

// A cut, then the cluster back: the collection says it and comes back by itself.
func TestCutAndBack(t *testing.T) {
	first, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(2, "t"))
	if err != nil {
		t.Fatal(err)
	}
	addr := first.ListenAddrs()[0]
	var port int
	if _, err := fmt.Sscanf(addr[strings.LastIndex(addr, ":"):], ":%d", &port); err != nil {
		t.Fatal(err)
	}
	c, _ := onFake(t, first, nil)
	ctx := context.Background()
	c.CollectTopology(ctx)
	first.Close()
	short, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	c.CollectTopology(short)
	if h := c.Health(); h.LastTopologyOK || h.TopologyFailures != 1 {
		t.Fatalf("the cut is not said: %+v", h)
	}
	second := newFake(t, kfake.NumBrokers(1), kfake.Ports(port), kfake.SeedTopics(2, "t"))
	_ = second
	waitUntil(t, 30*time.Second, "the cluster back", func() bool {
		c.CollectTopology(ctx)
		return c.Health().LastTopologyOK
	})
}

// panicking breaks a reading once.
type panicking struct {
	source.Source
	broken atomic.Bool
}

func (s *panicking) Offsets(ctx context.Context, topics, groups []string) (*source.OffsetsSample, error) {
	if s.broken.CompareAndSwap(false, true) {
		panic("a fault in a cycle")
	}
	return s.Source.Offsets(ctx, topics, groups)
}

func TestABrokenCycleStaysThere(t *testing.T) {
	fc := newFake(t, kfake.NumBrokers(1), kfake.SeedTopics(2, "t"))
	c, src := onFake(t, fc, func(cfg *config.Cluster) {
		cfg.Collect = config.Collect{TopologyInterval: time.Hour, OffsetsInterval: 20 * time.Millisecond}
	})
	c.SetSource(&panicking{Source: src})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.Run(ctx)
	}()
	waitUntil(t, 5*time.Second, "the next cycles", func() bool { return c.Latest().Offsets != nil })
	cancel()
	<-done
	if h := c.Health(); h.Panics != 1 {
		t.Errorf("not counted: %+v", h)
	}
}

// A history that takes no more writes: the direct goes on, and it is said.
func TestStoreFailureIsSaid(t *testing.T) {
	fc := newFake(t, kfake.NumBrokers(1), kfake.SeedTopics(2, "t"))
	c, _ := onFake(t, fc, nil)
	ctx := context.Background()
	c.CollectTopology(ctx)
	if h := c.Health(); h.StoreError != "" {
		t.Fatalf("before: %+v", h)
	}
	// As a full disk would: the files can no longer be written.
	if err := c.hist.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(c.hist.Dir(), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(c.hist.Dir(), 0o750) })
	first := c.Latest().Topology.At
	time.Sleep(5 * time.Millisecond)
	c.CollectTopology(ctx)
	h := c.Health()
	if h.StoreError == "" || !h.LastTopologyOK || c.Latest().Topology.At == first {
		t.Errorf("the direct stopped or nothing was said: %+v", h)
	}
	if err := os.Chmod(c.hist.Dir(), 0o750); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	c.CollectTopology(ctx)
	if h := c.Health(); h.StoreError != "" {
		t.Errorf("the disk has room again: %+v", h)
	}
}

func restricted(t *testing.T) (*kfake.Cluster, func(*config.Cluster)) {
	t.Helper()
	allow := func(res kmsg.ACLResourceType, name string, pattern kmsg.ACLResourcePatternType, op kmsg.ACLOperation) kfake.ACL {
		return kfake.ACL{Resource: res, Name: name, Pattern: pattern, Operation: op, Allow: true}
	}
	const prefixed, literal = kmsg.ACLResourcePatternTypePrefixed, kmsg.ACLResourcePatternTypeLiteral
	fc := newFake(t, kfake.NumBrokers(3), kfake.EnableSASL(), kfake.EnableACLs(), kfake.Superuser("PLAIN", "root", "root"),
		kfake.User("PLAIN", "watch", "watch",
			allow(kmsg.ACLResourceTypeCluster, "kafka-cluster", literal, kmsg.ACLOperationDescribe),
			allow(kmsg.ACLResourceTypeTopic, "ok.", prefixed, kmsg.ACLOperationDescribe),
			allow(kmsg.ACLResourceTypeTopic, "ok.", prefixed, kmsg.ACLOperationDescribeConfigs),
			allow(kmsg.ACLResourceTypeTopic, "half.", prefixed, kmsg.ACLOperationDescribe)),
		kfake.SeedTopics(2, append(append(topicNames("ok", 5), topicNames("half", 5)...), topicNames("no", 5)...)...))
	return fc, func(cfg *config.Cluster) {
		cfg.SASL = config.SASL{Mechanism: "PLAIN", Username: "watch", Password: "watch"}
	}
}

// What the principal may not read is said in one line, and the rest comes back.
func TestRefusedRightsLeaveTheRest(t *testing.T) {
	fc, as := restricted(t)
	c, _ := onFake(t, fc, as)
	ctx := context.Background()
	c.CollectTopology(ctx)
	h := c.Health()
	if !h.LastTopologyOK {
		t.Fatalf("the reading is lost: %+v", h)
	}
	topo := c.Latest().Topology
	if len(topo.Topics) != 10 {
		t.Errorf("%d topics", len(topo.Topics))
	}
	joined := strings.Join(topo.Errors, "|")
	if !strings.Contains(joined, "topic configs: 5 refused") {
		t.Errorf("errors: %v", topo.Errors)
	}
	if strings.Count(joined, "half.") != 0 {
		t.Errorf("one line per cause, not one per topic: %v", topo.Errors)
	}
	// Refused once, not asked again at each capture.
	var asked atomic.Int64
	fc.ControlKey(int16(kmsg.DescribeConfigs), func(kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		asked.Add(1)
		return nil, nil, false
	})
	c.CollectTopology(ctx)
	if n := asked.Load(); n != 0 {
		t.Errorf("%d requests for what stays refused", n)
	}
	c.CollectOffsets(ctx)
	if h := c.Health(); !h.LastOffsetsOK {
		t.Errorf("offsets: %+v", h)
	}
	if n := len(c.Latest().Offsets.End); n != 10 {
		t.Errorf("offsets of %d topics", n)
	}
}

// A topic out of reach is one topic less, not the offsets of the whole cluster.
func TestTopicOutOfReachKeepsTheOffsets(t *testing.T) {
	fc, as := restricted(t)
	c, _ := onFake(t, fc, as)
	ctx := context.Background()
	c.CollectTopology(ctx)
	root, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.SASL(plainAuth("root")))
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	b := kadm.NewACLs().Allow("User:watch").AllowHosts("*").Topics("ok.").ResourcePatternType(kadm.ACLPatternPrefixed).Operations(kadm.OpDescribe, kadm.OpDescribeConfigs)
	if err := b.ValidateDelete(); err != nil {
		t.Fatal(err)
	}
	if _, err := kadm.NewClient(root).DeleteACLs(ctx, b); err != nil {
		t.Fatal(err)
	}
	c.CollectTopology(ctx)
	c.CollectOffsets(ctx)
	if h := c.Health(); !h.LastOffsetsOK {
		t.Fatalf("offsets: %+v", h)
	}
	if n := len(c.Latest().Offsets.End); n != 5 {
		t.Errorf("offsets of %d topics", n)
	}
}

// A lost reading of the reassignments says nothing of them: taken for none, each
// partition moving would finish, then start again at the next capture.
func TestLostReassignmentsKeepTheLastOnes(t *testing.T) {
	fc := newFake(t, kfake.NumBrokers(3), kfake.SeedTopics(1, "moving"))
	cl, err := kafkaclient.New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	src := source.NewKafka(cl, source.KafkaOptions{})
	t.Cleanup(src.Close)
	var lose atomic.Bool
	fc.ControlKey(int16(kmsg.ListPartitionReassignments), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.ListPartitionReassignmentsResponse)
		if lose.Load() {
			resp.ErrorCode = kerr.RequestTimedOut.Code
			return resp, nil, true
		}
		p := kmsg.NewListPartitionReassignmentsResponseTopicPartition()
		p.Partition, p.AddingReplicas = 0, []int32{2}
		tp := kmsg.NewListPartitionReassignmentsResponseTopic()
		tp.Topic, tp.Partitions = "moving", []kmsg.ListPartitionReassignmentsResponseTopicPartition{p}
		resp.Topics = append(resp.Topics, tp)
		return resp, nil, true
	})
	ctx := context.Background()
	for _, lost := range []bool{false, true} {
		lose.Store(lost)
		topo, err := src.Topology(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if got := topo.Topic("moving").Partitions[0].Adding; len(got) != 1 || got[0] != 2 {
			t.Errorf("lost %v: adding %v, errors %v", lost, got, topo.Errors)
		}
		if said := strings.Contains(strings.Join(topo.Errors, "|"), "reassignments"); said != lost {
			t.Errorf("lost %v: errors %v", lost, topo.Errors)
		}
	}
}

// A configuration that did not come is not an empty one: the source says so.
func TestLostConfigsAreUnread(t *testing.T) {
	fc := newFake(t, kfake.NumBrokers(1), kfake.SeedTopics(1, "t"))
	cl, err := kafkaclient.New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	src := source.NewKafka(cl, source.KafkaOptions{})
	t.Cleanup(src.Close)
	var lose atomic.Bool
	lose.Store(true)
	fc.ControlKey(int16(kmsg.DescribeConfigs), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		r := req.(*kmsg.DescribeConfigsRequest)
		if !lose.Load() || r.Resources[0].ResourceType != kmsg.ConfigResourceTypeTopic {
			return nil, nil, false
		}
		return nil, errors.New("past the read timeout"), true
	})
	short, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	topo, err := src.Topology(short)
	if err != nil {
		t.Fatal(err)
	}
	if !topo.Topic("t").ConfigUnread {
		t.Errorf("not said: %+v", topo.Topic("t"))
	}
	lose.Store(false)
	if topo, err = src.Topology(context.Background()); err != nil {
		t.Fatal(err)
	}
	if topo.Topic("t").ConfigUnread {
		t.Errorf("read, and still unread: %+v", topo.Topic("t"))
	}
}

// A right withdrawn is not a topic deleted: the journal must not say so.
func TestWithdrawnRightIsNoDeletion(t *testing.T) {
	fc, as := restricted(t)
	c, _ := onFake(t, fc, as)
	ctx := context.Background()
	c.CollectTopology(ctx)

	root, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.SASL(plainAuth("root")))
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	adm := kadm.NewClient(root)
	b := kadm.NewACLs().Allow("User:watch").AllowHosts("*").Topics("ok.").ResourcePatternType(kadm.ACLPatternPrefixed).Operations(kadm.OpDescribe, kadm.OpDescribeConfigs)
	if err := b.ValidateDelete(); err != nil {
		t.Fatal(err)
	}
	if _, err := adm.DeleteACLs(ctx, b); err != nil {
		t.Fatal(err)
	}
	c.CollectTopology(ctx)
	h := c.Health()
	if !h.LastTopologyOK {
		t.Fatalf("reading: %+v", h)
	}
	events, _, err := c.hist.Events(ctx, 0, time.Now().Add(time.Minute).UnixMilli(), []string{store.EvTopicDeleted}, 100, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 0 {
		t.Errorf("deleted, the journal says: %+v", events)
	}
	if !strings.Contains(strings.Join(c.Latest().Topology.Errors, "|"), "not authorized") {
		t.Errorf("not said: %v", c.Latest().Topology.Errors)
	}
}

// The check names the rights that are missing, and only them.
func TestCheckNamesTheRights(t *testing.T) {
	fc, as := restricted(t)
	_, src := onFake(t, fc, as)
	var writes atomic.Int64
	fc.Control(func(r kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		switch kmsg.Key(r.Key()) {
		case kmsg.CreateTopics, kmsg.DeleteTopics, kmsg.Produce, kmsg.OffsetCommit, kmsg.IncrementalAlterConfigs, kmsg.AlterConfigs, kmsg.CreatePartitions:
			writes.Add(1)
		}
		return nil, nil, false
	})
	state := map[string]string{}
	for _, l := range src.Check(context.Background()) {
		state[l.Step] = l.State
	}
	if state["connection"] != kafkaclient.CheckOK || state["topics"] != kafkaclient.CheckOK {
		t.Fatalf("state: %+v", state)
	}
	if state["topic configurations"] != kafkaclient.CheckDenied {
		t.Errorf("topic configurations: %+v", state)
	}
	if state["broker configurations"] != kafkaclient.CheckDenied {
		t.Errorf("broker configurations: %+v", state)
	}
	if writes.Load() != 0 {
		t.Errorf("%d writes", writes.Load())
	}
}

func plainAuth(user string) sasl.Mechanism {
	return plain.Auth{User: user, Pass: user}.AsMechanism()
}
