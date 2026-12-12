package clusters

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// cutScan gives n messages of a partition, then fails as a scan does whose connection is lost.
type cutScan struct {
	source.Source
	n   int
	err error
}

func (s cutScan) Scan(_ context.Context, _ string, _ int32, from int64, fn func(source.Record) bool) error {
	for i := 0; i < s.n; i++ {
		if !fn(source.Record{Offset: from + int64(i), Value: []byte("m")}) {
			return nil
		}
	}
	return s.err
}

// A connection that cannot be made is said, not taken for a partition with nothing to read.
func TestMessagesThatCannotConnectAre502(t *testing.T) {
	r := newRig(t)
	r.run(2)
	lost := fmt.Errorf("%w: remote error: tls: expired certificate", kafkaclient.ErrUnreachable)
	r.c.src = cutScan{r.c.src, 0, lost}
	var out struct {
		Items   []messageOut `json:"items"`
		Stopped string       `json:"stopped"`
	}
	status := r.get("/api/v1/clusters/demo/topics/orders/messages?partition=2", &out)
	if status != 502 {
		t.Fatalf("%d %+v", status, out)
	}
	_, body := r.rawGet("/api/v1/clusters/demo/topics/orders/messages?partition=2")
	if resp := string(body); !strings.Contains(resp, "cluster_unreachable") || !strings.Contains(resp, "expired certificate") {
		t.Errorf("body: %s", body)
	}

	// A read that gave messages before it lost its connection gives them, and says it can go on.
	r.c.src = cutScan{r.c.src.(cutScan).Source, 3, lost}
	if status := r.get("/api/v1/clusters/demo/topics/orders/messages?partition=2", &out); status != 200 || len(out.Items) != 3 || out.Stopped != "disconnected" {
		t.Errorf("after 3 messages: %d %d %q", status, len(out.Items), out.Stopped)
	}
}

// A connection lost in the middle of a reading is not the silence of a topic: the first says
// "disconnected", the second stays "idle", and both give what they read.
func TestALostConnectionIsNotTheSilenceOfATopic(t *testing.T) {
	r := newRig(t)
	r.run(2)
	real := r.c.src
	var out struct {
		Items   []messageOut `json:"items"`
		Next    int64        `json:"next"`
		Stopped string       `json:"stopped"`
	}
	for name, tc := range map[string]struct {
		err  error
		want string
	}{
		"connection lost": {fmt.Errorf("%w: connection reset", kafkaclient.ErrUnreachable), "disconnected"},
		"silence":         {kafkaclient.ErrScanIdle, "idle"},
	} {
		r.c.src = cutScan{real, 3, tc.err}
		if status := r.get("/api/v1/clusters/demo/topics/orders/messages?partition=2", &out); status != 200 || len(out.Items) != 3 || out.Stopped != tc.want {
			t.Errorf("%s: %d %d messages, stopped %q, want %q", name, status, len(out.Items), out.Stopped, tc.want)
		}
	}
}

// A reading whose connection is not made yet when it hands back (a dial that goes on) is not a
// silence and not a refusal: the page is a 200, empty, that says "connecting" and to which broker, and
// that goes on from where it began; a refusal is still a 502. The export is not given.
func TestAReadingThatIsNotConnectedYetSaysSo(t *testing.T) {
	r := newRig(t)
	r.run(2)
	real := r.c.src
	r.c.src = cutScan{real, 0, kafkaclient.NotConnected(3)}
	var out struct {
		Items   []messageOut `json:"items"`
		From    int64        `json:"from"`
		Next    int64        `json:"next"`
		Stopped string       `json:"stopped"`
		Broker  *int32       `json:"broker"`
	}
	const page = "/api/v1/clusters/demo/topics/orders/messages?partition=2&offset=100"
	if status := r.get(page, &out); status != 200 || len(out.Items) != 0 || out.Stopped != "connecting" || out.Next != 100 || out.Broker == nil || *out.Broker != 3 {
		t.Errorf("a dial that goes on: %d %+v", status, out)
	}
	if status, body := r.rawGet(ordersExport); status != 502 || !strings.Contains(string(body), "cluster_unreachable") || !strings.Contains(string(body), "broker 3") {
		t.Errorf("export: %d %s", status, body)
	}
	// A silence, or a connection lost, tells no broker.
	r.c.src = cutScan{real, 0, kafkaclient.ErrScanIdle}
	out.Broker = nil
	if status := r.get(page, &out); status != 200 || out.Stopped != "idle" || out.Broker != nil {
		t.Errorf("a silence: %d %+v", status, out)
	}
}
