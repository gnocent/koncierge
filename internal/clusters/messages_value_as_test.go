package clusters

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"

	"koncierge/internal/source"
)

// The decoding of a value can be forced (JSON, text, base64, hexadecimal), as when the registry does not answer: the 5 bytes of the
// header of the registry are ignored by JSON and text, the filters on a field and the cells of the table see a value read as JSON,
// a value that is not JSON says so, and the reading is refused where a rule of the masking aims at the value.
func TestValueAs(t *testing.T) {
	m := newMaskRig(t)
	ctx := context.Background()
	wire := append([]byte{0, 0, 0, 0x27, 0x0f}, []byte(`{"order_id":"o-1","qty":3}`)...)
	var first int64 = -1
	for _, v := range [][]byte{wire, []byte(`{"order_id":"o-2"}`), []byte("not json at all"), nil} {
		_, off, err := m.sim.Produce(ctx, "hot-events", source.Record{Key: []byte("k"), Value: v})
		if err != nil {
			t.Fatal(err)
		}
		if first < 0 {
			first = off
		}
	}
	read := func(query string) []messageOut { return m.page(m.alice, "hot-events", first, query) }

	js := read("&value_as=json")
	if len(js) != 4 || js[0].Value.Format != "json" || !strings.Contains(js[0].Value.Text, `"order_id": "o-1"`) || strings.Contains(js[0].Value.Text, "\x00") || js[0].Value.AsFailed || js[0].Value.Size != len(wire) {
		t.Errorf("json, wire format: %+v", js[0].Value)
	}
	if js[0].Cells["qty"].Text != "3" || js[0].SchemaID == nil || *js[0].SchemaID != 0x270f {
		t.Errorf("json, cells %v, schema id %v", js[0].Cells, js[0].SchemaID)
	}
	if js[1].Value.Format != "json" || js[2].Value.Format != "text" || !js[2].Value.AsFailed || js[2].Value.Text != "not json at all" {
		t.Errorf("json: %+v %+v", js[1].Value, js[2].Value)
	}
	if !js[3].ValueNull || js[3].Value.Text != "" || js[3].Value.AsFailed {
		t.Errorf("json, null value: %+v", js[3])
	}
	// A filter on a field sees the value read as JSON.
	if got := read("&value_as=json&field=qty=3"); len(got) != 1 || got[0].Offset != first {
		t.Errorf("field filter: %+v", got)
	}
	if got := read("&field=qty=3"); len(got) != 0 {
		t.Errorf("field filter without the decoding: %+v", got)
	}
	// Text: the same bytes, no header.
	tx := read("&value_as=text")
	if tx[0].Value.Text != `{"order_id":"o-1","qty":3}` || tx[0].Value.Format != "text" {
		t.Errorf("text: %+v", tx[0].Value)
	}
	if got := read("&value_as=text&value=order_id%22:%22o-1"); len(got) != 1 {
		t.Errorf("text filter: %d", len(got))
	}
	// Base64 and hexadecimal give all the bytes, the header included.
	if b := read("&value_as=base64")[0].Value; b.Text != base64.StdEncoding.EncodeToString(wire) {
		t.Errorf("base64: %s", b.Text)
	}
	if h := read("&value_as=hex")[0].Value; h.Text != hex.EncodeToString(wire) {
		t.Errorf("hex: %s", h.Text)
	}
	// A decoding that does not exist is a 400.
	if status, _ := m.alice.do("GET", fmt.Sprintf("/api/v1/clusters/demo/topics/hot-events/messages?partition=0&offset=%d&value_as=ebcdic", first), nil); status != 400 {
		t.Errorf("a decoding that does not exist: %d", status)
	}
	// The audit says it.
	entries, _ := m.server.Store().AuditsOf(ctx, "demo/hot-events/0", 20, 0)
	said := false
	for _, e := range entries {
		said = said || strings.Contains(string(e.Details), `"value_as":"json"`)
	}
	if !said {
		t.Errorf("audit: %+v", entries)
	}
}

// Masking: where a rule aims at the value, forcing the decoding is refused to the masked caller, on a partition, on all of them, in
// an export and on the tail; the exempted caller has it.
func TestValueAsRefusedWhereTheValueIsMasked(t *testing.T) {
	m := newMaskRig(t)
	first := m.produce("audit-log", "k1", []byte(`{"id":"X1","customer":{"email":"zorglub@example.com"}}`))
	for _, route := range []string{
		fmt.Sprintf("/messages?partition=0&offset=%d&value_as=text", first),
		"/messages?from=0&value_as=text",
		fmt.Sprintf("/messages/export?partition=0&offset=%d&value_as=json", first),
		"/tail?value_as=hex",
	} {
		status, out := m.alice.do("GET", "/api/v1/clusters/demo/topics/audit-log"+route, nil)
		if status != 403 || !strings.Contains(out, "value_as_masked") || strings.Contains(out, "zorglub") {
			t.Errorf("alice, %s: %d %s", route, status, out)
		}
	}
	if got := m.page(m.carol, "audit-log", first, "&value_as=text"); len(got) != 1 || !strings.Contains(got[0].Value.Text, "zorglub@example.com") {
		t.Errorf("carol: %+v", got)
	}
}
