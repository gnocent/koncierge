package kafkaclient

import (
	"context"
	"errors"
	"maps"
	"net"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/kversion"

	"koncierge/internal/config"
)

// A broker that answers ApiVersions at the address given is reached, whether or not the
// client was built on it.
func TestReachAnswersForARunningBroker(t *testing.T) {
	t.Parallel()
	fc, cl := featuresClient(t, kversion.V4_4_0())
	for _, addr := range fc.ListenAddrs() {
		if !cl.Reach(context.Background(), addr) {
			t.Errorf("%s runs and was not reached", addr)
		}
	}
}

// A port nobody listens on is not reached, and promptly.
func TestReachFailsOnAClosedPort(t *testing.T) {
	t.Parallel()
	_, cl := featuresClient(t, kversion.V4_4_0())
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	start := time.Now()
	if cl.Reach(context.Background(), addr) {
		t.Errorf("%s is closed and was reached", addr)
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("a refused connection took %s", d)
	}
}

// A server that takes the connection and says nothing (a proxy in front of a broker that does
// not listen) is not a running broker: only an answer to ApiVersions proves one. The probe ends
// on its delay.
func TestReachFailsOnATCPServerThatDoesNotSpeakKafka(t *testing.T) {
	t.Parallel()
	_, cl := featuresClient(t, kversion.V4_4_0())
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var (
		mu   sync.Mutex // held and done are shared with the goroutine that accepts
		held []net.Conn
		done bool
	)
	defer func() {
		mu.Lock()
		defer mu.Unlock()
		done = true
		for _, c := range held {
			c.Close()
		}
	}()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			if done {
				mu.Unlock()
				c.Close()
				return
			}
			held = append(held, c) // taken, never answered
			mu.Unlock()
		}
	}()
	start := time.Now()
	if cl.Reach(context.Background(), ln.Addr().String()) {
		t.Errorf("a server that does not speak Kafka was reached")
	}
	if d := time.Since(start); d > probeTimeout+2*time.Second {
		t.Errorf("the probe took %s, more than its delay %s", d, probeTimeout)
	}
}

// describeClusterAs answers DescribeCluster with the brokers of the table, whatever the cluster
// holds, and counts what it was asked.
func describeClusterAs(fc *kfake.Cluster, fenced ...int32) {
	fc.ControlKey(int16(kmsg.DescribeCluster), func(kreq kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		req := kreq.(*kmsg.DescribeClusterRequest)
		resp := req.ResponseKind().(*kmsg.DescribeClusterResponse)
		for id := int32(1); id <= 3; id++ {
			b := kmsg.NewDescribeClusterResponseBroker()
			b.NodeID, b.Host, b.Port = id, "host", 9092
			b.IsFenced = req.IncludeFencedBrokers && slices.Contains(fenced, id)
			resp.Brokers = append(resp.Brokers, b)
		}
		return resp, nil, true
	})
}

// On Kafka 4.x the answer is in version 2 and its IsFenced marks are read.
func TestFencedBrokersReadsIsFencedInVersion2(t *testing.T) {
	t.Parallel()
	fc, cl := featuresClient(t, kversion.V4_4_0())
	describeClusterAs(fc, 2)
	ids, known, err := cl.FencedBrokers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !known || !slices.Equal(ids, []int32{2}) {
		t.Errorf("fenced %v, known %v: want [2], known", ids, known)
	}
	fc2, cl2 := featuresClient(t, kversion.V4_4_0())
	describeClusterAs(fc2)
	if ids, known, err := cl2.FencedBrokers(context.Background()); err != nil || !known || len(ids) != 0 {
		t.Errorf("no broker fenced: %v %v %v", ids, known, err)
	}
}

// On Kafka 3.9 the answer is in version 1, without the field: franz-go lowers the request
// without a word, a broker is only absent from the list, and nothing is read from it.
func TestFencedBrokersIsUnknownInVersion1(t *testing.T) {
	t.Parallel()
	fc, cl := featuresClient(t, kversion.V3_9_0())
	var version atomic.Int32
	fc.ControlKey(int16(kmsg.DescribeCluster), func(kreq kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		version.Store(int32(kreq.GetVersion()))
		return nil, nil, false // the cluster answers
	})
	ids, known, err := cl.FencedBrokers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if known || len(ids) != 0 {
		t.Errorf("a version 1 answer said fenced %v, known %v", ids, known)
	}
	if v := version.Load(); v >= 2 {
		t.Errorf("the request was sent in version %d to a 3.9 broker", v)
	}
}

