package clusters

import (
	"encoding/json"
	"fmt"
	"runtime"
	"strings"
	"testing"
)

// The messages that a producer writes up to the limit of the broker (message.max.bytes
// raised to 8 MiB on the eco bench) are read cut at maxShown, whatever the side, the
// format and the masking: the masking first, then the cut, and a page does not grow with
// the messages that it holds.

const bigSize = 6 << 20

// bigPage reads from an offset as a person and gives the page with the size of the body
// that the caller would download.
func (m *maskRig) bigPage(topic string, offset int64, query string) ([]messageOut, int) {
	m.t.Helper()
	page, size := m.bigPageOf(topic, offset, query)
	return page.Items, size
}

// bigPageOf is bigPage with the whole answer: where the page stops and where to go on.
func (m *maskRig) bigPageOf(topic string, offset int64, query string) (pageOut, int) {
	m.t.Helper()
	status, out := m.alice.do("GET", fmt.Sprintf("/api/v1/clusters/demo/topics/%s/messages?partition=0&offset=%d&limit=50%s", topic, offset, query), nil)
	if status != 200 {
		m.t.Fatalf("messages %s: %d %.200s", topic, status, out)
	}
	var page pageOut
	if err := json.Unmarshal([]byte(out), &page); err != nil {
		m.t.Fatal(err)
	}
	return page, len(out)
}

func TestAKeyAndAValueOfSeveralMegabytesAreShownCut(t *testing.T) {
	m := newMaskRig(t)
	bigKey := strings.Repeat("k", bigSize)
	bigText := strings.Repeat("é", bigSize/2)
	binary := make([]byte, bigSize)
	for i := range binary {
		binary[i] = byte(i*7) | 0x80
	}
	// hot-events has no rule: nothing is changed, only cut.
	k := m.produce("hot-events", bigKey, []byte("v"))
	txt := m.produce("hot-events", "t", []byte(bigText))
	bin := m.produce("hot-events", "b", binary)
	// The reading of a page stops at 8 MiB of Kafka bytes kept (stopped: bytes), so the
	// three messages of 6 MiB come one by one, and following next reaches all of them.
	var items []messageOut
	for offset, pages := k, 0; len(items) < 3; pages++ {
		if pages == 3 {
			t.Fatalf("%d messages after %d pages", len(items), pages)
		}
		page, body := m.bigPageOf("hot-events", offset, "")
		if len(page.Items) != 1 || (len(items) < 2 && page.Stopped != "bytes") {
			t.Fatalf("page %d: %d messages, stopped %q", pages, len(page.Items), page.Stopped)
		}
		// A page of 1 message weighs what 1 cut message weighs, whatever it was read at.
		if body > maxShown*7/2 { // a text of é is escaped by nothing, a JSON string of 64 KiB at worst 6 bytes a byte
			t.Errorf("page %d weighs %d bytes", pages, body)
		}
		items = append(items, page.Items...)
		offset = page.Next
	}
	if key := items[0].Key; !key.Truncated || key.Size != bigSize || len(key.Text) > maxShown || key.Format != "text" {
		t.Errorf("key: truncated %v, size %d, shown %d, %s", key.Truncated, key.Size, len(key.Text), key.Format)
	}
	if v := items[1].Value; items[1].Offset != txt || !v.Truncated || v.Size != len(bigText) || len(v.Text) > maxShown || v.Format != "text" {
		t.Errorf("text: truncated %v, size %d, shown %d, %s", v.Truncated, v.Size, len(v.Text), v.Format)
	}
	if v := items[2].Value; items[2].Offset != bin || !v.Truncated || v.Size != bigSize || v.Format != "binary" || len(v.Text) > 4096*5 {
		t.Errorf("binary: truncated %v, size %d, shown %d, %s", v.Truncated, v.Size, len(v.Text), v.Format)
	}
}

