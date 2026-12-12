package decode_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/registry"
	"koncierge/internal/registry/decode"
	"koncierge/internal/registry/fake"
)

// served serves a registry over HTTP, counting what it is asked, and gives the
// decoder that reads with it. now is the clock of the decoder (nil: the real one).
func served(t *testing.T, reg *fake.Registry, now func() time.Time) (*decode.Decoder, *calls) {
	t.Helper()
	n := &calls{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.add(r.URL.Path)
		reg.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	c, err := registry.New(config.SchemaRegistry{URLs: []string{srv.URL}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return decode.New(c, now), n
}

// calls counts the requests that a registry took, by path.
type calls struct {
	mu    sync.Mutex
	paths []string
}

func (c *calls) add(p string) {
	c.mu.Lock()
	c.paths = append(c.paths, p)
	c.mu.Unlock()
}

func (c *calls) count(prefix string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, p := range c.paths {
		if strings.HasPrefix(p, prefix) {
			n++
		}
	}
	return n
}

// shop is a registry with an Avro record that refers to another, and Protobuf
// with several messages, nested ones among them.
func shop() (*fake.Registry, map[string]int) {
	r := fake.Demo()
	ids := map[string]int{}
	_, addr := r.Add("shop-address", fake.Avro, `{"type":"record","name":"Address","namespace":"shop","fields":[{"name":"city","type":"string"},{"name":"zip","type":["null","string"],"default":null}]}`)
	person := `{"type":"record","name":"Person","namespace":"shop","fields":[` +
		`{"name":"name","type":"string"},` +
		`{"name":"home","type":"shop.Address"},` +
		`{"name":"age","type":["null","int"],"default":null},` +
		`{"name":"nick","type":["null","string"],"default":null},` +
		`{"name":"tags","type":{"type":"array","items":"string"}},` +
		`{"name":"scores","type":{"type":"map","values":"long"}},` +
		`{"name":"kind","type":{"type":"enum","name":"Kind","symbols":["A","B"]}},` +
		`{"name":"blob","type":"bytes"},` +
		`{"name":"ratio","type":"double"}]}`
	ids["person"], _ = r.Add("person-value", fake.Avro, person, fake.Ref{Name: "shop.Address", Subject: "shop-address", Version: addr})
	_, money := r.Add("common-money", fake.Protobuf, `syntax = "proto3";
package common;

message Money {
  string currency = 1;
  int64 units = 2;
}
`)
	ids["multi"], _ = r.Add("multi-value", fake.Protobuf, `syntax = "proto3";
package shop;

import "common/money.proto";
import "google/protobuf/timestamp.proto";

message First {
  string a = 1;
}

message Second {
  message Nested {
    common.Money price = 1;
    repeated string tags = 2;
    map<string, int32> counts = 3;
  }
  string title = 1;
  Nested inner = 2;
  google.protobuf.Timestamp at = 3;
}
`, fake.Ref{Name: "common/money.proto", Subject: "common-money", Version: money})
	return r, ids
}

// must gives the value of a call, or fails the test by a panic (the tests call it
// from their own goroutine).
func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// same compares the JSON in a text with what was produced, apart from spaces.
func same(t *testing.T, got, want string) {
	t.Helper()
	var a, b any
	if err := json.Unmarshal([]byte(got), &a); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, got)
	}
	if err := json.Unmarshal([]byte(want), &b); err != nil {
		t.Fatal(err)
	}
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	if string(x) != string(y) {
		t.Errorf("got  %s\nwant %s", x, y)
	}
}

var bg = context.Background()

func TestAvroInTheTwoVersionsOfASchema(t *testing.T) {
	reg := fake.Demo()
	dec, _ := served(t, reg, nil)
	v1, v2 := reg.ID("orders-value", 1), reg.ID("orders-value", 2)

	b := must(dec.Encode(bg, v1, []byte(`{"id":"O1","customer":"C0001","amount":12.5,"currency":"EUR"}`)))
	// The header: the magic byte and the identifier on four bytes.
	if b[0] != 0 || int(b[1])<<24|int(b[2])<<16|int(b[3])<<8|int(b[4]) != v1 {
		t.Fatalf("header %v, want id %d", b[:5], v1)
	}
	got := must(dec.Decode(bg, b, "orders-value"))
	// The fields come in the order of the schema, the union and the numbers as they are.
	want := "{\n  \"id\": \"O1\",\n  \"customer\": \"C0001\",\n  \"amount\": 12.5,\n  \"currency\": \"EUR\"\n}"
	if got.Text != want {
		t.Errorf("v1: %q", got.Text)
	}
	if got.Info != (decode.Info{Type: registry.Avro, ID: v1, Subject: "orders-value", Version: 1}) {
		t.Errorf("v1 info: %+v", got.Info)
	}

	// The second version adds a field with a default: left out of the value, it is written with it.
	b = must(dec.Encode(bg, v2, []byte(`{"id":"O2","customer":"C0002","amount":99,"currency":"USD","channel":"app"}`)))
	got = must(dec.Decode(bg, b, "orders-value"))
	same(t, got.Text, `{"id":"O2","customer":"C0002","amount":99,"currency":"USD","channel":"app"}`)
	if !strings.HasSuffix(got.Text, "\"channel\": \"app\"\n}") || got.Info.Version != 2 || got.Info.ID != v2 {
		t.Errorf("v2: %+v %s", got.Info, got.Text)
	}
	b = must(dec.Encode(bg, v2, []byte(`{"id":"O3","customer":"C0003","amount":1,"currency":"EUR"}`)))
	if got = must(dec.Decode(bg, b, "orders-value")); !strings.Contains(got.Text, `"channel": "web"`) {
		t.Errorf("the default of a missing field: %s", got.Text)
	}
}

func TestAvroWithAReferenceUnionsAndTheOtherTypes(t *testing.T) {
	reg, ids := shop()
	dec, _ := served(t, reg, nil)
	// 12.5 is a float whose bits a JSON number gives back exactly; a union is the value alone.
	in := `{"name":"Ana","home":{"city":"Lyon","zip":"69001"},"age":41,"nick":null,"tags":["t1","t2"],"scores":{"z":1,"a":2},"kind":"B","blob":"AAEC/w==","ratio":12.5}`
	b := must(dec.Encode(bg, ids["person"], []byte(in)))
	got := must(dec.Decode(bg, b, ""))
	same(t, got.Text, in)
	// The reference was resolved by name; a map keeps the order of the wire (sorted by the writer).
	if i, j := strings.Index(got.Text, `"z"`), strings.Index(got.Text, `"a"`); i < 0 || j < 0 || j > i {
		t.Errorf("map order: %s", got.Text)
	}
	if got.Info.Subject != "person-value" || got.Info.Version != 1 {
		t.Errorf("info: %+v", got.Info)
	}
}

func TestProtobufWithAReferenceAndNestedMessages(t *testing.T) {
	reg, ids := shop()
	dec, _ := served(t, reg, nil)

	// The payments of the demonstration refer to another subject for Money.
	pay := must(dec.Encode(bg, reg.ID("payments-value", 1), []byte(`{"id":"P1","order_id":"O9","amount":{"currency":"EUR","units":12,"nanos":500000000},"method":"card"}`)))
	if pay[5] != 0 {
		t.Errorf("the first message is a lone 0, not %v", pay[5:8])
	}
	got := must(dec.Decode(bg, pay, "payments-value"))
	// 64-bit integers are strings, as the JSON mapping of Protobuf has it; names are the .proto ones.
	same(t, got.Text, `{"id":"P1","order_id":"O9","amount":{"currency":"EUR","units":"12","nanos":500000000},"method":"card"}`)
	if got.Info.Type != registry.Protobuf || got.Info.Subject != "payments-value" {
		t.Errorf("info: %+v", got.Info)
	}

	// A message that is not the first of its file: the index is in the header.
	second := []byte(`{"title":"T","inner":{"price":{"currency":"CHF","units":7},"tags":["x"],"counts":{"k":3}},"at":"2026-11-07T10:00:00Z"}`)
	b := must(dec.Encode(bg, ids["multi"], second, 1))
	if b[5] != 2 || b[6] != 2 { // [1]: one level (zigzag 2), index 1 (zigzag 2)
		t.Errorf("path of Second: %v", b[5:8])
	}
	got = must(dec.Decode(bg, b, ""))
	same(t, got.Text, `{"title":"T","inner":{"price":{"currency":"CHF","units":"7"},"tags":["x"],"counts":{"k":3}},"at":"2026-11-07T10:00:00Z"}`)

	// A nested one: Second.Nested is [1, 0], two levels (zigzag 4), then 1 (2) and 0 (0).
	b = must(dec.Encode(bg, ids["multi"], []byte(`{"price":{"currency":"EUR","units":1},"tags":["n"]}`), 1, 0))
	if b[5] != 4 || b[6] != 2 || b[7] != 0 {
		t.Errorf("path of Second.Nested: %v", b[5:9])
	}
	got = must(dec.Decode(bg, b, ""))
	same(t, got.Text, `{"price":{"currency":"EUR","units":"1"},"tags":["n"]}`)

	// The first message of the file, given as the serializers write it (a lone 0), and a path that does not exist.
	b = must(dec.Encode(bg, ids["multi"], []byte(`{"a":"z"}`)))
	if got = must(dec.Decode(bg, b, "")); !strings.Contains(got.Text, `"a": "z"`) {
		t.Errorf("first: %s", got.Text)
	}
	bad := append(append([]byte{}, b[:5]...), 2, 8, 1) // [4]
	if _, err := dec.Decode(bg, bad, ""); err == nil || !strings.Contains(err.Error(), "no message at index 4") {
		t.Errorf("a missing message: %v", err)
	}
}

func TestJSONSchemaLosesItsHeaderAndIsIndented(t *testing.T) {
	reg := fake.Demo()
	dec, _ := served(t, reg, nil)
	id := reg.ID("clickstream-value", 1)
	b := must(dec.Encode(bg, id, []byte(`{"session":"s-1","page":"/cart","ts":42}`)))
	if string(b[5:]) != `{"session":"s-1","page":"/cart","ts":42}` {
		t.Errorf("JSON Schema is the JSON itself: %q", b[5:])
	}
	got := must(dec.Decode(bg, b, "clickstream-value"))
	if got.Text != "{\n  \"session\": \"s-1\",\n  \"page\": \"/cart\",\n  \"ts\": 42\n}" || got.Info.Type != registry.JSONSchema {
		t.Errorf("json schema: %+v %q", got.Info, got.Text)
	}
	bad := append(append([]byte{}, b[:5]...), "not json"...)
	if _, err := dec.Decode(bg, bad, ""); err == nil || !strings.Contains(err.Error(), "not JSON") {
		t.Errorf("not JSON: %v", err)
	}
}

func TestWhatDoesNotBeginLikeTheWireFormatIsNotRead(t *testing.T) {
	for _, b := range [][]byte{nil, {}, {0, 0, 0, 1}, {1, 0, 0, 0, 1, 2}, []byte(`{"a":1}`)} {
		if decode.HasHeader(b) {
			t.Errorf("%v has a header", b)
		}
	}
	if !decode.HasHeader([]byte{0, 0, 0, 0, 1}) || !decode.HasHeader([]byte{0, 9, 9, 9, 9, 7}) {
		t.Error("a header is the byte 0 and four bytes")
	}
}

func TestAnUnknownIdentifierSaysSo(t *testing.T) {
	dec, n := served(t, fake.Demo(), nil)
	b := []byte{0, 0, 0, 3, 231, 2, 4} // schema 999
	_, err := dec.Decode(bg, b, "")
	if err == nil || err.Error() != "schema 999 is not in the Schema Registry" {
		t.Fatalf("unknown id: %v", err)
	}
	// Kept for a moment: the registry is not asked again for each message.
	for range 5 {
		if _, err := dec.Decode(bg, b, ""); err == nil {
			t.Fatal("decoded")
		}
	}
	if got := n.count("/schemas/ids/999"); got != 1 {
		t.Errorf("the registry was asked %d times about schema 999", got)
	}
}

func TestAFailureIsKeptForAWhileThenTriedAgain(t *testing.T) {
	reg := fake.Demo()
	var down atomic.Bool
	down.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			http.Error(w, `{"error_code":50001,"message":"store not ready"}`, http.StatusInternalServerError)
			return
		}
		reg.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	c, _ := registry.New(config.SchemaRegistry{URLs: []string{srv.URL}}, nil)
	now := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
	dec := decode.New(c, func() time.Time { return now })
	id := reg.ID("orders-value", 2)
	msg := []byte{0, 0, 0, 0, byte(id), 0, 0, 0, 0}

	_, err := dec.Decode(bg, msg, "")
	if err == nil || !strings.Contains(err.Error(), "HTTP 500") || !strings.Contains(err.Error(), "store not ready") {
		t.Fatalf("registry in error: %v", err)
	}
	down.Store(false)
	// Still the failure: it is kept.
	now = now.Add(20 * time.Second)
	if _, err := dec.Decode(bg, msg, ""); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Errorf("after 20 s: %v", err)
	}
	// Past the delay the registry is asked again, and answers.
	now = now.Add(11 * time.Second)
	if _, err := dec.Decode(bg, msg, ""); err != nil && strings.Contains(err.Error(), "HTTP 500") {
		t.Errorf("after 31 s: %v", err)
	}
}

