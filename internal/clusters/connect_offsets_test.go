package clusters

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	connectfake "koncierge/internal/connect/fake"
)

const ordersOffsets = "/connectors/orders-source/offsets"

func TestTheOffsetsOfASourceAreReadInTheBackgroundOnly(t *testing.T) {
	h := newPathCounter(connectfake.Demo())
	r := connectOn(t, h)
	r.c.ReadConnectNow(r.ctx)
	if n := h.count(ordersOffsets); n != 1 {
		t.Fatalf("the source was asked %d times", n)
	}
	for _, sink := range []string{"warehouse-sink", "audit-sink"} {
		if n := h.count("/connectors/" + sink + "/offsets"); n != 0 {
			t.Errorf("a sink has its positions in its group, Connect was asked %d times for %s", n, sink)
		}
	}
	var d connectorOut
	for _, path := range []string{"", "?settle=1"} {
		if r.get("/api/v1/clusters/demo/connect/main/orders-source"+path, &d) != 200 {
			t.Fatal("detail")
		}
		if d.Offsets == nil || d.Offsets.Kind != "source" || len(d.Offsets.Items) != 1 || d.Offsets.Items[0].Partition["table"] != "orders" || d.Offsets.At == 0 {
			t.Fatalf("offsets%s: %+v", path, d.Offsets)
		}
	}
	var sink connectorOut
	r.get("/api/v1/clusters/demo/connect/main/warehouse-sink", &sink)
	if sink.Offsets != nil {
		t.Errorf("a sink has no offsets of its own: %+v", sink.Offsets)
	}
	if n := h.count(ordersOffsets); n != 1 {
		t.Errorf("a route asked for the offsets: %d", n)
	}
	// Not again before topicsEvery, then again.
	r.clk.Advance(31 * time.Second)
	r.c.ReadConnectNow(r.ctx)
	if n := h.count(ordersOffsets); n != 1 {
		t.Errorf("after 31 s: %d", n)
	}
	r.clk.Advance(5 * time.Minute)
	r.c.ReadConnectNow(r.ctx)
	if n := h.count(ordersOffsets); n != 2 {
		t.Errorf("after 5 min: %d", n)
	}
}

func TestOffsetsThatCannotBeReadKeepTheLastOnesAndSayWhy(t *testing.T) {
	f := connectfake.Demo()
	var broken atomic.Bool
	r := connectOn(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if broken.Load() && strings.HasSuffix(req.URL.Path, "/offsets") {
			w.WriteHeader(500)
			return
		}
		f.ServeHTTP(w, req)
	}))
	r.c.ReadConnectNow(r.ctx)
	var first connectorOut
	r.get("/api/v1/clusters/demo/connect/main/orders-source", &first)
	broken.Store(true)
	r.clk.Advance(6 * time.Minute)
	r.c.ReadConnectNow(r.ctx)
	var d connectorOut
	r.get("/api/v1/clusters/demo/connect/main/orders-source", &d)
	o := d.Offsets
	if o == nil || len(o.Items) != 1 || o.At != first.Offsets.At || o.Error != "error" || o.ErrorStatus != 500 || o.ErrorAt <= o.At {
		t.Errorf("a failed reading: %+v (first %+v)", o, first.Offsets)
	}
}

func TestAConnectBeforeTheOffsetsHasNoneAndGatesTheGestures(t *testing.T) {
	for version, want := range map[string]versionGates{
		"3.4.1": {false, false, false}, "3.5.0": {true, true, false}, "3.9.1": {true, true, true}, "4.4.0": {true, true, true}, "": {true, true, true}, "x": {true, true, true},
	} {
		if got := gatesOf(version); got != want {
			t.Errorf("%q: %+v, want %+v", version, got, want)
		}
	}
	f := connectfake.Demo()
	f.SetVersion("3.4.1")
	h := newPathCounter(f)
	r := connectOn(t, h)
	r.c.ReadConnectNow(r.ctx)
	if n := h.count(ordersOffsets); n != 0 {
		t.Errorf("a Connect that is too old was asked %d times", n)
	}
	var d connectorOut
	r.get("/api/v1/clusters/demo/connect/main/orders-source", &d)
	if d.Offsets == nil || !d.Offsets.Unsupported {
		t.Errorf("offsets: %+v", d.Offsets)
	}
	if g := r.connectList("").Clusters[0].VersionGates; g.Stop || g.OffsetsRead {
		t.Errorf("gates: %+v", g)
	}
}

// The detail read with settle=1 sees a state that differs from the last reading and has the reading made again, and still does not
// ask Connect for the offsets of the sources: they are the background's.
func TestTheLiveDetailOfASourceDoesNotAskItsOffsets(t *testing.T) {
	f := connectfake.Demo()
	h := newPathCounter(f)
	r := connectOn(t, h)
	r.c.ReadConnectNow(r.ctx)
	if n := h.count(ordersOffsets); n != 1 {
		t.Fatalf("the background: %d", n)
	}
	f.FailTask("orders-source", 0, "boom")
	r.clk.Advance(6 * time.Minute) // the offsets are due, and the reading is forced by what differs
	var d connectorOut
	if r.get("/api/v1/clusters/demo/connect/main/orders-source?settle=1", &d) != 200 {
		t.Fatal("detail")
	}
	if n := h.count(ordersOffsets); n != 1 {
		t.Errorf("the live detail asked for the offsets: %d", n)
	}
	if d.Offsets == nil || len(d.Offsets.Items) != 1 {
		t.Errorf("the offsets of the background are kept: %+v", d.Offsets)
	}
	var again connectorOut
	r.get("/api/v1/clusters/demo/connect/main/orders-source", &again)
	if len(again.Tasks) == 0 || again.Tasks[0].State != "FAILED" {
		t.Errorf("the reading was made again: %+v", again.Tasks)
	}
}
