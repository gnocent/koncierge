package collector

import (
	"context"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"

	"koncierge/internal/config"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// silence makes one node of a fake cluster go silent the way a paused broker
// does (docker pause): its listener still takes the connections and never
// reads them, and the connections it already holds read what is sent to them
// and answer nothing. kfake keeps a connection open and answers on it, so none
// of its own controls can say that.
type silence struct {
	node  int32
	calls atomic.Int32
	on    atomic.Bool

	mu   sync.Mutex
	held []net.Conn // the connections taken while silent, kept open until the end
}

// listen is the kfake.ListenFn: it wraps the listener of the silent node, the
// nodes being created in order.
func (s *silence) listen(network, address string) (net.Listener, error) {
	ln, err := net.Listen(network, address)
	if err != nil {
		return nil, err
	}
	if s.calls.Add(1)-1 != s.node {
		return ln, nil
	}
	return &silentListener{Listener: ln, s: s}, nil
}

// start silences the node.
func (s *silence) start() { s.on.Store(true) }

func (s *silence) release() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.held {
		c.Close()
	}
	s.held = nil
}

type silentListener struct {
	net.Listener
	s *silence
}

func (l *silentListener) Accept() (net.Conn, error) {
	for {
		conn, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if l.s.on.Load() {
			l.s.mu.Lock()
			l.s.held = append(l.s.held, conn)
			l.s.mu.Unlock()
			continue
		}
		return &silentConn{Conn: conn, s: l.s}, nil
	}
}

type silentConn struct {
	net.Conn
	s *silence
}

// Write loses what the silent node answers.
func (c *silentConn) Write(p []byte) (int, error) {
	if c.s.on.Load() {
		return len(p), nil
	}
	return c.Conn.Write(p)
}

const (
	// silentNode is the broker that goes silent, but in the test that asks it first.
	silentNode = int32(1)
	// slack is what a loaded machine may add to the delays of a cycle.
	slack = 5 * time.Second
	// margin is what a cycle may take past its budget.
	margin = 2 * time.Second
)

// onASilentNode reads a cluster of three brokers, one of which (node) is
// to go silent, with a group committed on each broker, and reads it once, so
// that the client holds connections to all of them. Everything is read at each
// capture, as it is at the first one.
func onASilentNode(t *testing.T, node int32) (*Cluster, *kfake.Cluster, *silence) {
	t.Helper()
	if testing.Short() {
		t.Skip("waits for the delays of the steps")
	}
	t.Parallel()
	quiet := &silence{node: node}
	t.Cleanup(quiet.release)
	fc := newFake(t, kfake.NumBrokers(3), kfake.SeedTopics(3, topicNames("mute", 6)...), kfake.ListenFn(quiet.listen))
	admin, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	nodes := map[int32]string{}
	for i := 0; len(nodes) < 3; i++ {
		group := fmt.Sprintf("group-%d", i)
		if node := fc.CoordinatorFor(group); nodes[node] == "" {
			nodes[node] = group
			var at kadm.Offsets
			at.Add(kadm.Offset{Topic: "mute.00000", Partition: 0, At: 1, LeaderEpoch: -1})
			if err := kadm.NewClient(admin).CommitAllOffsets(context.Background(), group, at); err != nil {
				t.Fatal(err)
			}
		}
	}
	c, _ := onFake(t, fc, nil)
	cl, err := kafkaclient.New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	src := source.NewKafka(cl, source.KafkaOptions{ConfigInterval: time.Nanosecond, LogDirInterval: time.Nanosecond})
	t.Cleanup(src.Close)
	c.SetSource(src)
	ctx := context.Background()
	c.CollectTopology(ctx)
	c.CollectOffsets(ctx)
	if h := c.Health(); !h.LastTopologyOK || !h.LastOffsetsOK || len(h.OffsetsErrors) != 0 {
		t.Fatalf("before the silence: %+v", h)
	}
	return c, fc, quiet
}

// A cycle ends at its budget whatever a broker does, and a broker that takes the
// connections and never answers costs the cycle the delay of one step, not
// more: the cycle reads three of them, one after the other, and the first that
// finds the broker silent sets it aside for the two others. It keeps what the
// other brokers gave with the errors of that one. The first cycle finds its
// connections open and silent, the second finds them dead and opens new ones,
// which are taken and never read.
func TestSilentBrokerKeepsAnOffsetsCycleInItsBudget(t *testing.T) {
	c, fc, quiet := onASilentNode(t, silentNode)
	quiet.start()
	checkSilentOffsets(t, c, fc, silentNode)
}

// The same when the metadata is asked of the silent broker first: the cycle
// goes on with the next one and pays no more than that one delay.
func TestSilentBrokerFirstAskedKeepsAnOffsetsCycleInItsBudget(t *testing.T) {
	c, fc, quiet := onASilentNode(t, 0)
	quiet.start()
	checkSilentOffsets(t, c, fc, 0)
}

