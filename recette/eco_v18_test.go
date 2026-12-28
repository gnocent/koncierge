//go:build bench

package recette

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

// Criteria 2, 3, 4 and 5 of the v18 on a real ecosystem (the mini-bench bench/eco): the readings of
// messages that a person narrows down and takes away.
//   - criterion 2, the header: `header=trace` and `header=trace=<start of a value>` give the messages that
//     Kafka holds with such a header, `header=trace=zzz` none; the live tail with the same filter shows only
//     the messages that carry it;
//   - criterion 3, the field: `field=<path>=<text>` on JSON that the test wrote (an array crossed, a number,
//     a value that is not JSON counted) and on Avro that the registry decodes (nested records and an array),
//     in the page and in the live tail;
//   - criterion 4, the window: `until` between two batches written more than a second apart leaves the
//     second one out and says `stopped: until`;
//   - criterion 5, the export: 25,000 messages in one partition, `/messages/export` gives 10,000 of them and
//     says `stopped: cap`, `next` is the offset of the 10,001st, the second and the third export go on with no
//     hole and no duplicate, and the audit trail holds one entry `messages.export` for each export.
//
// The masking of the same filters is proved by recette/gov_v18_test.go (recette/pass-gov.sh). The oracles are
// Kafka itself (a client of franz-go that reads the partition: b.fetch) and the producers of the registry. The
// facts that the run finds out are logged as "fact: ..." lines.

const v18AvroSchema = `{"type":"record","name":"Shop","namespace":"eco.v18","fields":[{"name":"id","type":"string"},{"name":"customer","type":{"type":"record","name":"Customer","fields":[{"name":"email","type":"string"},{"name":"country","type":"string"}]}},{"name":"lines","type":{"type":"array","items":{"type":"record","name":"Line","fields":[{"name":"sku","type":"string"}]}}}]}`

// v18Page is a page of messages, or an export, as the API gives it.
type v18Page struct {
	Items   []v18Message `json:"items"`
	From    int64        `json:"from"`
	Next    int64        `json:"next"`
	Scanned int          `json:"scanned"`
	Stopped string       `json:"stopped"`
	NotJSON *int         `json:"not_json"`
}

type v18Message struct {
	Offset    int64             `json:"offset"`
	Timestamp int64             `json:"timestamp"`
	Key       ecoShown          `json:"key"`
	Value     ecoShown          `json:"value"`
	Headers   map[string]string `json:"headers"`
}

func (p v18Page) offsets() []int64 {
	out := make([]int64, 0, len(p.Items))
	for _, m := range p.Items {
		out = append(out, m.Offset)
	}
	return out
}

// v18Query writes the parameters of a request, escaped.
func v18Query(kv ...string) string {
	q := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		q.Set(kv[i], kv[i+1])
	}
	return q.Encode()
}

// TestEcosystemReadingsOfTheV18 plays the criteria 2 to 5 of the v18, see the file's comment.
func TestEcosystemReadingsOfTheV18(t *testing.T) {
	b := ecoUp(t)
	t.Logf("fact: image %s, Schema Registry %s", b.image, ecoRegistryVersion(t))
	topics := []string{"v18-hdr", "v18-live", "v18-json", "v18-avro", "v18-until", "v18-export", "v18-tx"}
	for _, name := range topics {
		b.topic(name, 1)
	}
	b.v18Write()
	txEnd := b.v18WriteTx()

	s := start(t, "auth:\n  mode: none\n", ecoCluster("eco", "{enabled: true}"))
	c := s.client()
	c.http.Timeout = 3 * time.Minute
	tp := &tap{next: http.DefaultTransport}
	c.http.Transport = tp
	r := &ecoRun{t: t, b: b, s: s, c: c, tap: tp, image: b.image}
	waitFor(t, "the first reading of the topics", 90*time.Second, func() bool {
		for _, name := range topics {
			if c.get(r.path("/topics/"+name), nil) != 200 {
				return false
			}
		}
		return true
	})

	r.v18Header()
	r.v18LiveTail()
	r.v18Field()
	r.v18Until()
	r.v18Export()
	r.v18Transactional(txEnd)
}