// The masking looks at the whole message, the cut comes after: what is hidden in the part
// that is not shown is hidden all the same, and the filters look at the masked text.
func TestMaskedBeforeTheCutOnSeveralMegabytes(t *testing.T) {
	m := newMaskRig(t)
	pad := strings.Repeat("x", bigSize)
	plain := m.produce("audit-log", "k", []byte(`{"pad":"`+pad+`","customer":{"email":"zorglub@example.com"}}`))
	avro := m.produce("orders", "k", m.encode("orders", `{"id":"`+pad+`","customer":{"email":"zorglub@example.com","name":"Dupont"}}`))
	for _, tc := range []struct {
		topic  string
		offset int64
	}{{"audit-log", plain}, {"orders", avro}} {
		items, body := m.bigPage(tc.topic, tc.offset, "")
		if len(items) != 1 {
			t.Fatalf("%s: %d messages", tc.topic, len(items))
		}
		v := items[0].Value
		if !v.Truncated || v.Size < bigSize || len(v.Text) > maxShown || strings.Contains(v.Text, "zorglub") || len(items[0].Masked) != 1 {
			t.Errorf("%s: truncated %v, size %d, shown %d, masked %+v", tc.topic, v.Truncated, v.Size, len(v.Text), items[0].Masked)
		}
		if strings.Contains(fmt.Sprint(body), "zorglub@") || body > 4*maxShown {
			t.Errorf("%s: the page weighs %d bytes", tc.topic, body)
		}
		// The filter sees the masked text for alice, the clear one for carol, beyond the cut.
		if n := len(m.page(m.alice, tc.topic, tc.offset, "&value=zorglub")); n != 0 {
			t.Errorf("%s, alice finds the clear e-mail: %d", tc.topic, n)
		}
		carol := m.page(m.carol, tc.topic, tc.offset, "&value=zorglub")
		if len(carol) != 1 || !carol[0].Value.Truncated || len(carol[0].Value.Text) > maxShown {
			t.Errorf("%s, carol: %+v", tc.topic, carol)
		}
	}
}

// A key under a rule is hidden whole, at any size, and the audit-log mask is not "cut and shown".
func TestAMaskedKeyOfSeveralMegabytesShowsNothingOfIt(t *testing.T) {
	m := newMaskRig(t)
	offset := m.produce("legacy-events", strings.Repeat("secret", bigSize/6), []byte(customerJSON))
	items, _ := m.bigPage("legacy-events", offset, "")
	if len(items) != 1 || items[0].Key.Text != "••••••" || strings.Contains(items[0].Key.Text, "secret") || items[0].Key.Size != bigSize {
		t.Errorf("key: %+v", items)
	}
}

// A message of the wire format whose bytes are corrupt, between others that are fine, is
// shown in hexadecimal with its reason; the ones around it are decoded, and the filter
// keeps reading past it, for a masked account as for an exempted one.
func TestACorruptAvroInTheMiddleOfARange(t *testing.T) {
	m := newMaskRig(t)
	good := func(id string) []byte {
		return m.encode("orders", `{"id":"`+id+`","customer":{"email":"`+id+`@example.com","name":"zorglub"}}`)
	}
	g1 := m.produce("orders", "g1", good("A1"))
	corrupt := append(append([]byte{}, good("A2")[:5]...), 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff)
	m.produce("orders", "c1", corrupt)
	m.produce("orders", "c2", good("A3")[:7])                                                    // cut after the header
	m.produce("orders", "c3", append(good("A4"), 'x', 'y'))                                      // a tail that no field accounts for
	huge := append(good("A5")[:5:5], 0xfe, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x01) // a length of 2^62
	m.produce("orders", "c4", huge)
	last := m.produce("orders", "g2", good("A6"))

	for _, p := range []*person{m.alice, m.carol} {
		items := m.page(p, "orders", g1, "")
		if len(items) != 6 {
			t.Fatalf("%d messages", len(items))
		}
		// Since the v30 (lot C1b) a value masked field by field no longer says the schema it was decoded with: the good ones are
		// decoded JSON for both accounts, and only the exempted one sees their schema.
		decoded := func(v shownValue) bool {
			return v.Format == "json" && v.Undecoded == "" && (v.Schema != nil) == (p == m.carol)
		}
		if !decoded(items[0].Value) || items[5].Offset != last || !decoded(items[5].Value) {
			t.Errorf("the good ones: %+v / %+v", items[0].Value, items[5].Value)
		}
		for _, it := range items[1:5] {
			if it.Value.Schema != nil || (p == m.carol && it.Value.Undecoded == "") {
				t.Errorf("offset %d: %+v", it.Offset, it.Value)
			}
		}
		// The filter finds the good messages on each side of the corrupt ones, and, for the
		// exempted account, the bytes it cannot decode (the one with a tail) as it always did.
		want := 2
		if p == m.carol {
			want = 3
		}
		if n := len(m.page(p, "orders", g1, "&value=zorglub")); n != want {
			t.Errorf("filter: %d messages, want %d", n, want)
		}
	}
	// A masked account never reads the bytes of what could not be decoded.
	for _, it := range m.page(m.alice, "orders", g1, "")[1:5] {
		if it.Value.Text != "••••••" || it.Value.Undecoded != "" {
			t.Errorf("alice, offset %d: %+v", it.Offset, it.Value)
		}
	}
}