// checkSilentOffsets reads the offsets twice, with a record more on every
// partition that the brokers that answer lead before each cycle.
func checkSilentOffsets(t *testing.T, c *Cluster, fc *kfake.Cluster, silent int32) {
	t.Helper()
	var healthy []string
	for i, addr := range fc.ListenAddrs() {
		if int32(i) != silent {
			healthy = append(healthy, addr)
		}
	}
	prod, err := kgo.NewClient(kgo.SeedBrokers(healthy...), kgo.RecordPartitioner(kgo.ManualPartitioner()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(prod.Close)
	for cycle := 1; cycle <= 2; cycle++ {
		for topic := range 6 {
			for p := range int32(3) {
				name := fmt.Sprintf("mute.%05d", topic)
				if fc.LeaderFor(name, p) == silent {
					continue
				}
				if err := prod.ProduceSync(context.Background(), &kgo.Record{Topic: name, Partition: p, Value: []byte("x")}).FirstErr(); err != nil {
					t.Fatal(err)
				}
			}
		}
		before := c.Latest().Offsets
		start := time.Now()
		c.CollectOffsets(context.Background())
		took := time.Since(start)
		h := c.Health()
		t.Logf("cycle %d: %s, errors %q", cycle, took.Round(time.Millisecond), h.OffsetsErrors)
		if took > offsetsBudget+margin {
			t.Errorf("cycle %d took %s for a budget of %s", cycle, took.Round(time.Millisecond), offsetsBudget)
		}
		if step := kafkaclient.StepTimeout; took > step+slack {
			t.Errorf("cycle %d took %s for one step of %s", cycle, took.Round(time.Millisecond), step)
		}
		s := c.Latest().Offsets
		if !h.LastOffsetsOK || s == before {
			t.Fatalf("cycle %d: the cycle is lost: %+v", cycle, h)
		}
		if joined := strings.Join(h.OffsetsErrors, "|"); !strings.Contains(joined, fmt.Sprintf("broker %d", silent)) || !strings.Contains(joined, "commits: 1 groups") {
			t.Errorf("cycle %d: the silent broker is not said: %v", cycle, h.OffsetsErrors)
		}
		for topic := range 6 {
			name := fmt.Sprintf("mute.%05d", topic)
			for p := range int32(3) {
				end, read := s.End[name][p]
				if led := fc.LeaderFor(name, p) == silent; read == led {
					t.Errorf("cycle %d: %s/%d led by the silent broker %v, end offset read %v", cycle, name, p, led, read)
				} else if read && end != int64(cycle) {
					t.Errorf("cycle %d: %s/%d end offset %d, want %d", cycle, name, p, end, cycle)
				}
				if _, read := s.Start[name][p]; read == (fc.LeaderFor(name, p) == silent) {
					t.Errorf("cycle %d: %s/%d start offset read %v", cycle, name, p, read)
				}
			}
		}
		if got := len(s.Commits); got != 2 {
			t.Errorf("cycle %d: the commits of %d groups are kept, not those of the two others", cycle, got)
		}
	}
}

// The same for a capture of the topology: every step is due, and the brokers
// that answer give their part. The silent broker is paid for once, by the first
// step that asks it: the others leave it out for the rest of the capture.
func TestSilentBrokerKeepsATopologyCaptureInItsBudget(t *testing.T) {
	c, _, quiet := onASilentNode(t, silentNode)
	quiet.start()
	checkSilentTopology(t, c, silentNode)
}

// The same when the metadata is asked of the silent broker first (the brokers
// are tried in the order of their IDs): the capture goes on with the next one
// and pays no more than that one delay.
func TestSilentBrokerFirstAskedKeepsATopologyCaptureInItsBudget(t *testing.T) {
	c, _, quiet := onASilentNode(t, 0)
	quiet.start()
	checkSilentTopology(t, c, 0)
}

// checkSilentTopology reads the topology twice, the first time on connections
// that are silent, the second on new ones that are taken and never read.
func checkSilentTopology(t *testing.T, c *Cluster, silent int32) {
	t.Helper()
	for capture := 1; capture <= 2; capture++ {
		before := c.Latest().Topology
		start := time.Now()
		c.CollectTopology(context.Background())
		took := time.Since(start)
		h := c.Health()
		topo := c.Latest().Topology
		t.Logf("capture %d: %s, errors %q", capture, took.Round(time.Millisecond), topo.Errors)
		if took > topologyBudget+margin {
			t.Errorf("capture %d took %s for a budget of %s", capture, took.Round(time.Millisecond), topologyBudget)
		}
		if step := kafkaclient.StepTimeout; took > step+slack {
			t.Errorf("capture %d took %s for one step of %s", capture, took.Round(time.Millisecond), step)
		}
		if !h.LastTopologyOK || topo == before || h.PartialErrors == 0 {
			t.Fatalf("capture %d: the silent broker is not said: %+v", capture, h)
		}
		if len(topo.Topics) != 6 || len(topo.Brokers) != 3 {
			t.Errorf("capture %d: %d topics, %d brokers", capture, len(topo.Topics), len(topo.Brokers))
		}
		if joined := strings.Join(topo.Errors, "|"); !strings.Contains(joined, fmt.Sprintf("broker %d", silent)) {
			t.Errorf("capture %d: the silent broker is not said: %v", capture, topo.Errors)
		}
		if !slices.Equal(topo.Mute, []int32{silent}) {
			t.Errorf("capture %d: silent brokers %v, want [%d]", capture, topo.Mute, silent)
		}
	}
}
