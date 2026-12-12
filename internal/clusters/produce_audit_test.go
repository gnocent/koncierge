package clusters

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"koncierge/internal/source"
	"koncierge/internal/store"
)

// spyWrites sees what is written to Kafka: it runs before on every write, and can refuse it.
type spyWrites struct {
	source.Source
	before func() error
	writes *atomic.Int32
}

func (s spyWrites) ProduceBatch(ctx context.Context, topic string, recs []source.Record) error {
	s.writes.Add(1)
	if err := s.before(); err != nil {
		return err
	}
	return s.Source.ProduceBatch(ctx, topic, recs)
}

func (s spyWrites) ProduceRecords(ctx context.Context, topic string, recs []source.Record) ([]source.Written, error) {
	s.writes.Add(1)
	if err := s.before(); err != nil {
		return nil, err
	}
	return s.Source.ProduceRecords(ctx, topic, recs)
}

func (s spyWrites) Produce(ctx context.Context, topic string, rec source.Record) (int32, int64, error) {
	s.writes.Add(1)
	if err := s.before(); err != nil {
		return 0, 0, err
	}
	return s.Source.Produce(ctx, topic, rec)
}

func (r *rig) produceEntries() []store.AuditEntry {
	r.t.Helper()
	entries, err := r.server.Store().AuditsOf(r.ctx, "demo/", 50, 0)
	if err != nil {
		r.t.Fatal(err)
	}
	var out []store.AuditEntry
	for _, e := range entries {
		if strings.HasSuffix(e.Action, "message.produce") {
			out = append(out, e)
		}
	}
	return out
}

// The entry of the journal is written before the writing, which it gives its number to, and is
// completed by the result: one entry, whose number every message carries in koncierge-produced.
func TestProduceJournalsTheIntentThenTheResultInOneEntry(t *testing.T) {
	r := produceRig(t)
	var seen []store.AuditEntry
	var writes atomic.Int32
	r.c.src = spyWrites{r.c.src, func() error { seen = r.produceEntries(); return nil }, &writes}
	body := batchOf(3)
	p := r.plan(body)
	a := r.afterOf(p)
	if status, out := r.execute(body, p.Fingerprint, ""); status != 200 {
		t.Fatalf("execute: %d %s", status, out)
	}
	if len(seen) != 1 || seen[0].Action != "action.started.message.produce" || !strings.Contains(string(seen[0].Details), `"state":"started"`) {
		t.Fatalf("what the journal held when Kafka was written: %+v", seen)
	}
	entries := r.produceEntries()
	if len(entries) != 1 || entries[0].Action != "action.message.produce" || entries[0].ID != seen[0].ID || !strings.Contains(string(entries[0].Details), `"state":"done"`) {
		t.Fatalf("after the writing: %+v", entries)
	}
	want := fmt.Sprintf("act-%d", entries[0].ID)
	for i, m := range a.Messages {
		var page pageOut
		r.get(fmt.Sprintf("/api/v1/clusters/demo/topics/orders/messages?partition=%d&value=%s&limit=50", m.Partition, url.QueryEscape(fmt.Sprintf(`"n":%d`, i))), &page)
		if len(page.Items) != 1 {
			t.Fatalf("message %d: %+v", i, page.Items)
		}
		h := page.Items[0].Headers
		if h[producedHeader] != want || h["trace-id"] != body.Messages[i].Headers["trace-id"] {
			t.Errorf("message %d headers: %v, want %s", i, h, want)
		}
		// Never the name of the person.
		for k, v := range h {
			if strings.Contains(k+v, "anonymous") || strings.Contains(entries[0].Actor, k+v) {
				t.Errorf("a header says who: %s=%s", k, v)
			}
		}
	}
}

// The first form of the action carries the header too.
func TestProduceOfOneMessageCarriesTheHeaderToo(t *testing.T) {
	r := produceRig(t)
	var got source.Record
	r.c.src = recordingProduce{r.c.src, &got}
	r.apply(actionBody{Kind: actProduce, Topic: "orders", Value: "x", Headers: map[string]string{"a": "1"}})
	entries := r.produceEntries()
	if len(entries) != 1 || len(got.Headers) != 2 || got.Headers[0].Key != "a" || got.Headers[1].Key != producedHeader || string(got.Headers[1].Value) != fmt.Sprintf("act-%d", entries[0].ID) {
		t.Errorf("headers %+v, entries %+v", got.Headers, entries)
	}
}

// A writing that fails leaves the entry, and the entry says it failed.
func TestProduceFailureCompletesTheEntry(t *testing.T) {
	r := produceRig(t)
	var writes atomic.Int32
	r.c.src = spyWrites{r.c.src, func() error { return errors.New("broker refused") }, &writes}
	body := batchOf(2)
	p := r.plan(body)
	status, out := r.execute(body, p.Fingerprint, "")
	if status != 502 || !strings.Contains(string(out), "broker refused") {
		t.Fatalf("execute: %d %s", status, out)
	}
	entries := r.produceEntries()
	if len(entries) != 1 || entries[0].Action != "action.failed.message.produce" || !strings.Contains(string(entries[0].Details), "broker refused") || !strings.Contains(string(entries[0].Details), `"state":"failed"`) {
		t.Errorf("entries: %+v", entries)
	}
}

// When the entry that must precede the writing cannot be written, nothing is written to Kafka.
func TestProduceWritesNothingWhenTheJournalCannotTakeTheIntent(t *testing.T) {
	r := produceRig(t)
	var writes atomic.Int32
	r.c.src = spyWrites{r.c.src, func() error { return nil }, &writes}
	body := batchOf(2)
	p := r.plan(body)
	if _, err := r.server.Store().Meta.Exec(`CREATE TRIGGER no_audit BEFORE INSERT ON audit BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	status, out := r.execute(body, p.Fingerprint, "")
	if status != 502 || !strings.Contains(string(out), "nothing was written") {
		t.Fatalf("execute: %d %s", status, out)
	}
	if writes.Load() != 0 {
		t.Errorf("Kafka was written %d times", writes.Load())
	}
}
