package clusters

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"koncierge/internal/source"
)

// A message says how its batch was written: the producer, the epoch of the leader, the compression and where its date comes from. The
// page, the export and the tail give it; a bare reading does not; a masked message has it all the same, it holds no content.
func TestMessageMeta(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    messages: {readers: true}\n")
	r.run(2)
	var p pageOut
	if status := r.get(ordersMessages+"&offset=0&limit=3", &p); status != 200 || len(p.Items) != 3 {
		t.Fatalf("page: %d, %d", status, len(p.Items))
	}
	want := p.Items[0].Meta
	if want == nil || want.Compression != "zstd" || want.ProducerID == nil || *want.ProducerID < 5000 || want.LeaderEpoch == nil || *want.LeaderEpoch != 2 || want.TimestampType != "create_time" {
		t.Fatalf("meta of the page: %+v", want)
	}
	// The export gives it, in the same fields.
	var e struct {
		Items []messageOut `json:"items"`
	}
	if status := r.get(ordersExport+"&offset=0", &e); status != 200 || len(e.Items) == 0 || e.Items[0].Meta == nil || *e.Items[0].Meta.ProducerID != *want.ProducerID || e.Items[0].Meta.Compression != "zstd" {
		t.Errorf("export: %d %+v", status, e.Items)
	}
	// The tail gives it.
	ctx, cancel := context.WithCancel(r.ctx)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, r.http.URL+"/api/v1/clusters/demo/topics/clickstream/tail", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	r.advanceWhile(ctx, 100*time.Millisecond)
	seen := 0
	readTail(t, resp, func(ev tailEvent) bool {
		if ev.name != "" {
			return false
		}
		var m messageOut
		if err := json.Unmarshal([]byte(ev.data), &m); err != nil {
			t.Fatal(err)
		}
		if m.Meta == nil || m.Meta.Compression != "snappy" {
			t.Errorf("the tail gives no meta: %s", ev.data)
		}
		seen++
		return seen == 3
	})
	if seen != 3 {
		t.Errorf("%d messages on the tail", seen)
	}
	// A bare reading gives none of it.
	var raw map[string]json.RawMessage
	r.get(ordersMessages+"&around=3&before=1&after=1&bare=true", &raw)
	var items []map[string]json.RawMessage
	_ = json.Unmarshal(raw["items"], &items)
	if len(items) == 0 {
		t.Fatalf("bare: %s", raw["items"])
	}
	for _, it := range items {
		if _, has := it["meta"]; has {
			t.Errorf("a bare message carries its meta: %v", it)
		}
	}
}

// Masking: a message whose key a rule hides has its meta all the same, for the masked account as for the exempted one.
func TestMessageMetaOnAMaskedMessage(t *testing.T) {
	m := newMaskRig(t)
	a := m.one(m.alice, "legacy-events", 0)
	if len(a.Masked) == 0 || a.Value.Reason != "undecodable" || a.Meta == nil || a.Meta.Compression != "none" || a.Meta.ProducerID == nil {
		t.Errorf("alice: %+v", a)
	}
	if c := m.one(m.carol, "legacy-events", 0); c.Meta == nil || *c.Meta.ProducerID != *a.Meta.ProducerID {
		t.Errorf("carol: %+v", c.Meta)
	}
}

// A negative producer identifier is no producer (a producer that is not idempotent): the message has neither identifier nor epoch, and the
// other facts of its batch stay. Zero is an identifier like another.
func TestMessageMetaWithoutProducer(t *testing.T) {
	none := metaOf(source.RecordMeta{Known: true, ProducerID: -1, ProducerEpoch: -1, LeaderEpoch: 4, Compression: 1})
	if none == nil || none.ProducerID != nil || none.ProducerEpoch != nil || none.Compression != "gzip" || none.LeaderEpoch == nil || *none.LeaderEpoch != 4 {
		t.Errorf("no producer: %+v", none)
	}
	if raw, _ := json.Marshal(none); jsonHas(raw, "producer_id") || jsonHas(raw, "producer_epoch") {
		t.Errorf("no producer, and one is told: %s", raw)
	}
	first := metaOf(source.RecordMeta{Known: true, ProducerID: 0, ProducerEpoch: 0, LeaderEpoch: -1})
	if first == nil || first.ProducerID == nil || *first.ProducerID != 0 || first.ProducerEpoch == nil || *first.ProducerEpoch != 0 {
		t.Errorf("the producer 0: %+v", first)
	}
}
