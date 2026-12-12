package clusters

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/registry"
	"koncierge/internal/registry/decode"
	"koncierge/internal/registry/fake"
	"koncierge/internal/replay"
	"koncierge/internal/store"
)

// The review of the replay (step 9): what a replay must not do silently.

// blocker gives the detail of a blocker of a plan, and whether it has one.
func (p planIn) blocker(code string) (string, bool) {
	for _, n := range p.Blockers {
		if n.Code == code {
			return n.Detail, true
		}
	}
	return "", false
}

// A registry that a test can turn off, and the cluster of the simulator that uses it.
type flaky struct {
	reg  *fake.Registry
	down atomic.Bool
	srv  *httptest.Server
}

func newFlaky(t *testing.T) *flaky {
	t.Helper()
	f := &flaky{reg: fake.Demo()}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if f.down.Load() {
			http.Error(w, `{"error_code":50001,"message":"store not ready"}`, http.StatusServiceUnavailable)
			return
		}
		f.reg.ServeHTTP(w, req)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

// decoder builds a decoder of the registry, as a cluster would.
func (f *flaky) decoder(t *testing.T) *decode.Decoder {
	t.Helper()
	c, err := registry.New(config.SchemaRegistry{URLs: []string{f.srv.URL}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return decode.New(c, nil)
}

// encodedOrders writes n encoded orders on the partition 1 of orders, of the
// customers C0 and C1 in turn, and gives the offset of the first.
func (r *rig) encodedOrders(f *flaky, n int) int64 {
	r.t.Helper()
	enc, reg := encoder(r.t)
	var first int64
	for i := range n {
		value, err := enc.Encode(r.ctx, reg.ID("orders-value", 2), fmt.Appendf(nil, `{"id":"O%d","customer":"C%d","amount":%d,"currency":"EUR"}`, i, i%2, i))
		if err != nil {
			r.t.Fatal(err)
		}
		if off := r.produce("orders", 1, "k", value); i == 0 {
			first = off
		}
	}
	return first
}

const flakyCluster = "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    actions: {enabled: true}\n    schema_registry: {urls: ['%s']}\n"

// The words that only the decoded text holds: the name of a field is not in the bytes of Avro.
const customerOne = `"customer": "c1"`

// A filter on the decoded text of a message that the registry cannot give is not a
// filter that drops it: the preview says that it cannot count, and does not show a count.
func TestAFilterOnDecodedTextNeedsTheRegistryToCount(t *testing.T) {
	f := newFlaky(t)
	r := rigWith(t, fmt.Sprintf(flakyCluster, f.srv.URL))
	r.run(2)
	first := r.encodedOrders(f, 6)
	r.apply(actionBody{Kind: actTopicCopy, Source: "orders", Topic: "orders-again"})
	r.run(1)
	body := actionBody{Kind: actTopicReplay, Topic: "orders", Target: "orders-again", Only: []int32{1}, Start: strconv.FormatInt(first, 10), Value: customerOne}

	// The registry answers: three of the six.
	p := r.plan(body)
	if v := p.replayView(t); len(p.Blockers) != 0 || v.Messages != 3 {
		t.Fatalf("with the registry: %+v %+v", p.Blockers, v)
	}

	// An identifier the registry does not know is an answer, not a silence: the message is
	// searched in its bytes, and the preview is not blocked by it.
	unknown := r.produce("orders", 2, "k", []byte{0, 0, 0, 0x27, 0x0f, 2, 4, 6}) // schema 9999
	foreign := actionBody{Kind: actTopicReplay, Topic: "orders", Target: "orders-again", Only: []int32{2}, Start: strconv.FormatInt(unknown, 10), End: strconv.FormatInt(unknown+1, 10), Value: "customer"}
	if q := r.plan(foreign); func() bool { _, bad := q.blocker("replay_undecodable"); return bad }() {
		t.Errorf("an identifier that the registry does not know blocks the preview: %+v", q.Blockers)
	}

	// The registry does not answer, and the decoder has not kept the schema (another
	// process, a restart).
	f.down.Store(true)
	r.c.decoder = f.decoder(t)
	p = r.plan(body)
	detail, blocked := p.blocker("replay_undecodable")
	if !blocked {
		t.Fatalf("no blocker: %+v %+v", p.Blockers, p.replayView(t))
	}
	if !strings.Contains(detail, "cannot be had") {
		t.Errorf("the reason is not told: %q", detail)
	}
	if _, empty := p.blocker("replay_empty"); empty {
		t.Error("an empty range is not what the registry made it")
	}
	if status, _ := r.execute(body, p.Fingerprint, p.Confirm); status == 200 {
		t.Error("executed")
	}

	// What does not need the registry still counts: a filter on the key, a message that
	// is not in the wire format.
	plain := r.produce("orders", 2, "k", []byte(`{"customer":"C1","note":"plain"}`))
	for name, other := range map[string]actionBody{
		"key":   {Kind: actTopicReplay, Topic: "orders", Target: "orders-again", Only: []int32{1}, Start: strconv.FormatInt(first, 10), Key: "k"},
		"plain": {Kind: actTopicReplay, Topic: "orders", Target: "orders-again", Only: []int32{2}, Start: strconv.FormatInt(plain, 10), End: strconv.FormatInt(plain+1, 10), Value: "customer"},
	} {
		q := r.plan(other)
		if _, bad := q.blocker("replay_undecodable"); bad {
			t.Errorf("%s: blocked by the registry that it does not use", name)
		}
		if q.replayView(t).Messages == 0 {
			t.Errorf("%s: not counted: %+v", name, q.Blockers)
		}
	}
}

// The registry, answered at the preview, does not answer to the job: the lot fails, is
// tried again, and the job waits for an operator, with nothing dropped and the position
// where it was. Once the registry is back, the whole range goes through.
func TestAFilterOnDecodedTextFailsTheLotWhenTheRegistryDoesNotAnswer(t *testing.T) {
	f := newFlaky(t)
	r := rigWith(t, fmt.Sprintf(flakyCluster, f.srv.URL))
	r.run(2)
	first := r.encodedOrders(f, 6)
	r.apply(actionBody{Kind: actTopicCopy, Source: "orders", Topic: "orders-again"})
	r.run(1)
	body := actionBody{Kind: actTopicReplay, Topic: "orders", Target: "orders-again", Only: []int32{1}, Start: strconv.FormatInt(first, 10), Value: customerOne}
	id := r.startReplay(body)

	good := r.c.decoder
	f.down.Store(true)
	r.c.decoder = f.decoder(t)
	for i := range 3 {
		worked, err := r.c.replays.Step(r.ctx)
		if worked || err == nil || !strings.Contains(err.Error(), "cannot be had") {
			t.Fatalf("step %d: %v %v", i, worked, err)
		}
	}
	job := r.replayJob(id)
	if job.State != store.ReplayPaused || !strings.HasPrefix(job.Reason, replay.ReasonError) || job.DoneMessages != 0 {
		t.Fatalf("job: %+v", job)
	}
	items, _ := r.server.Store().ReplayItems(r.ctx, id, 10, 0)
	if len(items) != 1 || items[0].Next != first {
		t.Fatalf("the position moved: %+v (first %d)", items, first)
	}
	if n := len(r.log("orders-again", 1)); n != 0 {
		t.Errorf("%d messages on the target", n)
	}

	// The registry is back.
	f.down.Store(false)
	r.c.decoder = good
	if err := r.c.replays.Resume(r.ctx, "admin", id); err != nil {
		t.Fatal(err)
	}
	if job := r.drain(id); job.State != store.ReplayDone || job.DoneMessages != 3 {
		t.Fatalf("job: %+v", job)
	}
	got := r.log("orders-again", 1)
	if len(got) != 3 {
		t.Fatalf("%d messages on the target", len(got))
	}
}
