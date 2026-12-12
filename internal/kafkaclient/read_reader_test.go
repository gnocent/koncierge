package kafkaclient

import (
	"context"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"

	"koncierge/internal/config"
)

// manyPartitions is a client on a cluster whose topic m has n partitions of per messages each, the value
// of a message being "partition/offset".
func manyPartitions(t *testing.T, n, per int) *Client {
	t.Helper()
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(int32(n), "m"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	prod, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.RecordPartitioner(kgo.ManualPartitioner()))
	if err != nil {
		t.Fatal(err)
	}
	defer prod.Close()
	var recs []*kgo.Record
	for p := range n {
		for i := range per {
			recs = append(recs, &kgo.Record{Topic: "m", Partition: int32(p), Value: fmt.Appendf(nil, "%d/%d", p, i)})
		}
	}
	if err := prod.ProduceSync(context.Background(), recs...).FirstErr(); err != nil {
		t.Fatal(err)
	}
	cl, err := New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	return cl
}

// A Reader gives the messages of each partition it is asked for, from the offset asked, and only those,
// on the one connection that it opened: the connections do not grow with the partitions read.
func TestAReaderReadsPartitionsOnOneConnection(t *testing.T) {
	const parts, per = 12, 20
	cl := manyPartitions(t, parts, per)
	var dials atomic.Int32
	var dialLog sync.Mutex
	var dialed []string    // the address and the origin of each connection, said when the count is wrong
	var phase atomic.Value // what the test is doing, said with each connection and each disconnection
	phase.Store("start")
	note := func(what string) {
		dialLog.Lock()
		dialed = append(dialed, what+" during "+phase.Load().(string))
		dialLog.Unlock()
	}
	cl.readOpts = []kgo.Opt{kgo.WithHooks(&connLog{note: note}), kgo.Dialer(func(ctx context.Context, network, addr string) (net.Conn, error) {
		dials.Add(1)
		note("dial " + addr)
		c, err := (&net.Dialer{}).DialContext(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		return &closeLog{Conn: c, note: note}, nil
	})}

	rd := cl.NewReader()
	defer rd.Close()
	ctx := context.Background()
	read := func(p int32, from int64, stopAfter int) []string {
		phase.Store(fmt.Sprintf("scan of partition %d from %d", p, from))
		var got []string
		end := int64(per)
		if err := rd.ScanTo(ctx, "m", p, from, end, func(r *kgo.Record) bool {
			got = append(got, string(r.Value))
			return stopAfter == 0 || len(got) < stopAfter
		}); err != nil {
			t.Fatalf("partition %d: %v", p, err)
		}
		return got
	}
	for p := range int32(parts) {
		got := read(p, 5, 0)
		if len(got) != per-5 || got[0] != fmt.Sprintf("%d/5", p) || got[len(got)-1] != fmt.Sprintf("%d/%d", p, per-1) {
			t.Fatalf("partition %d: %v", p, got)
		}
	}
	// The same partition again, from where a round stopped, and one that fn left early.
	if got := read(3, 2, 4); len(got) != 4 || got[0] != "3/2" || got[3] != "3/5" {
		t.Errorf("stopped by the callback: %v", got)
	}
	if got := read(3, 6, 0); len(got) != per-6 || got[0] != "3/6" {
		t.Errorf("goes on: %v", got)
	}
	// An empty window is not read.
	if got := read(4, per, 0); len(got) != 0 {
		t.Errorf("past the end: %v", got)
	}
	phase.Store("the scans each on a client of its own")
	// The same twelve scans, each on a client of its own, dial for each of them.
	oneClient := dials.Load()
	for p := range int32(parts) {
		if err := cl.Scan(ctx, "m", p, 0, func(*kgo.Record) bool { return true }); err != nil {
			t.Fatal(err)
		}
	}
	if each := dials.Load() - oneClient; oneClient >= each {
		t.Errorf("the reader dialed %d times for 15 scans, as many partitions alone: %d", oneClient, each)
	}
	if oneClient > 4 {
		t.Errorf("the reader dialed %d times: the connection is not kept", oneClient)
		dialLog.Lock()
		for _, d := range dialed {
			t.Log(d)
		}
		dialLog.Unlock()
	}
}

// closeLog says why a connection closes: whether the client closed it (Close called) with a read
// in flight (a fetch cut), or the read failed first (the broker or the network closed it), and the error of the last read.
type closeLog struct {
	net.Conn
	note    func(string)
	reading atomic.Int32
	lastErr atomic.Value // the last error of a Read, as text
}

func (c *closeLog) Read(b []byte) (int, error) {
	c.reading.Add(1)
	defer c.reading.Add(-1)
	n, err := c.Conn.Read(b)
	if err != nil {
		c.lastErr.Store(err.Error())
	}
	return n, err
}

// SetReadDeadline notes a deadline already passed: the client cuts a read in flight, as it does for a fetch it cancels.
func (c *closeLog) SetReadDeadline(t time.Time) error {
	if !t.IsZero() && !t.After(time.Now()) {
		c.note("read deadline set in the past: the read in flight is cut")
	}
	return c.Conn.SetReadDeadline(t)
}

func (c *closeLog) Close() error {
	last, _ := c.lastErr.Load().(string)
	c.note(fmt.Sprintf("close called by the client with %d read in flight, last read error %q", c.reading.Load(), last))
	return c.Conn.Close()
}

// connLog says each connection and each disconnection of the brokers of a client, for the test that counts them.
type connLog struct{ note func(string) }

func (h *connLog) OnBrokerConnect(m kgo.BrokerMetadata, _ time.Duration, _ net.Conn, err error) {
	h.note(fmt.Sprintf("connect to node %d (err %v)", m.NodeID, err))
}

func (h *connLog) OnBrokerDisconnect(m kgo.BrokerMetadata, _ net.Conn) {
	h.note(fmt.Sprintf("disconnect from node %d", m.NodeID))
}