func TestARegistryThatCannotBeReachedIsAReason(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	c, _ := registry.New(config.SchemaRegistry{URLs: []string{url}}, nil)
	dec := decode.New(c, nil)
	_, err := dec.Decode(bg, []byte{0, 0, 0, 0, 1, 2, 2}, "")
	if err == nil || !strings.Contains(err.Error(), "cannot be had") || !strings.Contains(err.Error(), url) {
		t.Errorf("unreachable: %v", err)
	}
}

func TestASchemaIsFetchedOnceForAnyNumberOfMessages(t *testing.T) {
	reg, ids := shop()
	dec, n := served(t, reg, nil)
	in := []byte(`{"name":"Ana","home":{"city":"Lyon"},"age":1,"nick":"a","tags":[],"scores":{},"kind":"A","blob":"","ratio":1}`)
	b := must(dec.Encode(bg, ids["person"], in))
	asked := n.count("/schemas/ids/") // the encoding fetched it
	var wg sync.WaitGroup
	for range 30 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := dec.Decode(bg, b, ""); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	for range 100 {
		if _, err := dec.Decode(bg, b, ""); err != nil {
			t.Fatal(err)
		}
	}
	if got := n.count("/schemas/ids/"); got != asked {
		t.Errorf("the registry was asked %d times for schemas, %d before the messages", got, asked)
	}
	if asked != 2 { // the schema, then where it is registered
		t.Errorf("a schema costs %d calls: %v", asked, n.paths)
	}
	// The reference is read once, with the schema: one call per subject version.
	if got := n.count("/subjects/shop-address/versions/"); got != 1 {
		t.Errorf("the reference was read %d times", got)
	}
}