// v18Read reads a page of the first partition of a topic, or an export of it, and gives the status too.
func (r *ecoRun) v18Read(what, topic, query string) (int, v18Page) {
	r.t.Helper()
	status, raw := r.c.do("GET", r.path(fmt.Sprintf("/topics/%s/%s?partition=0&%s", topic, what, query)), nil)
	var p v18Page
	if status == 200 {
		if err := json.Unmarshal(raw, &p); err != nil {
			r.t.Fatalf("%s of %s (%s): %v", what, topic, query, err)
		}
	}
	return status, p
}

// v18Messages reads a page of 200 messages from the start and requires a 200.
func (r *ecoRun) v18Messages(topic string, kv ...string) v18Page {
	r.t.Helper()
	status, p := r.v18Read("messages", topic, "limit=200&offset=0&"+v18Query(kv...))
	if status != 200 {
		r.t.Fatalf("messages of %s %v: %d", topic, kv, status)
	}
	return p
}

// v18Write writes what the readings look at: messages with a header, JSON that nobody registered, Avro with
// nested records, two batches a few seconds apart, and 25,000 messages.
func (b *ecoBench) v18Write() {
	t := b.t
	ctx := context.Background()
	send := func(recs ...*kgo.Record) {
		t.Helper()
		if err := b.prod.ProduceSync(ctx, recs...).FirstErr(); err != nil {
			t.Fatalf("produce: %v", err)
		}
	}
	// Headers: 40 messages with a header trace, two other headers in some.
	b.fill("v18-hdr", 1, 40, 0)

	// Raw JSON with a nested record, an array of records, a number, and one message that is not JSON.
	countries := []string{"FR", "DE", "ES"}
	var recs []*kgo.Record
	for i := range 12 {
		labels := `[{"label":"std"}]`
		if i%4 == 0 {
			labels = `[{"label":"std"},{"label":"vip"}]`
		}
		recs = append(recs, &kgo.Record{Topic: "v18-json", Partition: 0, Key: fmt.Appendf(nil, "j-%d", i),
			Value: fmt.Appendf(nil, `{"id":"J-%d","n":%d,"customer":{"email":"u%d@example.com","country":"%s","tags":%s}}`, i, i, i, countries[i%3], labels)})
	}
	recs = append(recs, &kgo.Record{Topic: "v18-json", Partition: 0, Key: []byte("plain"), Value: []byte("not json at all")})
	send(recs...)

	// Avro of the registry, with nested records.
	b.registryProduce("kafka-avro-console-producer", "v18-avro", map[string]string{"value.schema": v18AvroSchema},
		`{"id":"A-1","customer":{"email":"ann@example.com","country":"FR"},"lines":[{"sku":"K-1"},{"sku":"K-2"}]}`,
		`{"id":"A-2","customer":{"email":"bob@example.com","country":"DE"},"lines":[{"sku":"K-3"}]}`,
		`{"id":"A-3","customer":{"email":"cat@example.com","country":"FR"},"lines":[{"sku":"K-4"},{"sku":"K-5"}]}`,
		`{"id":"A-4","customer":{"email":"dan@example.com","country":"ES"},"lines":[{"sku":"K-2"}]}`)

	// Two batches, more than a second apart.
	batch := func(name string) {
		var recs []*kgo.Record
		for i := range 20 {
			recs = append(recs, &kgo.Record{Topic: "v18-until", Partition: 0, Key: fmt.Appendf(nil, "%s-%d", name, i), Value: fmt.Appendf(nil, `{"batch":"%s","i":%d}`, name, i)})
		}
		send(recs...)
	}
	batch("A")
	time.Sleep(3 * time.Second)
	batch("B")

	// 25,000 messages in one partition.
	recs = recs[:0]
	for i := range 25000 {
		recs = append(recs, &kgo.Record{Topic: "v18-export", Partition: 0, Key: fmt.Appendf(nil, "k-%d", i), Value: fmt.Appendf(nil, `{"i":%d}`, i)})
	}
	send(recs...)
	if n := b.total("v18-export"); n != 25000 {
		t.Fatalf("v18-export holds %d messages, wanted 25000", n)
	}
}