// A cluster that cannot be asked is an error, not an unknown.
func TestFencedBrokersFailsWithoutACluster(t *testing.T) {
	t.Parallel()
	fc, cl := featuresClient(t, kversion.V4_4_0())
	fc.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, _, err := cl.FencedBrokers(ctx); err == nil {
		t.Errorf("no error from a cluster that is gone")
	}
}

// brokersOf gives the brokers that the metadata of cl lists, by ID, with the address of each.
func brokersOf(t *testing.T, cl *Client) (md Metadata, addr map[int32]string) {
	t.Helper()
	md, err := cl.Metadata(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	addr = map[int32]string{}
	for _, b := range md.Brokers {
		addr[b.ID] = net.JoinHostPort(b.Host, strconv.Itoa(int(b.Port)))
	}
	return md, addr
}

// A probe that carries the identity of the broker it looks for reaches the broker that is that one, of that
// cluster: whoever else answers at the address (a broker that took the address of one removed, another
// cluster) is not reached, whatever it answers to ApiVersions.
func TestReachChecksWhoAnswers(t *testing.T) {
	t.Parallel()
	_, cl := featuresClient(t, kversion.V4_4_0())
	md, addr := brokersOf(t, cl)
	if md.ClusterID == "" || len(addr) != 3 {
		t.Fatalf("cluster %q, brokers %v", md.ClusterID, addr)
	}
	for id, a := range addr {
		right := WithIdentity(context.Background(), Identity{ClusterID: md.ClusterID, BrokerID: id})
		if !cl.Reach(right, a) {
			t.Errorf("broker %d at %s, of cluster %q, was not reached", id, a, md.ClusterID)
		}
		if other := WithIdentity(context.Background(), Identity{ClusterID: md.ClusterID, BrokerID: id + 10}); cl.Reach(other, a) {
			t.Errorf("another broker (%d) answers at %s and was taken for broker %d", id, a, id+10)
		}
		if other := WithIdentity(context.Background(), Identity{ClusterID: "another-cluster", BrokerID: id}); cl.Reach(other, a) {
			t.Errorf("the broker at %s is of another cluster and was reached", a)
		}
		if unknown := WithIdentity(context.Background(), Identity{BrokerID: id}); !cl.Reach(unknown, a) {
			t.Errorf("an unknown cluster is not checked: broker %d at %s", id, a)
		}
	}
}

// The registry says what DescribeCluster lists and marks fenced: in version 2 a broker that it does not list is
// not registered; in version 1 it says nothing.
func TestRegistryTellsTheListedAndTheFencedBrokers(t *testing.T) {
	t.Parallel()
	fc, cl := featuresClient(t, kversion.V4_4_0())
	describeClusterAs(fc, 2) // lists 1, 2 and 3; 2 is fenced
	r, err := cl.Registry(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !r.Known || !slices.Equal(r.Listed, []int32{1, 2, 3}) || !slices.Equal(r.Fenced, []int32{2}) {
		t.Errorf("registry %+v", r)
	}
	if !r.Alive(1) || r.Alive(2) || r.Alive(7) {
		t.Errorf("alive: 1 %v, 2 (fenced) %v, 7 (not listed) %v", r.Alive(1), r.Alive(2), r.Alive(7))
	}
	fc1, cl1 := featuresClient(t, kversion.V3_9_0())
	describeClusterAs(fc1)
	if r, err := cl1.Registry(context.Background()); err != nil || r.Known {
		t.Errorf("version 1: %+v, %v", r, err)
	}
}

// The first broker that is asked in a cycle (the lowest ID) is an isolated broker whose stale view lists the
// cluster whole: the others, asked what they list, do not count it. It is left out for the cycle, the metadata
// is read from another broker, and it is not told silent.
func TestAnIsolatedBrokerThatServesTheMetadataIsLeftOut(t *testing.T) {
	t.Parallel()
	fc, cl := featuresClient(t, kversion.V4_4_0())
	_, addr := brokersOf(t, cl)
	lowest := slices.Min(slices.Collect(maps.Keys(addr)))
	// The brokers say, in DescribeCluster, that the lowest of them is fenced (the metadata it serves is the
	// stale view of a broker cut from the controllers).
	var asked atomic.Int32
	fc.ControlKey(int16(kmsg.DescribeCluster), func(kreq kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		asked.Add(1)
		req := kreq.(*kmsg.DescribeClusterRequest)
		resp := req.ResponseKind().(*kmsg.DescribeClusterResponse)
		for id := range addr {
			b := kmsg.NewDescribeClusterResponseBroker()
			b.NodeID, b.Host, b.Port = id, "host", 9092
			b.IsFenced = id == lowest
			resp.Brokers = append(resp.Brokers, b)
		}
		return resp, nil, true
	})
	ctx := Cycle(context.Background())
	if _, err := cl.Metadata(ctx); err != nil { // the brokers are known, the lowest is asked first
		t.Fatal(err)
	}
	md, from, err := cl.metadata(ctx)
	if err != nil || from != lowest {
		t.Fatalf("the metadata is served by %d (%v), want the lowest %d", from, err, lowest)
	}
	got, err := cl.MetadataChecked(ctx)
	if err != nil || len(got.Brokers) != len(md.Brokers) {
		t.Fatalf("metadata %+v, %v", got, err)
	}
	if asked.Load() != 1 {
		t.Errorf("DescribeCluster asked %d times, want once", asked.Load())
	}
	if !muteOf(ctx).isSkipped(lowest) {
		t.Errorf("the lowest broker, said fenced by the others, is not left out")
	}
	if mute := Mute(ctx); len(mute) != 0 {
		t.Errorf("silent brokers %v: a broker left out is not silent", mute)
	}
	if _, from, err := cl.metadata(ctx); err != nil || from == lowest || from == noBroker {
		t.Errorf("the next request of the cycle goes to %d (%v): not to the broker left out", from, err)
	}
	if r, ok := CycleRegistry(ctx); !ok || !r.Known || !slices.Equal(r.Fenced, []int32{lowest}) {
		t.Errorf("the registry of the cycle: %+v, %v", r, ok)
	}
}

// A broker that the others count as registered is not left out, and a cluster of one broker is not asked.
func TestAHealthyBrokerIsNotLeftOut(t *testing.T) {
	t.Parallel()
	fc, cl := featuresClient(t, kversion.V4_4_0())
	_, addr := brokersOf(t, cl)
	lowest := slices.Min(slices.Collect(maps.Keys(addr)))
	var asked atomic.Int32
	fc.ControlKey(int16(kmsg.DescribeCluster), func(kreq kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		asked.Add(1)
		resp := kreq.ResponseKind().(*kmsg.DescribeClusterResponse)
		for id := range addr {
			b := kmsg.NewDescribeClusterResponseBroker()
			b.NodeID, b.Host, b.Port = id, "host", 9092
			resp.Brokers = append(resp.Brokers, b)
		}
		return resp, nil, true
	})
	ctx := Cycle(context.Background())
	if _, err := cl.Metadata(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := cl.MetadataChecked(ctx); err != nil {
		t.Fatal(err)
	}
	if muteOf(ctx).isSkipped(lowest) || asked.Load() != 1 {
		t.Errorf("left out %v, DescribeCluster asked %d times", muteOf(ctx).isSkipped(lowest), asked.Load())
	}
	// Outside a cycle nothing is asked more than the metadata.
	if _, err := cl.MetadataChecked(context.Background()); err != nil || asked.Load() != 1 {
		t.Errorf("outside a cycle: %v, DescribeCluster asked %d times", err, asked.Load())
	}
}

// A cluster of one broker has nobody to ask for a second opinion.
func TestAClusterOfOneBrokerIsNotAskedForASecondOpinion(t *testing.T) {
	t.Parallel()
	fc, err := kfake.NewCluster(kfake.NumBrokers(1))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	cl, err := New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	var asked atomic.Int32
	fc.ControlKey(int16(kmsg.DescribeCluster), func(kmsg.Request) (kmsg.Response, error, bool) {
		asked.Add(1)
		return nil, nil, false
	})
	ctx := Cycle(context.Background())
	for range 2 {
		if _, err := cl.MetadataChecked(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if asked.Load() != 0 {
		t.Errorf("DescribeCluster asked %d times for one broker", asked.Load())
	}
}

// A broker that comes back lists itself only once the controller has unfenced it: until then its view lists the
// others and not it, at no address that is its own. It is still the broker looked for (the cluster is the same);
// the one that lists another broker at its address is not.
func TestAReturningBrokerThatDoesNotListItselfYetIsStillItself(t *testing.T) {
	t.Parallel()
	fc, cl := featuresClient(t, kversion.V4_4_0())
	md, addr := brokersOf(t, cl)
	back := slices.Min(slices.Collect(maps.Keys(addr)))
	fc.ControlKey(int16(kmsg.Metadata), func(kreq kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		req := kreq.(*kmsg.MetadataRequest)
		if req.Topics == nil {
			return nil, nil, false
		}
		resp := req.ResponseKind().(*kmsg.MetadataResponse)
		resp.ClusterID = &md.ClusterID
		for _, b := range md.Brokers {
			if b.ID != back {
				nb := kmsg.NewMetadataResponseBroker()
				nb.NodeID, nb.Host, nb.Port = b.ID, b.Host, b.Port
				resp.Brokers = append(resp.Brokers, nb)
			}
		}
		return resp, nil, true
	})
	ctx := WithIdentity(context.Background(), Identity{ClusterID: md.ClusterID, BrokerID: back})
	if !cl.Reach(ctx, addr[back]) {
		t.Errorf("broker %d, that does not list itself yet, was not reached", back)
	}
}

// The cause of a broker that is not reached is typed: refused, timeout, tls.
func TestReachCauseKinds(t *testing.T) {
	t.Parallel()
	fc, cl := featuresClient(t, kversion.V4_4_0())
	if f := cl.ReachCause(context.Background(), fc.ListenAddrs()[0]); f != nil {
		t.Errorf("a running broker: %v", f)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := ln.Addr().String()
	ln.Close()
	if f := cl.ReachCause(context.Background(), closed); f == nil || f.Kind != ReachRefused || f.Detail == "" {
		t.Errorf("closed port: %v", f)
	}

	silent, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	var held []net.Conn
	var mu sync.Mutex
	defer func() {
		mu.Lock()
		defer mu.Unlock()
		for _, c := range held {
			c.Close()
		}
	}()
	go func() {
		for {
			c, err := silent.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			held = append(held, c)
			mu.Unlock()
		}
	}()
	if f := cl.ReachCause(context.Background(), silent.Addr().String()); f == nil || f.Kind != ReachTimeout {
		t.Errorf("a server that says nothing: %v", f)
	}

	// A plain server (here, one that answers text) met by a client that speaks TLS.
	plain, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer plain.Close()
	go func() {
		for {
			c, err := plain.Accept()
			if err != nil {
				return
			}
			c.Write([]byte("HTTP/1.1 400 Bad Request\r\n\r\n"))
			c.Close()
		}
	}()
	tlsCfg := cl.cfg
	tlsCfg.TLS.Enabled = true
	tc := &Client{cfg: tlsCfg}
	if f := tc.ReachCause(context.Background(), plain.Addr().String()); f == nil || f.Kind != ReachTLS {
		t.Errorf("tls against a plain server: %v", f)
	}
}

func TestReachFailureKindOfAMachineThatIsNotFound(t *testing.T) {
	t.Parallel()
	cases := []struct {
		err  error
		want string
	}{
		{&net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host", Name: "kafka-1.paris.example", IsNotFound: true}}, ReachUnreachable},
		{errors.New("dial tcp 10.0.0.4:9092: connect: no route to host"), ReachUnreachable},
		{errors.New("dial tcp 10.0.0.4:9092: connect: network is unreachable"), ReachUnreachable},
		{errors.New("dial tcp 127.0.0.1:9092: connect: connection refused"), ReachRefused},
	}
	for _, c := range cases {
		if got := reachFailure(c.err).Kind; got != c.want {
			t.Errorf("%v: kind %q, want %q", c.err, got, c.want)
		}
	}
}