func TestConcurrentCallersShareOneFetch(t *testing.T) {
	reg := fake.Demo()
	release := make(chan struct{})
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/schemas/ids/3" {
			asked.Add(1)
			<-release
		}
		reg.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	c, _ := registry.New(config.SchemaRegistry{URLs: []string{srv.URL}}, nil)
	dec := decode.New(c, nil)
	msg := []byte{0, 0, 0, 0, 3, 2, 2, 2, 2, 2, 2, 2, 2} // junk after the id: the fetch is what counts
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = dec.Decode(bg, msg, "")
		}()
	}
	time.Sleep(100 * time.Millisecond)
	close(release)
	wg.Wait()
	if asked.Load() != 1 {
		t.Errorf("%d callers fetched the same schema", asked.Load())
	}
}

func TestAWaitingCallerThatLeavesLearnsNothingAboutTheRegistry(t *testing.T) {
	reg := fake.Demo()
	release := make(chan struct{})
	var slow atomic.Bool
	slow.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if slow.Load() && strings.HasPrefix(r.URL.Path, "/schemas/ids/") {
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		}
		reg.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	c, _ := registry.New(config.SchemaRegistry{URLs: []string{srv.URL}}, nil)
	dec := decode.New(c, nil)
	msg := []byte{0, 0, 0, 0, byte(reg.ID("clickstream-value", 1)), '{', '}'}
	ctx, cancel := context.WithTimeout(bg, 100*time.Millisecond)
	defer cancel()
	if _, err := dec.Decode(ctx, msg, ""); err == nil || !strings.Contains(err.Error(), "time allowed") {
		t.Errorf("a caller out of time: %v", err)
	}
	// The registry was only slow for that caller: the next one is not told it failed.
	slow.Store(false)
	if got, err := dec.Decode(bg, msg, ""); err != nil || got.Text != "{}" {
		t.Errorf("the next caller: %q %v", got.Text, err)
	}
}