// --- criterion 2: the header ----------------------------------------------------------------------

// v18Expected is what Kafka says: the offsets of the messages that have a header of that name (ignoring the
// case) whose value holds the text (ignoring the case).
func v18Expected(recs []*kgo.Record, name, text string) []int64 {
	out := []int64{}
	for _, rec := range recs {
		for _, h := range rec.Headers {
			if strings.EqualFold(h.Key, name) && strings.Contains(strings.ToLower(string(h.Value)), strings.ToLower(text)) {
				out = append(out, rec.Offset)
				break
			}
		}
	}
	return out
}

func (r *ecoRun) v18Header() {
	t := r.t
	t.Logf("--- criterion 2: the header")
	recs := r.b.fetch("v18-hdr", 0)
	if len(recs) != 40 {
		t.Fatalf("v18-hdr holds %d messages, wanted 40", len(recs))
	}
	cases := []struct{ filter, name, text string }{
		{"trace", "trace", ""},
		{"trace=t-0-3", "trace", "t-0-3"}, // t-0-3 and t-0-30 to t-0-39
		{"trace=t-0-17", "trace", "t-0-17"},
		{"TRACE=T-0-17", "trace", "t-0-17"}, // the case of the name and of the text is ignored
		{"raw", "raw", ""},
		{"trace=zzz", "trace", "zzz"},
		{"nothing", "nothing", ""},
	}
	var told []string
	for _, tc := range cases {
		want := v18Expected(recs, tc.name, tc.text)
		p := r.v18Messages("v18-hdr", "header", tc.filter)
		if !slices.Equal(p.offsets(), want) || p.Stopped != "end" {
			t.Errorf("header=%s: offsets %v (stopped %s), Kafka says %v", tc.filter, p.offsets(), p.Stopped, want)
		}
		for _, m := range p.Items {
			if tc.name == "trace" && tc.text != "" && !strings.Contains(strings.ToLower(m.Headers["trace"]), tc.text) {
				t.Errorf("header=%s: the message at offset %d has the header %q", tc.filter, m.Offset, m.Headers["trace"])
			}
		}
		told = append(told, fmt.Sprintf("%s -> %d", tc.filter, len(p.Items)))
	}
	if n := len(r.v18Messages("v18-hdr", "header", "trace=t-0-3").Items); n != 11 {
		t.Errorf("header=trace=t-0-3: %d messages, wanted 11", n)
	}
	if n := len(r.v18Messages("v18-hdr", "header", "trace=zzz").Items); n != 0 {
		t.Errorf("header=trace=zzz: %d messages, wanted none", n)
	}
	if status, _ := r.v18Read("messages", "v18-hdr", "offset=0&"+v18Query("header", "")); status != 400 {
		t.Errorf("an empty header filter: %d, wanted 400", status)
	}
	t.Logf("fact: the header filter gives what Kafka holds (%s), the case ignored, an empty name is a 400", strings.Join(told, ", "))
}

// v18Tail is a live tail that a test reads: the values n of the messages it shows, in order.
type v18Tail struct {
	mu     sync.Mutex
	shown  []int
	events int
	cancel context.CancelFunc
}

func (tl *v18Tail) get() []int {
	tl.mu.Lock()
	defer tl.mu.Unlock()
	return slices.Clone(tl.shown)
}

// v18OpenTail opens the live tail of a topic with a filter and reads it in the background.
func (r *ecoRun) v18OpenTail(topic, query string) *v18Tail {
	r.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	r.t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, "GET", "http://"+r.s.addr+r.path("/topics/"+topic+"/tail?"+query), nil)
	if err != nil {
		r.t.Fatal(err)
	}
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		r.t.Fatalf("tail %s: %v", query, err)
	}
	if resp.StatusCode != 200 {
		r.t.Fatalf("tail %s: %d", query, resp.StatusCode)
	}
	tl := &v18Tail{cancel: cancel}
	go func() {
		defer resp.Body.Close()
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		event := ""
		for sc.Scan() {
			line := sc.Text()
			switch {
			case line == "":
				event = ""
			case strings.HasPrefix(line, "event: "):
				event = strings.TrimPrefix(line, "event: ")
			case strings.HasPrefix(line, "data: ") && event == "":
				var m v18Message
				var v struct {
					N int `json:"n"`
				}
				if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &m) == nil && json.Unmarshal([]byte(m.Value.Text), &v) == nil {
					tl.mu.Lock()
					tl.shown = append(tl.shown, v.N)
					tl.events++
					tl.mu.Unlock()
				}
			}
		}
	}()
	return tl
}

