package kafkaclient

import (
	"context"
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/config"
)

// gate is a dialer that lets the connections through until it is closed (as a certificate that expires
// in operation: the connections that are open hold, each new handshake is refused), and then refuses
// them (refuse) or leaves them hanging until their context ends (hang).
type gate struct {
	closed atomic.Bool
	hang   atomic.Bool
}

func (g *gate) dial(inner func(ctx context.Context, network, host string) (net.Conn, error)) func(ctx context.Context, network, host string) (net.Conn, error) {
	return func(ctx context.Context, network, host string) (net.Conn, error) {
		if g.closed.Load() {
			if g.hang.Load() {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return nil, errors.New("tls: handshake refused for the test")
		}
		return inner(ctx, network, host)
	}
}

// gated opens a client on a cluster of three brokers whose new connections can be refused.
func gated(t *testing.T) (*kfake.Cluster, *Client, *gate) {
	t.Helper()
	fc, err := kfake.NewCluster(kfake.NumBrokers(3), kfake.SeedTopics(2, "a", "b"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	cfg := config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()}
	opts, err := Options(cfg)
	if err != nil {
		t.Fatal(err)
	}
	g := &gate{}
	m := &meter{brokers: map[int32]*BrokerLoad{}}
	cl, err := kgo.NewClient(append(opts, kgo.Dialer(g.dial(heardDialer(heardTimeout))), kgo.WithHooks(m))...)
	if err != nil {
		t.Fatal(err)
	}
	c := &Client{cl: cl, cfg: cfg, meter: m}
	t.Cleanup(c.Close)
	return fc, c, g
}

// servesQuorum makes the brokers of fc answer the request for the quorum with three voters.
func servesQuorum(fc *kfake.Cluster) {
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
}

// warm opens the ordinary connection of every broker.
func warm(t *testing.T, c *Client) {
	t.Helper()
	for _, id := range c.known.get() {
		if _, err := c.cl.Broker(int(id)).RetriableRequest(context.Background(), kmsg.NewPtrApiVersionsRequest()); err != nil {
			t.Fatal(err)
		}
	}
}

// A certificate that expires in operation: the connections that are open hold, every new handshake is
// refused. The request for the quorum, which goes on a connection of its own, cannot open it: that is
// no word of the quorum, and it is read on the ordinary connection.
func TestTheQuorumIsReadOnTheOrdinaryConnectionWhenNewOnesAreRefused(t *testing.T) {
	t.Parallel()
	fc, cl, g := gated(t)
	servesQuorum(fc)
	ctx := Cycle(context.Background())
	if _, err := cl.Metadata(ctx); err != nil {
		t.Fatal(err)
	}
	warm(t, cl)
	g.closed.Store(true)
	q, err := cl.Quorum(ctx)
	if err != nil || len(q.Voters) != 3 {
		t.Fatalf("quorum %+v, %v", q, err)
	}
}

// The same, and the controllers hold the request on the ordinary connection too: that is a quorum that
// does not answer, whatever the connection.
func TestAQuorumThatHoldsTheRequestOnTheFallbackIsHeld(t *testing.T) {
	t.Parallel()
	fc, cl, g := gated(t)
	cl.quorumWait = 150 * time.Millisecond
	quorumKnown(fc)
	holdQuorum(fc)
	ctx := Cycle(context.Background())
	if _, err := cl.Metadata(ctx); err != nil {
		t.Fatal(err)
	}
	warm(t, cl)
	g.closed.Store(true)
	_, err := cl.Quorum(ctx)
	if !errors.Is(err, ErrQuorumHeld) {
		t.Fatalf("quorum: %v, want ErrQuorumHeld", err)
	}
	if _, err := cl.Reassignments(ctx); !errors.Is(err, ErrQuorumDown) {
		t.Errorf("reassignments: %v, want them skipped", err)
	}
}

// Brokers that cannot be reached (a handshake refused, a connection that hangs) do not say that the
// quorum holds the request: it is not read for this cycle, nothing more, and the reassignments, which go
// the ordinary way, are not skipped.
func TestABrokerThatCannotBeReachedIsNoQuorumThatHolds(t *testing.T) {
	for _, hang := range []bool{false, true} {
		t.Run(map[bool]string{false: "refused", true: "hangs"}[hang], func(t *testing.T) {
			t.Parallel()
			fc, cl, g := gated(t)
			cl.quorumWait = 150 * time.Millisecond
			servesQuorum(fc)
			g.hang.Store(hang)
			g.closed.Store(true) // not one connection was ever open
			cl.known.set([]BrokerMeta{{ID: 0, Host: "127.0.0.1", Port: 1}, {ID: 1, Host: "127.0.0.1", Port: 2}, {ID: 2, Host: "127.0.0.1", Port: 3}})
			ctx := Cycle(context.Background())
			_, err := cl.Quorum(ctx)
			if err == nil {
				t.Fatal("the quorum was read")
			}
			if errors.Is(err, ErrQuorumHeld) || !errors.Is(err, ErrQuorumUnread) {
				t.Errorf("quorum: %v, want ErrQuorumUnread and not ErrQuorumHeld", err)
			}
			if _, err := cl.Reassignments(ctx); errors.Is(err, ErrQuorumDown) {
				t.Errorf("reassignments skipped: %v", err)
			}
		})
	}
}

// An error that the quorum itself answers, lasting, is no request held either: the reassignments are
// asked as before.
func TestAQuorumThatAnswersAnErrorDoesNotSkipTheReassignments(t *testing.T) {
	t.Parallel()
	fc, cl := fake(t)
	quorumKnown(fc)
	fc.ControlKey(int16(kmsg.DescribeQuorum), func(req kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		resp := req.ResponseKind().(*kmsg.DescribeQuorumResponse)
		resp.ErrorCode = kerr.UnknownServerError.Code
		return resp, nil, true
	})
	ctx := Cycle(context.Background())
	if _, err := cl.Metadata(ctx); err != nil {
		t.Fatal(err)
	}
	_, err := cl.Quorum(ctx)
	if err == nil || errors.Is(err, ErrQuorumHeld) {
		t.Fatalf("quorum: %v", err)
	}
	if _, err := cl.Reassignments(ctx); errors.Is(err, ErrQuorumDown) {
		t.Errorf("reassignments skipped: %v", err)
	}
}