// nested is a JSON text of depth levels of arrays, the deepest that Go reads (10,000): about 20 KB.
func nested(depth int) []byte {
	return []byte(strings.Repeat("[", depth) + strings.Repeat("]", depth))
}

// A JSON of 20 KB nested to 10,000 levels has an indented text of about 200 MB (each bracket on its own line, the
// indent growing with the depth): it is shown compact, as text, and said unindented (it is not cut: nothing of it
// is lost, and the screen must not say so), and what it costs to show is bounded. A shallow JSON is still
// indented, and one that stays under the bounds of the display is not cut.
func TestAJsonNestedToTheLimitIsShownCompactAndBounded(t *testing.T) {
	deep := nested(10_000)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	v := show(deep)
	runtime.ReadMemStats(&after)
	if v.Format != "text" || v.Truncated || !v.Unindented || v.Text != string(deep) || v.Size != len(deep) {
		t.Errorf("deep: %s, truncated %v, unindented %v, size %d, shown %d", v.Format, v.Truncated, v.Unindented, v.Size, len(v.Text))
	}
	if got := after.TotalAlloc - before.TotalAlloc; got > 8<<20 {
		t.Errorf("showing it allocated %d bytes", got)
	}
	// Reasonably nested, wide JSON is indented and cut once indented: the 64 KiB hold the text, whatever the indent adds.
	wide := []byte("[" + strings.Repeat(`{"a":[{"b":[{"c":[{"d":1}]}]}]},`, 2000) + "{}]")
	if v := show(wide); v.Format != "text" || !v.Truncated || v.Unindented || len(v.Text) > maxShown || v.Size != len(wide) {
		t.Errorf("wide: %s, truncated %v, unindented %v, shown %d", v.Format, v.Truncated, v.Unindented, len(v.Text))
	}
	if v := show([]byte(`{"a":{"b":{"c":[1,2,{"d":null}]}}}`)); v.Format != "json" || v.Truncated || v.Unindented || !strings.Contains(v.Text, "\n      ") {
		t.Errorf("shallow: %s, truncated %v, unindented %v", v.Format, v.Truncated, v.Unindented)
	}
}

// The same message read through a page weighs what a cut message weighs.
func TestAPageWithAJsonNestedToTheLimitStaysSmall(t *testing.T) {
	m := newMaskRig(t)
	at := m.produce("hot-events", "k", nested(10_000))
	items, body := m.bigPage("hot-events", at, "")
	if len(items) != 1 {
		t.Fatalf("%d messages", len(items))
	}
	if v := items[0].Value; v.Truncated || !v.Unindented || len(v.Text) > maxShown || body > 2*maxShown {
		t.Errorf("truncated %v, unindented %v, shown %d, the page weighs %d bytes", v.Truncated, v.Unindented, len(v.Text), body)
	}
}

// A decoded value or a masked one that nests deeper than 32 levels reaches the display as the decoder or
// the masking left it, compact: it says so, and says it is cut only when it is.
func TestADecodedValueNestedDeepIsSaidUnindentedAndNotCut(t *testing.T) {
	deep := string(nested(100))
	schema := &shownSchema{ID: 1, Type: "JSON"}
	for name, s := range map[string]seen{
		"decoded": {raw: []byte("x"), text: deep, schema: schema},
		"masked":  {raw: []byte("x"), hidden: true, hiddenText: deep, schema: schema},
	} {
		if v := s.show(); !v.Unindented || v.Truncated || v.Text != deep || v.Format != "json" {
			t.Errorf("%s: unindented %v, truncated %v, %s", name, v.Unindented, v.Truncated, v.Format)
		}
	}
	shallow := seen{raw: []byte("x"), text: "{\n  \"a\": [\n    1\n  ]\n}", schema: schema}
	if v := shallow.show(); v.Unindented || v.Truncated {
		t.Errorf("shallow: unindented %v, truncated %v", v.Unindented, v.Truncated)
	}
	// Too long as well: cut, and unindented.
	long := string(nested(maxShown))
	if v := (seen{raw: []byte("x"), text: long, schema: schema}).show(); !v.Unindented || !v.Truncated || len(v.Text) > maxShown {
		t.Errorf("long: unindented %v, truncated %v, shown %d", v.Unindented, v.Truncated, len(v.Text))
	}
}