// v18LiveTail opens tails with filters, then writes six messages live: the tails show the ones that fit.
func (r *ecoRun) v18LiveTail() {
	t, b := r.t, r.b
	t.Logf("--- criteria 2 and 3: the live tail")
	tails := []struct {
		name  string
		query string
		want  []int
		tail  *v18Tail
	}{
		{"no filter", "", []int{0, 1, 2, 3, 4, 5}, nil},
		{"header=trace", v18Query("header", "trace"), []int{0, 1, 2, 3, 4}, nil},
		{"header=trace=live-a", v18Query("header", "trace=live-a"), []int{0, 1, 2}, nil},
		{"header=trace=zzz", v18Query("header", "trace=zzz"), []int{}, nil},
		{"field=who=a", v18Query("field", "who=a"), []int{0, 2, 4}, nil},
		{"field=who", v18Query("field", "who"), []int{0, 1, 2, 3, 4, 5}, nil},
		{"field=nobody", v18Query("field", "nobody"), []int{}, nil},
	}
	header := func(k, v string) []kgo.RecordHeader { return []kgo.RecordHeader{{Key: k, Value: []byte(v)}} }
	var told []string
	// Koncierge holds four live tails open for a person: the tails go by rounds of four, each with six messages of its own.
	for round := range slices.Chunk(tails, 4) {
		for i := range round {
			round[i].tail = r.v18OpenTail("v18-live", round[i].query)
		}
		time.Sleep(6 * time.Second) // the consumers of the tails reach the end of the log
		for i := range 6 {
			who := "a"
			if i%2 == 1 {
				who = "b"
			}
			rec := &kgo.Record{Topic: "v18-live", Partition: 0, Key: fmt.Appendf(nil, "live-%d", i), Value: fmt.Appendf(nil, `{"who":"%s","n":%d}`, who, i)}
			switch {
			case i < 3:
				rec.Headers = header("trace", fmt.Sprintf("live-a-%d", i))
			case i < 5:
				rec.Headers = header("trace", fmt.Sprintf("other-%d", i))
			default:
				rec.Headers = header("span", "no-trace-here")
			}
			if err := b.prod.ProduceSync(context.Background(), rec).FirstErr(); err != nil {
				t.Fatal(err)
			}
		}
		// One tail of each round lets the six through: once it shows them, the others have read them too.
		for i := range round {
			if len(round[i].want) == 6 {
				waitFor(t, "the tail with "+round[i].name+" to show the six messages", 60*time.Second, func() bool { return len(round[i].tail.get()) >= 6 })
			}
		}
		time.Sleep(4 * time.Second) // what a filter wrongly lets through arrives as well
		for _, tc := range round {
			got := tc.tail.get()
			slices.Sort(got)
			if !slices.Equal(got, tc.want) {
				t.Errorf("tail with %s: shows %v, wanted %v", tc.name, got, tc.want)
			}
			told = append(told, fmt.Sprintf("%s -> %d", tc.name, len(got)))
			tc.tail.cancel()
		}
		time.Sleep(2 * time.Second) // the places of the tails that closed are free again
	}
	t.Logf("fact: six messages written while the tails run (three with a header trace live-a-*, two with trace other-*, one with another header; values who a or b): %s", strings.Join(told, ", "))
}

// --- criterion 3: the field ----------------------------------------------------------------------

