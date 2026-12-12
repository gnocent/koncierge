package clusters

import (
	"context"
	"net/http"
	"sync/atomic"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/registry"
	"koncierge/internal/registry/decode"
	"koncierge/internal/registry/fake"
	"koncierge/internal/source"
)

type countingTransport struct {
	inner http.RoundTripper
	n     atomic.Int64
}

func (c *countingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	c.n.Add(1)
	return c.inner.RoundTrip(r)
}

func keysRig(t *testing.T, keys ...string) (*maskRig, *handlers, keyRange, *countingTransport) {
	t.Helper()
	m := newMaskRig(t)
	rt := &countingTransport{inner: m.reg.Transport()}
	client, err := registry.New(config.SchemaRegistry{URLs: []string{fake.SimURL}}, rt)
	if err != nil {
		t.Fatal(err)
	}
	m.c.decoder = decode.New(client, nil)
	// Values in the wire format of a registry, which a decoder would ask the registry for.
	first := int64(-1)
	for _, k := range keys {
		at := m.produce("orders", k, []byte{0, 0, 0, 0, 1, 2, 3})
		if first < 0 {
			first = at
		}
	}
	return m, &handlers{s: m.server, reg: m.clusters}, keyRange{Partition: 0, Start: first, End: first + int64(len(keys))}, rt
}

// The keys of a window are counted, the values are never decoded (the registry is not asked), and nothing is kept.
func TestKeysReadCountsTheKeysAndNeverDecodes(t *testing.T) {
	m, h, r, rt := keysRig(t, "a", "a", "b", "a")
	kc := newKeyCount()
	if failed := h.readKeys(context.Background(), m.c, "orders", []keyRange{r}, kc); len(failed) != 0 {
		t.Fatalf("failed: %v", failed)
	}
	res := kc.Result(10)
	if res.Messages != 4 || len(res.Keys) != 2 || string(res.Keys[0].Key) != "a" || res.Keys[0].Messages != 3 || len(res.Cut) != 0 {
		t.Errorf("%+v", res)
	}
	if n := rt.n.Load(); n != 0 {
		t.Errorf("the registry was asked %d times", n)
	}
	// The control: the decoder does ask the registry for these bytes.
	m.c.see(context.Background(), []byte{0, 0, 0, 0, 1, 2, 3}, "orders-value")
	if rt.n.Load() == 0 {
		t.Error("the control does not reach the registry: the test proves nothing")
	}
}

// The budget of bytes stops the reading: the partition is cut, said, and counted for what was read (the validated mock-up, state h).
func TestKeysReadByteCeilingCutsThePartition(t *testing.T) {
	m, h, r, _ := keysRig(t, "a", "b", "c", "d")
	defer func(v int) { keysBytes = v }(keysBytes)
	keysBytes = 8 // a message weighs 8 bytes (a key of one and seven of value)
	kc := newKeyCount()
	h.readKeys(context.Background(), m.c, "orders", []keyRange{r}, kc)
	res := kc.Result(10)
	if len(res.Cut) != 1 || res.Cut[0] != 0 || res.Messages != 1 || len(res.Counted) != 1 {
		t.Errorf("%+v", res)
	}
}

// A partition that fails is named and left out; the others are counted.
func TestKeysReadFailedPartitionIsNamed(t *testing.T) {
	m, h, r, _ := keysRig(t, "a", "b")
	kc := newKeyCount()
	failed := h.readKeys(context.Background(), m.c, "orders", []keyRange{r, {Partition: 77, Start: 0, End: 5}}, kc)
	if failed[77] == nil || failed[0] != nil {
		t.Fatalf("failed: %v", failed)
	}
	res := kc.Result(10)
	if len(res.Unread) != 1 || res.Unread[0] != 77 || res.Messages != 2 {
		t.Errorf("%+v", res)
	}
}

// A source that has Readers is read through them, up to the end of the one listing: no listing and no new client per partition.
type scanTo struct {
	opened, closed atomic.Int64
	src            source.Source
	ends           chan int64
}

func (s *scanTo) ScanTo(ctx context.Context, topic string, p int32, from, end int64, fn func(source.Record) bool) error {
	s.ends <- end
	return s.src.Scan(ctx, topic, p, from, func(r source.Record) bool { return r.Offset < end && fn(r) })
}
func (s *scanTo) Close() { s.closed.Add(1) }

func TestKeysReadGoesThroughTheReadersOfTheSource(t *testing.T) {
	m, h, r, _ := keysRig(t, "a", "b", "a")
	rd := &scanTo{src: m.c.src, ends: make(chan int64, 16)}
	kc := newKeyCount()
	failed := h.readKeysWith(context.Background(), m.c, "orders", []keyRange{r}, kc, func() source.Reader { rd.opened.Add(1); return rd })
	if len(failed) != 0 {
		t.Fatalf("failed: %v", failed)
	}
	select {
	case end := <-rd.ends:
		if end != r.End {
			t.Errorf("end %d, listed %d", end, r.End)
		}
	default:
		t.Fatal("the Reader was not used")
	}
	if res := kc.Result(10); res.Messages != 3 || rd.opened.Load() != 1 || rd.closed.Load() != 1 {
		t.Errorf("%+v opened %d closed %d", res, rd.opened.Load(), rd.closed.Load())
	}
}
