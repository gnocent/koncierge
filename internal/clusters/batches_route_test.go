package clusters

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/auth"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// batchSpy is the source of the cluster, counting the readings of the batches.
type batchSpy struct {
	source.Source
	calls atomic.Int32
	wait  chan struct{}
}

func (s *batchSpy) BatchesOf(ctx context.Context, topic string, from map[int32]int64) (map[int32]kafkaclient.BatchRead, error) {
	s.calls.Add(1)
	if s.wait != nil {
		<-s.wait
	}
	return s.Source.(source.BatchReader).BatchesOf(ctx, topic, from)
}

func batchCall(t *testing.T, r *rig, method, path string) (int, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(r.ctx, 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, method, r.http.URL+path, strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

const batchesPath = "/api/v1/clusters/demo/topics/clickstream/batches"

func TestBatchesGetAsksNothingOfTheCluster(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    messages: {readers: true}\n")
	r.run(2)
	spy := &batchSpy{Source: r.c.src}
	r.c.src = spy
	if code, b := batchCall(t, r, "GET", batchesPath); code != http.StatusOK || !strings.Contains(b, `"examined":false`) || spy.calls.Load() != 0 {
		t.Errorf("GET before any reading: %d %s", code, b)
	}
	code, body := batchCall(t, r, "POST", batchesPath)
	if code != http.StatusOK || spy.calls.Load() != 1 {
		t.Fatalf("POST: %d %s, %d readings", code, body, spy.calls.Load())
	}
	var post, get batchesOut
	_ = json.Unmarshal([]byte(body), &post)
	code, body = batchCall(t, r, "GET", batchesPath)
	_ = json.Unmarshal([]byte(body), &get)
	if code != http.StatusOK || spy.calls.Load() != 1 || get.At != post.At || len(get.Partitions) == 0 || len(get.Partitions) > 8 {
		t.Errorf("GET: %d, %d readings, %+v", code, spy.calls.Load(), get)
	}
	// the journal holds the reading
	entries, _ := r.server.Store().AuditsOf(r.ctx, "demo/clickstream", 20, 0)
	var n int
	for _, e := range entries {
		if e.Action == "messages.batches" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d entries messages.batches, want 1", n)
	}
}

func TestBatchesDoorsAndTwoPostsAtOnce(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    messages: {readers: true}\n")
	r.run(2)
	spy := &batchSpy{Source: r.c.src, wait: make(chan struct{})}
	r.c.src = spy
	codes := make(chan int, 2)
	for i := 0; i < 2; i++ {
		go func() { c, _ := batchCall(t, r, "POST", batchesPath); codes <- c }()
	}
	for spy.calls.Load() == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	close(spy.wait)
	if a, b := <-codes, <-codes; a != 200 || b != 200 || spy.calls.Load() != 1 {
		t.Errorf("two POST: %d %d, %d readings", a, b, spy.calls.Load())
	}
	r.server.SetMaskingClosed(true)
	if code, _ := batchCall(t, r, "POST", batchesPath); code != http.StatusServiceUnavailable {
		t.Errorf("POST with the masking closed: %d", code)
	}
	if code, _ := batchCall(t, r, "GET", batchesPath); code != http.StatusOK {
		t.Errorf("GET with the masking closed: %d", code)
	}
	r.server.SetMaskingClosed(false)
	// messages closed on the cluster
	off := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    messages: {enabled: false}\n")
	off.run(2)
	if code, _ := batchCall(t, off, "POST", batchesPath); code != http.StatusForbidden {
		t.Errorf("POST with the messages closed: %d", code)
	}
}

// Partitions refused or silent are said as such; the reader (no right on the messages) sees the numbers kept, and cannot read.
func TestBatchesPartialAndReaderGet(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    messages: {readers: true}\n")
	r.run(2)
	r.c.src = &batchFake{Source: r.c.src}
	code, body := batchCall(t, r, "POST", batchesPath)
	var out batchesOut
	_ = json.Unmarshal([]byte(body), &out)
	var denied, failed, good int
	for _, p := range out.Partitions {
		switch {
		case p.Denied:
			denied++
		case p.Failed:
			failed++
		case p.Batches == 3:
			good++
		}
	}
	if code != http.StatusOK || !out.Examined || len(out.Partitions) < 3 || denied != 1 || failed != 1 || good != len(out.Partitions)-2 {
		t.Fatalf("POST: %d %s", code, body)
	}
	if code, b := batchCall(t, r, "GET", batchesPath); code != http.StatusOK || !strings.Contains(b, `"failed":true`) || !strings.Contains(b, `"denied":true`) {
		t.Errorf("GET: %d %s", code, b)
	}
}

// batchFake answers the first partition refused, the second silent, the others with 3 batches.
type batchFake struct{ source.Source }

func (f *batchFake) BatchesOf(_ context.Context, _ string, from map[int32]int64) (map[int32]kafkaclient.BatchRead, error) {
	ids := make([]int32, 0, len(from))
	for id := range from {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	out := map[int32]kafkaclient.BatchRead{}
	for i, id := range ids {
		switch i {
		case 0:
			out[id] = kafkaclient.BatchRead{Denied: true}
		case 1:
			out[id] = kafkaclient.BatchRead{Failed: true}
		default:
			out[id] = kafkaclient.BatchRead{Batches: 3}
		}
	}
	return out, nil
}

// The GET is open to a reader who has no right on the messages (numbers kept only); the POST is not.
func TestBatchesGetOpenToTheReader(t *testing.T) {
	r := serveGovernance(t, "auth:\n  mode: local\nclusters:\n  - {id: a, sim: small}\n")
	r.addLocal("olga", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator})
	r.addLocal("rita", auth.RoleNone, map[string]auth.Role{"a": auth.RoleReader})
	op, reader := r.must("olga", localPassword), r.must("rita", localPassword)
	const path = "/api/v1/clusters/a/topics/orders/batches"
	var out batchesOut
	if code := reader.fetch("GET", path, nil, &out); code != http.StatusOK || out.Examined {
		t.Errorf("reader GET before any reading: %d %+v", code, out)
	}
	if code := reader.fetch("POST", path, map[string]any{}, nil); code != http.StatusForbidden {
		t.Errorf("reader POST: %d", code)
	}
	if code, raw := op.do("POST", path, map[string]any{}); code != http.StatusOK {
		t.Errorf("operator POST: %d %s", code, raw)
	}
	if code := reader.fetch("GET", path, nil, &out); code != http.StatusOK || !out.Examined {
		t.Errorf("reader GET after: %d %+v", code, out)
	}
	if out.By != "" {
		t.Errorf("the reader is told who examined: %q", out.By)
	}
	var seen batchesOut
	if code := op.fetch("GET", path, nil, &seen); code != http.StatusOK || seen.By != "olga" || seen.Spread.One+seen.Spread.Few+seen.Spread.Many+seen.Spread.Huge == 0 || seen.Median <= 0 {
		t.Errorf("the operator GET: %d by=%q median=%v spread=%+v", code, seen.By, seen.Median, seen.Spread)
	}
}

func TestBatchShape(t *testing.T) {
	var z kafkaclient.BatchSizes
	for _, r := range []int64{1, 1, 1, 1, 1, 3, 3, 10, 100, 250} {
		z.Add(r)
	}
	if med, sp := batchShape(z); med != 2 || sp != (batchSpread{One: 5, Few: 2, Many: 1, Huge: 2}) {
		t.Errorf("median %v spread %+v", med, sp)
	}
	var even kafkaclient.BatchSizes
	even.Add(2)
	even.Add(8)
	if med, _ := batchShape(even); med != 5 {
		t.Errorf("even count: %v", med)
	}
	var big kafkaclient.BatchSizes
	big.Add(1000)
	big.Add(3000)
	if med, sp := batchShape(big); med != 2000 || sp.Huge != 2 {
		t.Errorf("above 255: %v %+v", med, sp)
	}
	if med, sp := batchShape(kafkaclient.BatchSizes{}); med != 0 || sp != (batchSpread{}) {
		t.Errorf("none: %v %+v", med, sp)
	}
}

// gainFake answers every partition with uncompressed batches whose gain is known.
type gainFake struct{ source.Source }

func (f *gainFake) BatchesOf(_ context.Context, _ string, from map[int32]int64) (map[int32]kafkaclient.BatchRead, error) {
	out := map[int32]kafkaclient.BatchRead{}
	for id := range from {
		out[id] = kafkaclient.BatchRead{Gain: kafkaclient.BatchGain{Batches: 2, Sample: 1000, Lz4: 450, Zstd: 300}}
	}
	return out, nil
}

func TestBatchesGainIsSummedAndKept(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    messages: {readers: true}\n")
	r.run(2)
	if code, b := batchCall(t, r, "GET", batchesPath); code != http.StatusOK || strings.Contains(b, `"gain"`) {
		t.Errorf("no gain before a reading: %d %s", code, b)
	}
	r.c.src = &gainFake{Source: r.c.src}
	code, body := batchCall(t, r, "POST", batchesPath)
	var post, get batchesOut
	_ = json.Unmarshal([]byte(body), &post)
	n := int64(len(post.Partitions))
	if code != http.StatusOK || n == 0 || post.Gain == nil || *post.Gain != (batchGain{Batches: 2 * n, Sample: 1000 * n, Lz4: 450 * n, Zstd: 300 * n}) {
		t.Fatalf("POST: %d %s", code, body)
	}
	_, body = batchCall(t, r, "GET", batchesPath)
	_ = json.Unmarshal([]byte(body), &get)
	if get.Gain == nil || *get.Gain != *post.Gain {
		t.Errorf("GET keeps the gain: %s", body)
	}
}