func (r *ecoRun) v18Field() {
	t := r.t
	t.Logf("--- criterion 3: the field, on JSON and on Avro of the registry")
	// Raw JSON: 12 messages i = 0..11 at the offsets 0..11, then a text that is not JSON at 12. The country is
	// FR, DE, ES in turn; a tag vip is on i = 0, 4, 8; the number n is i.
	raw := []struct {
		filter string
		want   []int64
	}{
		{"customer.country=DE", []int64{1, 4, 7, 10}},
		{"customer.country=de", []int64{1, 4, 7, 10}},
		{"Customer.Country=DE", []int64{1, 4, 7, 10}},
		{"customer.country=zzz", []int64{}},
		{"customer.tags.label=vip", []int64{0, 4, 8}}, // an array is crossed, one element is enough
		{"customer.tags.label=std", []int64{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11}},
		{"customer.email=u1", []int64{1, 10, 11}}, // holds the text
		{"n=11", []int64{11}},                     // a number, as JSON writes it
		{"customer.country", []int64{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11}},
		{"customer.zip", []int64{}},
	}
	var told []string
	for _, tc := range raw {
		p := r.v18Messages("v18-json", "field", tc.filter)
		if !slices.Equal(p.offsets(), tc.want) || p.Stopped != "end" {
			t.Errorf("JSON, field=%s: offsets %v (stopped %s), wanted %v", tc.filter, p.offsets(), p.Stopped, tc.want)
		}
		if p.NotJSON == nil || *p.NotJSON != 1 {
			t.Errorf("JSON, field=%s: not_json %v, wanted 1 (the text at offset 12)", tc.filter, p.NotJSON)
		}
		told = append(told, fmt.Sprintf("%s -> %d", tc.filter, len(p.Items)))
	}
	if status, _ := r.v18Read("messages", "v18-json", "offset=0&"+v18Query("field", "")); status != 400 {
		t.Errorf("an empty field filter: %d, wanted 400", status)
	}
	t.Logf("fact: field on JSON written by the test (12 messages and a text that is not JSON, counted in not_json): %s", strings.Join(told, ", "))

	// Avro decoded by the registry: four messages at the offsets 0..3.
	all := r.v18Messages("v18-avro")
	if len(all.Items) != 4 || all.Items[0].Value.Schema == nil || all.Items[0].Value.Schema.Type != "AVRO" {
		t.Fatalf("v18-avro: %d messages, schema %+v", len(all.Items), all.Items[0].Value.Schema)
	}
	avro := []struct {
		filter string
		want   []int64
	}{
		{"customer.country=fr", []int64{0, 2}},
		{"customer.email=@example.com", []int64{0, 1, 2, 3}},
		{"customer.email=bob", []int64{1}},
		{"lines.sku=K-2", []int64{0, 3}}, // an array of records, crossed
		{"lines.sku=K-9", []int64{}},
		{"customer", []int64{0, 1, 2, 3}},
		{"customer.zip", []int64{}},
	}
	told = nil
	for _, tc := range avro {
		p := r.v18Messages("v18-avro", "field", tc.filter)
		if !slices.Equal(p.offsets(), tc.want) || p.Stopped != "end" {
			t.Errorf("Avro, field=%s: offsets %v (stopped %s), wanted %v", tc.filter, p.offsets(), p.Stopped, tc.want)
		}
		if p.NotJSON != nil && *p.NotJSON != 0 {
			t.Errorf("Avro, field=%s: not_json %d, wanted 0", tc.filter, *p.NotJSON)
		}
		told = append(told, fmt.Sprintf("%s -> %d", tc.filter, len(p.Items)))
	}
	t.Logf("fact: field on Avro decoded by the registry (nested record, array of records): %s", strings.Join(told, ", "))
}

// --- criterion 4: the window ----------------------------------------------------------------------