func TestAMessageThatDoesNotFitItsSchema(t *testing.T) {
	reg, ids := shop()
	dec, _ := served(t, reg, nil)
	v2 := reg.ID("orders-value", 2)
	good := must(dec.Encode(bg, v2, []byte(`{"id":"O1","customer":"C1","amount":1,"currency":"EUR"}`)))

	cases := map[string][]byte{
		"avro cut":       good[:len(good)-3],
		"avro empty":     good[:5],
		"avro extra":     append(append([]byte{}, good...), 1, 2, 3),
		"avro nonsense":  append(append([]byte{}, good[:5]...), 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff),
		"protobuf cut":   {0, 0, 0, 0, byte(reg.ID("payments-value", 1)), 0, 10, 20, 'a'},
		"protobuf alien": append(append([]byte{}, 0, 0, 0, 0, byte(reg.ID("payments-value", 1)), 0), 0x38, 0x01), // field 7, which Payment does not have
		"protobuf path":  {0, 0, 0, 0, byte(reg.ID("payments-value", 1)), 0x80},
		"protobuf deep":  {0, 0, 0, 0, byte(ids["multi"]), 0xfe, 0x01, 0},
	}
	for name, b := range cases {
		if got, err := dec.Decode(bg, b, ""); err == nil {
			t.Errorf("%s was read: %s", name, got.Text)
		} else if !strings.Contains(err.Error(), "schema") {
			t.Errorf("%s: %v", name, err)
		}
	}
	// The reason says which schema and what is wrong.
	_, err := dec.Decode(bg, cases["avro extra"], "")
	if err == nil || !strings.Contains(err.Error(), "do not fit schema") || !strings.Contains(err.Error(), "bytes left") {
		t.Errorf("trailing bytes: %v", err)
	}
	_, err = dec.Decode(bg, cases["protobuf alien"], "")
	if err == nil || !strings.Contains(err.Error(), "does not know (field 7)") {
		t.Errorf("an unknown field: %v", err)
	}
}

