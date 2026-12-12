package kafkaclient

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"

	"koncierge/internal/config"
)

// filled is a client on a cluster whose partition holds n messages. Its connection of the
// administration is open; the reads open their own.
func filled(t *testing.T, n int) *Client {
	t.Helper()
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, "s"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	prod, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.DefaultProduceTopic("s"))
	if err != nil {
		t.Fatal(err)
	}
	defer prod.Close()
	recs := make([]*kgo.Record, n)
	for i := range recs {
		recs[i] = &kgo.Record{Value: []byte("m")}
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

// refuses is a dialer that opens no new connection, as a broker whose handshake is refused.
func refuses(context.Context, string, string) (net.Conn, error) {
	return nil, errors.New("connection refused for the test")
}

// A scan whose connection is refused says so: it is no silence of a partition that is up to date.
func TestAScanThatCannotConnectSaysSo(t *testing.T) {
	cl := filled(t, 300)
	cl.readOpts = []kgo.Opt{kgo.Dialer(refuses)}
	read := 0
	err := cl.Scan(context.Background(), "s", 0, 0, func(*kgo.Record) bool { read++; return true })
	if errors.Is(err, ErrScanIdle) || !errors.Is(err, ErrUnreachable) || !strings.Contains(err.Error(), "refused for the test") || read != 0 {
		t.Errorf("%d read: %v", read, err)
	}
}

// The same for the one message at an offset.
func TestAScanOneThatCannotConnectSaysSo(t *testing.T) {
	cl := filled(t, 3)
	cl.readOpts = []kgo.Opt{kgo.Dialer(refuses)}
	ctx, cancel := context.WithTimeout(context.Background(), 3*scanIdle)
	defer cancel()
	if err := cl.ScanOne(ctx, "s", 0, 1); !errors.Is(err, ErrUnreachable) {
		t.Errorf("%v", err)
	}
}

// A tail that cannot connect ends on that, instead of waiting for messages for ten minutes.
func TestATailThatCannotConnectSaysSo(t *testing.T) {
	cl := filled(t, 3)
	cl.readOpts = []kgo.Opt{kgo.Dialer(refuses)}
	ctx, cancel := context.WithTimeout(context.Background(), 10*scanIdle)
	defer cancel()
	err := cl.Tail(ctx, "s", func(*kgo.Record) bool { return true })
	if !errors.Is(err, ErrUnreachable) {
		t.Errorf("%v", err)
	}
}

// A partition up to date still ends on its end, with connections that work.
func TestAScanThatConnectsStillEnds(t *testing.T) {
	cl := filled(t, 300)
	read := 0
	if err := cl.Scan(context.Background(), "s", 0, 0, func(*kgo.Record) bool { read++; return true }); err != nil || read != 300 {
		t.Errorf("%d read: %v", read, err)
	}
}

// A read of one message that gets no answer before the end of its time says so: it is no message
// read, and the line of the check does not say "ok".
func TestTheCheckDoesNotSayOkWithoutAMessage(t *testing.T) {
	fc, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, "s"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fc.Close)
	prod, err := kgo.NewClient(kgo.SeedBrokers(fc.ListenAddrs()...), kgo.DefaultProduceTopic("s"))
	if err != nil {
		t.Fatal(err)
	}
	if err := prod.ProduceSync(context.Background(), &kgo.Record{Value: []byte("m")}).FirstErr(); err != nil {
		t.Fatal(err)
	}
	prod.Close()
	cl, err := New(config.Cluster{ID: "fake", ClientID: "koncierge", Bootstrap: fc.ListenAddrs()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	// The fetches stay unanswered until the end of the test: the end offset is listed, the message is not read.
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	fc.ControlKey(int16(kmsg.Fetch), func(kmsg.Request) (kmsg.Response, error, bool) {
		fc.KeepControl()
		fc.SleepControl(func() { <-release })
		return nil, errors.New("muted"), true
	})
	readOneWait = 2 * time.Second
	t.Cleanup(func() { readOneWait = 10 * time.Second })
	msg, state, err := cl.readOne(context.Background(), Metadata{}, []string{"s"})
	if err != nil || state != CheckNone || !strings.Contains(msg, "no message read within 2 s") {
		t.Errorf("%q %q %v", msg, state, err)
	}
}