func (r *ecoRun) v18Until() {
	t := r.t
	t.Logf("--- criterion 4: the window")
	recs := r.b.fetch("v18-until", 0)
	if len(recs) != 40 {
		t.Fatalf("v18-until holds %d messages, wanted 40", len(recs))
	}
	lastA, firstB := recs[19].Timestamp.UnixMilli(), recs[20].Timestamp.UnixMilli()
	if firstB-lastA < 1000 {
		t.Fatalf("the batches are %d ms apart, wanted more than a second", firstB-lastA)
	}
	mid := (lastA + firstB) / 2
	bound := func(ms int64) string { return fmt.Sprint(ms) }
	rfc := time.UnixMilli(mid).UTC().Format(time.RFC3339Nano)

	batches := func(p v18Page) string { // the batches that a page holds, one letter each
		seen := map[string]bool{}
		for _, m := range p.Items {
			var v struct {
				Batch string `json:"batch"`
			}
			json.Unmarshal([]byte(m.Value.Text), &v)
			seen[v.Batch] = true
		}
		var out []string
		for k := range seen {
			out = append(out, k)
		}
		slices.Sort(out)
		return strings.Join(out, "")
	}
	for _, until := range []string{bound(mid), rfc} {
		for _, what := range []string{"messages", "messages/export"} {
			status, p := r.v18Read(what, "v18-until", "offset=0&"+v18Query("until", until))
			if status != 200 || len(p.Items) != 20 || batches(p) != "A" || p.Stopped != "until" || p.Next != 20 {
				t.Errorf("%s until=%s: %d, %d messages of the batches %q, stopped %s, next %d; wanted 20 of A, until, 20", what, until, status, len(p.Items), batches(p), p.Stopped, p.Next)
			}
		}
	}
	// From the bound on: the second batch, to the end.
	if _, p := r.v18Read("messages", "v18-until", "limit=200&"+v18Query("from", bound(mid))); len(p.Items) != 20 || batches(p) != "B" || p.Stopped != "end" {
		t.Errorf("from the bound: %d messages of the batches %q, stopped %s", len(p.Items), batches(p), p.Stopped)
	}
	// Both bounds: the window is the first batch only.
	if _, p := r.v18Read("messages", "v18-until", "limit=200&"+v18Query("from", bound(recs[0].Timestamp.UnixMilli()), "until", bound(mid))); len(p.Items) != 20 || batches(p) != "A" || p.Stopped != "until" {
		t.Errorf("from the start of the first batch to the bound: %d messages of %q, stopped %s", len(p.Items), batches(p), p.Stopped)
	}
	// A bound past the end changes nothing; a bound at the first message leaves nothing; an end at or before the start is a 400.
	if _, p := r.v18Read("messages", "v18-until", "limit=200&offset=0&"+v18Query("until", bound(time.Now().Add(time.Hour).UnixMilli()))); len(p.Items) != 40 || p.Stopped != "end" {
		t.Errorf("a bound an hour ahead: %d messages, stopped %s", len(p.Items), p.Stopped)
	}
	if _, p := r.v18Read("messages", "v18-until", "limit=200&offset=0&"+v18Query("until", bound(recs[0].Timestamp.UnixMilli()))); len(p.Items) != 0 || p.Stopped != "until" {
		t.Errorf("a bound at the first message: %d messages, stopped %s", len(p.Items), p.Stopped)
	}
	if status, _ := r.v18Read("messages", "v18-until", "limit=200&"+v18Query("from", bound(mid), "until", bound(lastA))); status != 400 {
		t.Errorf("a bound before the start: %d, wanted 400", status)
	}
	t.Logf("fact: two batches of 20 messages %d ms apart (Kafka's timestamps), until a date between them (in milliseconds and in RFC 3339): the 20 of the first batch, none of the second, stopped until, next 20, in the page and in the export", firstB-lastA)
}

// --- criterion 5: the export ----------------------------------------------------------------------

// v18Audited gives the entries of the audit trail of an action, oldest first as far as the API says.
func (r *ecoRun) v18Audited(action string) []map[string]any {
	r.t.Helper()
	var trail []struct {
		Action  string         `json:"action"`
		Details map[string]any `json:"details"`
	}
	r.getJSON("/api/v1/audit?cluster=eco&limit=500", &trail)
	var out []map[string]any
	for _, e := range trail {
		if e.Action == action {
			out = append(out, e.Details)
		}
	}
	return out
}