func TestASchemaThatIsNotValidIsAReasonToo(t *testing.T) {
	r := fake.New()
	bad, _ := r.Add("bad-value", fake.Avro, `{"type":"record","name":"R","fields":[{"name":"x","type":"nothing"}]}`)
	proto, _ := r.Add("proto-value", fake.Protobuf, `syntax = "proto3"; message M { Unknown u = 1; }`)
	dangling, _ := r.Add("dangling-value", fake.Avro, `{"type":"record","name":"D","fields":[{"name":"a","type":"gone.Type"}]}`, fake.Ref{Name: "gone.Type", Subject: "gone", Version: 1})
	dec, _ := served(t, r, nil)
	for id, want := range map[int]string{bad: "is not valid", proto: "is not valid", dangling: "refers to a schema that cannot be had"} {
		_, err := dec.Decode(bg, []byte{0, 0, 0, 0, byte(id), 0}, "")
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("schema %d: %v, want %q", id, err, want)
		}
	}
}

func TestTheSubjectIsTheOneOfTheTopicWhenThereAreSeveral(t *testing.T) {
	reg := fake.Demo() // orders-key and payments-key hold the same schema: one identifier
	dec, _ := served(t, reg, nil)
	id := reg.ID("orders-key", 1)
	if id != reg.ID("payments-key", 1) {
		t.Fatal("the demonstration does not share a schema")
	}
	b := must(dec.Encode(bg, id, []byte(`"C0001"`)))
	if got := must(dec.Decode(bg, b, "payments-key")); got.Info.Subject != "payments-key" || got.Text != `"C0001"` {
		t.Errorf("preferred: %+v %s", got.Info, got.Text)
	}
	// Several places and none is the one of the topic: no name rather than a wrong one.
	if got := must(dec.Decode(bg, b, "other-key")); got.Info.Subject != "" || got.Info.Version != 0 || got.Info.ID != id {
		t.Errorf("ambiguous: %+v", got.Info)
	}
}

