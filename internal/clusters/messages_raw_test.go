package clusters

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"koncierge/internal/source"
)

// rawPage reads a page of the partition 0 as the person, with the query, and gives what it answered.
func (m *maskRig) rawPage(p *person, route, topic string, offset int64, query string) (int, string, []messageOut) {
	m.t.Helper()
	status, out := p.do("GET", fmt.Sprintf("/api/v1/clusters/demo/topics/%s/%s?partition=0&offset=%d%s", topic, route, offset, query), nil)
	var page struct {
		Items     []messageOut `json:"items"`
		RawMasked bool         `json:"raw_masked"`
	}
	if status == 200 {
		if err := json.Unmarshal([]byte(out), &page); err != nil {
			m.t.Fatal(err)
		}
	}
	if page.RawMasked != strings.Contains(out, `"raw_masked":true`) {
		m.t.Fatalf("raw_masked: %.200s", out)
	}
	return status, out, page.Items
}

func decode64(t *testing.T, r *rawBytes) []byte {
	t.Helper()
	if r == nil {
		t.Fatal("no raw bytes")
	}
	b, err := base64.StdEncoding.DecodeString(r.Base64)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The RAW view of each message goes with the page: the bytes of the key, of the value and of each
// header as Kafka gave them, in base64, cut where the display is cut; a message that has no value (a
// tombstone) has none. It is the same answer, so that the screen switches views without reading again.
func TestMessagesRawView(t *testing.T) {
	m := newMaskRig(t)
	binary := []byte{0, 1, 2, 0xff, 0xfe, 'a'}
	first := m.produce("hot-events", "k1", binary, source.Header{Key: "trace-id", Value: []byte{0xff, 0, 'a'}})
	m.produce("hot-events", "gone", nil)
	big := bytes.Repeat([]byte("b"), 1<<20)
	m.produce("hot-events", "big", big)

	status, body, items := m.rawPage(m.alice, "messages", "hot-events", first, "")
	if status != 200 || len(items) != 3 || strings.Contains(body, "raw_masked") {
		t.Fatalf("%d: %d messages: %.200s", status, len(items), body)
	}
	a := items[0].Raw
	if a == nil || string(decode64(t, a.Key)) != "k1" || !bytes.Equal(decode64(t, a.Value), binary) || a.Value.Size != len(binary) || a.Value.Truncated {
		t.Fatalf("the message: %+v", a)
	}
	if h := a.Headers["trace-id"]; !bytes.Equal(decode64(t, &h), []byte{0xff, 0, 'a'}) {
		t.Errorf("the header: %+v", a.Headers)
	}
	if g := items[1].Raw; g == nil || g.Value != nil || g.Key == nil {
		t.Errorf("the tombstone: %+v", g)
	}
	if b := items[2].Raw; b == nil || b.Value.Size != len(big) || !b.Value.Truncated || len(decode64(t, b.Value)) != maxShown {
		t.Errorf("the big value: %+v", b)
	}
	// What is already shown is left as it was.
	if items[0].Value.Format != "binary" || items[0].Value.Size != len(binary) {
		t.Errorf("the value shown: %+v", items[0].Value)
	}
}

// A masking rule that aims at the topic leaves the RAW view out of every message for who is not
// exempted (the bytes of an Avro message would show the field that the rule hides) and the page says
// why with a flag that does not change. The exempted have the bytes, which are the message as it was
// written; a topic with no rule has them for all.
func TestMessagesRawIsLeftOutWhileARuleAimsAtTheTopic(t *testing.T) {
	m := newMaskRig(t)
	encoded := m.encode("orders", customerJSON)
	at := m.produce("orders", "k", encoded)
	m.produce("orders", "k2", encoded)

	status, body, items := m.rawPage(m.alice, "messages", "orders", at, "")
	if status != 200 || len(items) != 2 || !strings.Contains(body, `"raw_masked":true`) || strings.Contains(body, `"base64"`) {
		t.Errorf("%d, %d messages: %.300s", status, len(items), body)
	}
	for _, it := range items {
		if it.Raw != nil || len(it.Masked) == 0 {
			t.Errorf("offset %d: raw %+v, masked %v", it.Offset, it.Raw, it.Masked)
		}
	}
	status, body, items = m.rawPage(m.carol, "messages", "orders", at, "")
	if status != 200 || len(items) != 2 || items[0].Raw == nil || !bytes.Equal(decode64(t, items[0].Raw.Value), encoded) || strings.Contains(body, "raw_masked") {
		t.Errorf("exempted: %d %.200s", status, body)
	}
	hot := m.produce("hot-events", "k", []byte("v"))
	if status, body, items := m.rawPage(m.alice, "messages", "hot-events", hot, ""); status != 200 || len(items) != 1 || items[0].Raw == nil || strings.Contains(body, "raw_masked") {
		t.Errorf("no rule: %d %.200s", status, body)
	}
}

// The export is the messages as the table and the JSON view show them: it carries no bytes, for
// anyone, so that what the 50 MiB hold does not double and no rule can be got round with it.
func TestExportCarriesNoRawView(t *testing.T) {
	m := newMaskRig(t)
	at := m.produce("orders", "k", m.encode("orders", customerJSON))
	hot := m.produce("hot-events", "k", []byte("v"))
	for _, c := range []struct {
		who    *person
		topic  string
		offset int64
	}{{m.alice, "orders", at}, {m.carol, "orders", at}, {m.alice, "hot-events", hot}} {
		status, body, items := m.rawPage(c.who, "messages/export", c.topic, c.offset, "")
		if status != 200 || len(items) == 0 || strings.Contains(body, `"base64"`) || strings.Contains(body, "raw_masked") {
			t.Errorf("%s: %d %.200s", c.topic, status, body)
		}
	}
}

// The live tail does the same: the messages carry no bytes and each count says why.
func TestMessagesRawIsLeftOutOfTheLiveTailWhileARuleAimsAtTheTopic(t *testing.T) {
	m := newMaskRig(t)
	encoded := m.encode("orders", customerJSON)
	for _, c := range []struct {
		who       *person
		query     string
		withBytes bool
	}{{m.alice, "", false}, {m.alice, "?key=k", false}, {m.carol, "", true}} {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		resp := m.tail(ctx, c.who, "orders/tail"+c.query)
		go func() {
			for ctx.Err() == nil {
				m.clk.Advance(100 * time.Millisecond)
				time.Sleep(5 * time.Millisecond)
			}
		}()
		var got []messageOut
		var told bool
		stats := 0
		readTail(t, resp, func(e tailEvent) bool {
			switch e.name {
			case "stats":
				stats++
				if stats == 1 {
					m.produce("orders", "k", encoded)
				}
				told = told || strings.Contains(e.data, `"raw_masked":true`)
				return stats == 4
			case "":
				var out messageOut
				if err := json.Unmarshal([]byte(e.data), &out); err != nil {
					t.Error(err)
				}
				got = append(got, out)
			}
			return false
		})
		cancel()
		if len(got) != 1 || (got[0].Raw != nil) != c.withBytes || told == c.withBytes {
			t.Errorf("%s: %d messages, raw %+v, flag told %v", c.query, len(got), got, told)
		}
		if c.withBytes && !bytes.Equal(decode64(t, got[0].Raw.Value), encoded) {
			t.Errorf("exempted: %+v", got[0].Raw)
		}
	}
}

// The live tail gives the bytes of a topic that no rule aims at, with a filter and without.
func TestMessagesRawOnTheLiveTail(t *testing.T) {
	m := newMaskRig(t)
	write := func() {
		m.produce("hot-events", "T1", []byte("one"))
		m.produce("hot-events", "T2", []byte("two"))
	}
	for _, query := range []string{"", "?key=t"} {
		got := m.tailedOn(m.alice, "hot-events", query, write)
		if len(got) != 2 {
			t.Fatalf("%s: %d messages", query, len(got))
		}
		for i, want := range []string{"one", "two"} {
			if got[i].Raw == nil || string(decode64(t, got[i].Raw.Value)) != want {
				t.Errorf("%s: message %d: %+v", query, i, got[i].Raw)
			}
		}
	}
}

// The bytes are not searched: a filter looks at the text a message is shown with, not at the
// bytes it is made of, and the RAW view that goes with the messages changes none of what a filter finds.
func TestMessagesRawBytesAreNotSearched(t *testing.T) {
	m := newMaskRig(t)
	value := []byte("plain words")
	at := m.produce("hot-events", "k", value)
	b64 := base64.StdEncoding.EncodeToString(value)
	for _, q := range []string{"&value=" + b64, "&field=base64", "&field=value"} {
		if _, body, items := m.rawPage(m.alice, "messages", "hot-events", at, q); len(items) != 0 {
			t.Errorf("%s: found %d messages in %.200s", q, len(items), body)
		}
	}
	if _, _, items := m.rawPage(m.alice, "messages", "hot-events", at, "&value=words"); len(items) != 1 {
		t.Errorf("%d messages", len(items))
	}
}