func (r *ecoRun) v18Export() {
	t := r.t
	t.Logf("--- criterion 5: the export")
	before, reads := len(r.v18Audited("messages.export")), len(r.v18Audited("messages.read"))
	var seen []int64
	next := int64(0)
	var told []string
	for i, want := range []struct {
		count   int
		stopped string
	}{{10000, "cap"}, {10000, "cap"}, {5000, "end"}} {
		start := time.Now()
		status, p := r.v18Read("messages/export", "v18-export", v18Query("offset", fmt.Sprint(next)))
		took := time.Since(start)
		if status != 200 {
			t.Fatalf("export %d from %d: %d", i+1, next, status)
		}
		if len(p.Items) != want.count || p.Stopped != want.stopped || p.Next != next+int64(want.count) {
			t.Errorf("export %d from %d: %d messages, stopped %s, next %d; wanted %d, %s, %d", i+1, next, len(p.Items), p.Stopped, p.Next, want.count, want.stopped, next+int64(want.count))
		}
		for j, m := range p.Items {
			var v struct {
				I int64 `json:"i"`
			}
			if m.Offset != next+int64(j) || json.Unmarshal([]byte(m.Value.Text), &v) != nil || v.I != m.Offset || m.Key.Text != fmt.Sprintf("k-%d", m.Offset) {
				t.Errorf("export %d: the message %d is at offset %d, key %q, value %q", i+1, j, m.Offset, m.Key.Text, m.Value.Text)
				break
			}
		}
		seen = append(seen, p.offsets()...)
		next = p.Next
		told = append(told, fmt.Sprintf("%d messages in %s, %s, next %d", len(p.Items), took.Round(time.Millisecond), p.Stopped, p.Next))
		// One entry of the audit trail for the export, written at its end.
		waitFor(t, fmt.Sprintf("the entry messages.export of the export %d", i+1), 15*time.Second, func() bool { return len(r.v18Audited("messages.export")) == before+i+1 })
	}
	if len(seen) != 25000 {
		t.Fatalf("the three exports give %d messages, wanted 25000", len(seen))
	}
	for i, off := range seen {
		if off != int64(i) {
			t.Fatalf("the three exports have a hole or a duplicate: the message %d is at offset %d", i, off)
		}
	}
	exports := r.v18Audited("messages.export")
	if len(exports) != before+3 {
		t.Errorf("the audit trail holds %d entries messages.export, wanted %d", len(exports), before+3)
	}
	if n := len(r.v18Audited("messages.read")); n != reads {
		t.Errorf("the exports wrote %d entries messages.read, wanted none", n-reads)
	}
	// The entries, the most recent first as the API gives them: the last export ended at the end, the first two at the cap.
	if len(exports) >= 3 {
		stopped := []any{exports[0]["stopped"], exports[1]["stopped"], exports[2]["stopped"]}
		if !slices.Equal(stopped, []any{"end", "cap", "cap"}) && !slices.Equal(stopped, []any{"cap", "cap", "end"}) {
			t.Errorf("the entries messages.export say stopped %v", stopped)
		}
		for _, e := range exports[:3] {
			if n, _ := e["read"].(float64); n != 10000 && n != 5000 {
				t.Errorf("an entry messages.export says read %v: %v", e["read"], e)
			}
		}
	}
	t.Logf("fact: 25,000 messages in one partition, three exports from the offset 0 then from each next: %s; offsets 0 to 24999 with no hole and no duplicate, value and key equal to what was written; the audit trail holds one entry messages.export for each (stopped cap, cap, end) and no entry messages.read for them", strings.Join(told, "; "))
}

// --- a topic with transactions at rest -------------------------------------------------------------------

// v18WriteTx writes in v18-tx two transactions that commit (20 messages each) and, between them, one that
// aborts (10 messages), then nothing: the log ends on the marker of a commit, a silence for a scan that does not
// read the markers. The values tell the transaction (c1-i, abort-i, c2-i). It gives a date after the last write.
// The messages of the aborted transaction are in what Koncierge gives: it reads as a consumer in read_uncommitted
// does (the screen and the export alike), so only the markers are left out.
func (b *ecoBench) v18WriteTx() time.Time {
	cl := b.txClient("v18-tx-1")
	commit, abort := kgo.TryCommit, kgo.TryAbort
	b.writeIn(cl, "v18-tx", 0, "c1", 20, &commit)
	b.writeIn(cl, "v18-tx", 0, "abort", 10, &abort)
	b.writeIn(cl, "v18-tx", 0, "c2", 20, &commit)
	// 40 + 10 messages and three markers. The end of a transaction can return before its marker is written
	// (the transactions of Kafka 4, KIP-890): the end offset reaches 53 a little later.
	n, until := b.total("v18-tx"), time.Now().Add(20*time.Second)
	for n != 53 && time.Now().Before(until) {
		time.Sleep(500 * time.Millisecond)
		n = b.total("v18-tx")
	}
	if n != 53 {
		b.t.Fatalf("v18-tx ends at the offset %d, wanted 53 (50 messages and 3 markers)", n)
	}
	time.Sleep(1500 * time.Millisecond)
	return time.Now()
}