func TestARegistryWithoutTheRouteOfThePlacesStillDecodes(t *testing.T) {
	reg := fake.Demo()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/versions") && strings.HasPrefix(r.URL.Path, "/schemas/ids/") {
			http.NotFound(w, r)
			return
		}
		reg.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	c, _ := registry.New(config.SchemaRegistry{URLs: []string{srv.URL}}, nil)
	dec := decode.New(c, nil)
	b := must(dec.Encode(bg, reg.ID("clickstream-value", 1), []byte(`{"session":"s","page":"/"}`)))
	got := must(dec.Decode(bg, b, "clickstream-value"))
	if got.Info.Subject != "" || got.Info.Type != registry.JSONSchema || !strings.Contains(got.Text, "session") {
		t.Errorf("without places: %+v %s", got.Info, got.Text)
	}
}

func TestADecimalNaNAndFixedAreWrittenInJSON(t *testing.T) {
	r := fake.New()
	id, _ := r.Add("x-value", fake.Avro, `{"type":"record","name":"X","fields":[`+
		`{"name":"price","type":{"type":"bytes","logicalType":"decimal","precision":6,"scale":2}},`+
		`{"name":"f","type":"float"},`+
		`{"name":"fixed","type":{"type":"fixed","name":"F","size":2}},`+
		`{"name":"html","type":"string"}]}`)
	dec, _ := served(t, r, nil)
	// 1250 with a scale of 2 is 12.50: two bytes, 0x04 0xE2.
	raw := []byte{0, 0, 0, 0, byte(id)}
	raw = append(raw, 4, 0x04, 0xe2)                // bytes of length 2
	raw = append(raw, 0x00, 0x00, 0xc0, 0x7f)       // float32 NaN
	raw = append(raw, 0x01, 0x02)                   // fixed
	raw = append(raw, 2*5, '<', 'a', '&', 'b', '>') // string "<a&b>"
	got := must(dec.Decode(bg, raw, ""))
	want := "{\n  \"price\": \"12.50\",\n  \"f\": \"NaN\",\n  \"fixed\": \"AQI=\",\n  \"html\": \"<a&b>\"\n}"
	if got.Text != want {
		t.Errorf("got %q\nwant %q", got.Text, want)
	}
}
