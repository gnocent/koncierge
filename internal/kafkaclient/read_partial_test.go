package kafkaclient

import (
	"context"
	"errors"
	"net"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"

	"koncierge/internal/config"
)

// threeBrokers is a client on a cluster of three brokers with a topic "q" of nine partitions, none
// holding a message, led by all three brokers (kfake chooses the leaders at random: the cluster is
// made again until it does). leaders[p] is the address of the broker that leads partition p.
func threeBrokers(t *testing.T) (cl *Client, leaders []string) {
	t.Helper()
	for try := 0; try < 50; try++ {
		fc, err := kfake.NewCluster(kfake.NumBrokers(3), kfake.SeedTopics(9, "q"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(fc.Close)
		cl, err = New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(cl.Close)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		meta, err := cl.adm.Metadata(ctx, "q")
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		addr := map[int32]string{}
		for _, b := range meta.Brokers {
			addr[b.NodeID] = net.JoinHostPort(b.Host, itoa(int(b.Port)))
		}
		leaders = make([]string, 9)
		seen := map[string]bool{}
		for p, d := range meta.Topics["q"].Partitions {
			leaders[p] = addr[d.Leader]
			seen[leaders[p]] = true
		}
		if len(seen) == 3 {
			return cl, leaders
		}
	}
	t.Fatal("no cluster whose three brokers lead a partition")
	return nil, nil
}

// other is a partition that the broker at addr does not lead.
func other(leaders []string, addr string) int32 {
	for p, l := range leaders {
		if l != addr {
			return int32(p)
		}
	}
	return -1
}

func itoa(n int) string {
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

// lame is a dialer that refuses the brokers in down and takes its time, from the second dial of an address on, for those in slow.
func lame(down []string, slow map[string]time.Duration) func(context.Context, string, string) (net.Conn, error) {
	var mu sync.Mutex
	dials := map[string]int{}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		mu.Lock()
		dials[addr]++
		n := dials[addr]
		mu.Unlock()
		for _, d := range down {
			if d == addr {
				return nil, &net.OpError{Op: "dial", Net: network, Err: syscall.ECONNREFUSED}
			}
		}
		if wait := slow[addr]; wait > 0 && n > 1 { // the connection of the seed is quick, that of the leader is not
			select {
			case <-time.After(wait):
			case <-ctx.Done():
			}
		}
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}
}

// A live tail on a quiet topic goes on when one broker of three is down: two of them serve.
func TestATailGoesOnWhenOneBrokerIsDown(t *testing.T) {
	cl, leaders := threeBrokers(t)
	cl.readOpts = []kgo.Opt{kgo.Dialer(lame([]string{leaders[0]}, nil))}
	ctx, cancel := context.WithTimeout(context.Background(), 4*scanIdle)
	defer cancel()
	err := cl.Tail(ctx, "q", func(*kgo.Record) bool { return true })
	if errors.Is(err, ErrUnreachable) || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a tail cut while two brokers serve: %v", err)
	}
}

// A read of one partition whose leader is down says so, though the other brokers serve.
func TestAScanOfADownLeaderSaysSo(t *testing.T) {
	cl, leaders := threeBrokers(t)
	cl.readOpts = []kgo.Opt{kgo.Dialer(lame([]string{leaders[0]}, nil))}
	ctx, cancel := context.WithTimeout(context.Background(), 8*scanIdle)
	defer cancel()
	err := cl.ScanCommittedTo(ctx, "q", 0, 0, 5, func(*kgo.Record) bool { return true })
	if !errors.Is(err, ErrUnreachable) {
		t.Errorf("%v", err)
	}
}

// A read of a partition whose leader is up is not cut for a broker that it does not need: the
// others are down, its leader is slow to answer its first fetch.
func TestAScanOfALiveLeaderIgnoresTheOtherBrokers(t *testing.T) {
	cl, leaders := threeBrokers(t)
	// Seeds: the first is refused, the second is the leader, which is slow to connect.
	down := leaders[0]
	p := other(leaders, down)
	cl.cfg.Bootstrap = []string{down, leaders[p]}
	cl.readOpts = []kgo.Opt{kgo.Dialer(lame([]string{down}, map[string]time.Duration{leaders[p]: 2 * scanIdle}))}
	ctx, cancel := context.WithTimeout(context.Background(), 8*scanIdle)
	defer cancel()
	err := cl.ScanCommittedTo(ctx, "q", p, 0, 5, func(*kgo.Record) bool { return true })
	if errors.Is(err, ErrUnreachable) {
		t.Errorf("a scan cut for a seed that is down: %v", err)
	}
}

// A scan whose leader is still being dialed when the silence comes (a firewall that drops the packets:
// the dial neither fails nor ends) says that the connection is not made, and to which broker, not a
// silence of the partition; it is still an ErrScanIdle for whoever does not tell them apart.
func TestAScanOfALeaderStillBeingDialedSaysSo(t *testing.T) {
	cl, leaders := threeBrokers(t)
	p := other(leaders, leaders[0])
	cl.cfg.Bootstrap = []string{leaders[p]}
	cl.readOpts = []kgo.Opt{kgo.Dialer(lame(nil, map[string]time.Duration{leaders[p]: 30 * scanIdle}))}
	ctx, cancel := context.WithTimeout(context.Background(), 8*scanIdle)
	defer cancel()
	err := cl.ScanCommittedTo(ctx, "q", p, 0, 5, func(*kgo.Record) bool { return true })
	if !errors.Is(err, ErrConnecting) || !errors.Is(err, ErrScanIdle) || errors.Is(err, ErrUnreachable) {
		t.Fatalf("a dial that goes on: %v", err)
	}
	node, ok := ConnectingBroker(err)
	meta, merr := cl.adm.Metadata(context.Background(), "q")
	if merr != nil || !ok || meta.Topics["q"].Partitions[p].Leader != node {
		t.Errorf("the broker said: %d %v, the leader of the partition: %+v (%v)", node, ok, meta.Topics["q"].Partitions[p], merr)
	}
}

// A silence on a connection that is made is the silence of the partition, not a connection that is
// missing: the end offset is asked past the last record, which never comes.
func TestAScanOnALiveConnectionStaysASilence(t *testing.T) {
	cl, leaders := threeBrokers(t)
	p := other(leaders, leaders[0])
	ctx, cancel := context.WithTimeout(context.Background(), 8*scanIdle)
	defer cancel()
	err := cl.ScanCommittedTo(ctx, "q", p, 0, 5, func(*kgo.Record) bool { return true })
	if !errors.Is(err, ErrScanIdle) || errors.Is(err, ErrConnecting) {
		t.Errorf("a silence on a live connection: %v", err)
	}
}