func (r *ecoRun) v18Transactional(after time.Time) {
	t := r.t
	t.Logf("--- the export of a topic whose log ends on a transaction marker")
	var wantOffsets []int64
	var wantValues []string
	for i := range 20 {
		wantOffsets, wantValues = append(wantOffsets, int64(i)), append(wantValues, fmt.Sprintf("c1-%d", i))
	}
	// offset 20 is the marker of the first commit
	for i := range 10 { // 21 to 30: the aborted transaction, shown as read_uncommitted does; 31 is its marker
		wantOffsets, wantValues = append(wantOffsets, int64(21+i)), append(wantValues, fmt.Sprintf("abort-%d", i))
	}
	for i := range 20 {
		wantOffsets, wantValues = append(wantOffsets, int64(32+i)), append(wantValues, fmt.Sprintf("c2-%d", i))
	}
	check := func(what string, p v18Page) {
		t.Helper()
		var values []string
		for _, m := range p.Items {
			values = append(values, m.Value.Text)
		}
		if !slices.Equal(p.offsets(), wantOffsets) || !slices.Equal(values, wantValues) {
			t.Errorf("%s: offsets %v, values %v; wanted the 50 messages of the three transactions without their markers, offsets %v", what, p.offsets(), values, wantOffsets)
		}
	}
	type entry struct {
		Target  string         `json:"target"`
		Details map[string]any `json:"details"`
	}
	audited := func() []map[string]any {
		t.Helper()
		var trail []entry
		r.getJSON("/api/v1/audit?cluster=eco&limit=500", &trail)
		var out []map[string]any
		for _, e := range trail {
			if e.Target == "eco/v18-tx/0" {
				out = append(out, e.Details)
			}
		}
		return out
	}
	var told []string
	for i, until := range []string{"", fmt.Sprint(after.UnixMilli())} {
		query := "offset=0"
		if until != "" {
			query += "&" + v18Query("until", until)
		}
		status, p := r.v18Read("messages/export", "v18-tx", query)
		if status != 200 {
			t.Errorf("export of v18-tx (%s): %d, wanted 200", query, status)
			continue
		}
		check("export of v18-tx ("+query+")", p)
		if p.Stopped != "end" || p.Next != 52 {
			t.Errorf("export of v18-tx (%s): stopped %q, next %d, wanted end, 52", query, p.Stopped, p.Next)
		}
		waitFor(t, fmt.Sprintf("the entry messages.export of the export %d of v18-tx", i+1), 15*time.Second, func() bool { return len(audited()) == i+1 })
		told = append(told, fmt.Sprintf("%d messages, stopped %s, next %d", len(p.Items), p.Stopped, p.Next))
	}
	for i, e := range audited() {
		if e["stopped"] != "end" || e["error"] != nil {
			t.Errorf("the entry %d messages.export of v18-tx says stopped %v, error %v; wanted end and none", i+1, e["stopped"], e["error"])
		}
	}
	status, p := r.v18Read("messages", "v18-tx", "limit=200&offset=0")
	if status != 200 {
		t.Fatalf("messages of v18-tx: %d", status)
	}
	check("messages of v18-tx", p)
	t.Logf("fact: v18-tx, two commits of 20 messages and an abort of 10 between them (offsets 0 to 52, the log ends on a marker): the export from the start gives the 50 messages (the 40 committed and the 10 aborted, read_uncommitted as the screen does) in order, without markers (%s), the same with until after the last write (%s); the audit trail holds an entry messages.export stopped end for each, without error; /messages gives the same 50, stopped %s, next %d", told[0], told[1], p.Stopped, p.Next)
}
