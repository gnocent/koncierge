//go:build bench

package recette

import (
	"bytes"
	"context"
	binenc "encoding/binary"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

// Criteria 5 of the v15 on a real ecosystem (the mini-bench banc-consoles/eco): Koncierge reads
// what a hostile or clumsy producer wrote, without breaking the page.
//   - S14: an Avro message of the wire format whose bytes are corrupt, with a schema identifier that
//     the registry knows, among messages that are fine: the others are read and decoded, the
//     filter goes on past it;
//   - S15: messages of 5 to 8 MiB (message.max.bytes is 16 MiB on the first broker, server.properties),
//     keys of several MiB: read cut at 64 KiB, the size said, the page light, the memory of Koncierge
//     bounded, a search finds what is beyond the cut.
// The oracles are Kafka itself (a client of franz-go that reads the partition) and the producers of the
// registry, which write the messages that are fine. The facts that the run finds out are logged as
// "fact: ..." lines.

const v15AvroSchema = `{"type":"record","name":"Sample","namespace":"eco.v15","fields":[{"name":"id","type":"string"},{"name":"n","type":"int"}]}`

// v15Shown is a key or a value as the API of the messages gives it.
type v15Shown struct {
	Text      string        `json:"text"`
	Format    string        `json:"format"`
	Size      int           `json:"size"`
	Truncated bool          `json:"truncated"`
	Schema    *ecoSchemaRef `json:"schema"`
	Undecoded string        `json:"undecoded"`
}

type v15Message struct {
	Offset int64    `json:"offset"`
	Key    v15Shown `json:"key"`
	Value  v15Shown `json:"value"`
}

type v15Page struct {
	Items   []v15Message `json:"items"`
	Next    int64        `json:"next"`
	Scanned int          `json:"scanned"`
	Stopped string       `json:"stopped"`
}

// page reads a page of a partition through Koncierge, and gives it with the size of its body and the time it took.
func (r *ecoRun) v15Page(topic string, query string) (v15Page, int, time.Duration) {
	r.t.Helper()
	start := time.Now()
	status, raw := r.c.do("GET", r.path(fmt.Sprintf("/topics/%s/messages?partition=0&limit=200&%s", topic, query)), nil)
	took := time.Since(start)
	if status != 200 {
		r.t.Fatalf("messages of %s (%s): %d %.300s", topic, query, status, raw)
	}
	var p v15Page
	if err := json.Unmarshal(raw, &p); err != nil {
		r.t.Fatal(err)
	}
	return p, len(raw), took
}

// v15Pages reads partition 0 of a topic from offset 0 to its end, each page from the next of the one before:
// a page keeps at most 8 MiB read from Kafka (the v26), the first message of a page always given. It gives the
// messages of all the pages, their number, the bytes of their bodies and the time they took; at most n+1 pages.
func (r *ecoRun) v15Pages(topic, query string, n int) (v15Page, int, int, time.Duration) {
	r.t.Helper()
	var all v15Page
	var body int
	var took time.Duration
	for offset, pages := int64(0), 1; ; pages++ {
		q, size, d := r.v15Page(topic, fmt.Sprintf("offset=%d%s", offset, query))
		all.Items, body, took = append(all.Items, q.Items...), body+size, took+d
		if q.Stopped == "end" {
			return all, pages, body, took
		}
		if q.Stopped != "bytes" || q.Next <= offset || pages > n {
			r.t.Fatalf("%s%s, page %d from offset %d: %d messages, stopped %s, next %d", topic, query, pages, offset, len(q.Items), q.Stopped, q.Next)
		}
		offset = q.Next
	}
}

// v15PeakMemory is the peak resident memory of a process, in bytes (VmHWM).
func v15PeakMemory(pid int) int64 {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/status")
	if err != nil {
		return -1
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if f := strings.Fields(line); len(f) >= 2 && f[0] == "VmHWM:" {
			kb, _ := strconv.ParseInt(f[1], 10, 64)
			return kb << 10
		}
	}
	return -1
}

// TestEcosystemHostileMessagesOfTheV15 plays S14 and S15, see the file's comment.
func TestEcosystemHostileMessagesOfTheV15(t *testing.T) {
	b := ecoUp(t)
	t.Logf("fact: image %s, Schema Registry %s, Connect %s", b.image, ecoRegistryVersion(t), ecoConnectVersion(t))
	b.topic("v15-avro", 1)
	b.topic("v15-big", 1)

	s := start(t, "auth:\n  mode: none\n", ecoCluster("eco", "{enabled: true}"))
	c := s.client()
	c.http.Timeout = 2 * time.Minute
	tp := &tap{next: http.DefaultTransport}
	c.http.Transport = tp
	r := &ecoRun{t: t, b: b, s: s, c: c, tap: tp, image: b.image}
	var sum summary
	waitFor(t, "the first reading", 60*time.Second, func() bool {
		return c.get(r.path("/summary"), &sum) == 200 && sum.Counts.Topics >= 2
	})

	id := r.corruptAvro()
	r.messagesOfSeveralMebibytes(s.cmd.Process.Pid, id)
}

// corruptAvro is S14: three good messages written by the producer of the registry, then bytes of the
// wire format that do not fit the schema (its identifier is known), then three good ones.
func (r *ecoRun) corruptAvro() int {
	t, b := r.t, r.b
	t.Logf("--- S14: a corrupt Avro message among others")
	props := map[string]string{"value.schema": v15AvroSchema}
	line := func(i int) string { return fmt.Sprintf(`{"id":"S-%d","n":%d}`, i, i*10) }
	b.registryProduce("kafka-avro-console-producer", "v15-avro", props, line(0), line(1), line(2))
	var latest struct {
		ID int `json:"id"`
	}
	status, raw := ecoHTTP(t, "GET", ecoRegistry+"/subjects/v15-avro-value/versions/latest", "", nil)
	if status != 200 || json.Unmarshal(raw, &latest) != nil || latest.ID == 0 {
		t.Fatalf("the registry has no subject v15-avro-value: %d %s", status, raw)
	}
	id := latest.ID
	// The identifier of the schema, then a length of 2^62 for the string, then a cut.
	wire := []byte{0, byte(id >> 24), byte(id >> 16), byte(id >> 8), byte(id)}
	hostile := [][]byte{
		append(append([]byte{}, wire...), 0xfe, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x01, 'x'), // a string of 2^62 bytes
		append(append([]byte{}, wire...), 0x0a, 'S', '-'),                                                  // a string that is cut
		append(append([]byte{}, wire...), bytes.Repeat([]byte{0xff}, 40)...),                               // a varint that never ends
	}
	for _, h := range hostile {
		if err := b.prod.ProduceSync(context.Background(), &kgo.Record{Topic: "v15-avro", Partition: 0, Value: h}).FirstErr(); err != nil {
			t.Fatal(err)
		}
	}
	b.registryProduce("kafka-avro-console-producer", "v15-avro", props, line(3), line(4), line(5))
	if n := b.total("v15-avro"); n != 9 {
		t.Fatalf("v15-avro holds %d messages, wanted 9", n)
	}

	p, _, took := r.v15Page("v15-avro", "offset=0")
	if len(p.Items) != 9 || p.Stopped != "end" || p.Scanned != 9 {
		t.Fatalf("the page: %d messages, scanned %d, stopped %s", len(p.Items), p.Scanned, p.Stopped)
	}
	good := 0
	for _, m := range p.Items {
		switch {
		case m.Offset < 3 || m.Offset > 5:
			want := int(m.Offset)
			if m.Offset > 5 {
				want = int(m.Offset) - 3
			}
			ecoSameJSON(t, fmt.Sprintf("offset %d", m.Offset), m.Value.Text, line(want))
			if m.Value.Schema == nil || m.Value.Schema.ID != id || m.Value.Undecoded != "" {
				t.Errorf("offset %d: %+v", m.Offset, m.Value)
			}
			good++
		default:
			if m.Value.Schema != nil || m.Value.Format != "binary" || !strings.Contains(m.Value.Undecoded, "do not fit schema") || m.Value.Size != len(hostile[m.Offset-3]) {
				t.Errorf("the corrupt message at offset %d: %+v", m.Offset, m.Value)
			}
		}
	}
	if good != 6 {
		t.Errorf("%d good messages read of 6", good)
	}
	// The filter goes on past the corrupt ones, and finds the good messages on both sides.
	for query, want := range map[string]int{"offset=0&value=S-4": 1, "offset=0&value=S-1": 1, "offset=6&value=S-": 3, "offset=0&value=S-3": 1} {
		if f, _, _ := r.v15Page("v15-avro", query); len(f.Items) != want || f.Stopped != "end" {
			t.Errorf("filter %q: %d messages (stopped %s), wanted %d", query, len(f.Items), f.Stopped, want)
		}
	}
	// What Kafka holds is what was written: the corrupt messages are untouched.
	for i, rec := range b.fetch("v15-avro", 0)[3:6] {
		if !bytes.Equal(rec.Value, hostile[i]) {
			t.Errorf("the corrupt message %d is not what was written", i)
		}
	}
	t.Logf("fact: S14, three corrupt Avro messages (identifier %d known: a string of 2^62 bytes, a string cut, a varint without end) between six good ones: the page of 9 is read in %s, six decoded equal to what the producer of the registry was given, the three others in hexadecimal with the reason (%q); the filters go on past them", id, took.Round(time.Millisecond), p.Items[3].Value.Undecoded)
	return id
}

// messagesOfSeveralMebibytes is S15.
func (r *ecoRun) messagesOfSeveralMebibytes(pid, avroID int) {
	t, b := r.t, r.b
	t.Logf("--- S15: messages of several MiB")
	const mib = 1 << 20
	big, err := kgo.NewClient(kgo.SeedBrokers(ecoBroker), kgo.ClientID("recette-eco-big"), kgo.RecordPartitioner(kgo.ManualPartitioner()),
		kgo.DisableIdempotentWrite(), kgo.ProducerBatchMaxBytes(16*mib), kgo.ProducerBatchCompression(kgo.NoCompression()))
	if err != nil {
		t.Fatal(err)
	}
	defer big.Close()
	rng := rand.New(rand.NewSource(15))
	text := func(n int, tail string) []byte { // text of n bytes that ends with tail
		raw := make([]byte, n-len(tail))
		for i := range raw {
			raw[i] = byte('a' + rng.Intn(26))
		}
		return append(raw, tail...)
	}
	binary := make([]byte, 6*mib)
	rng.Read(binary)
	binary[0] = 0xff // never valid text
	// An Avro message of the wire format whose string is 3 MiB: decoded in full (the reader of the library caps a
	// string at a mebibyte unless told), then cut.
	avroText := text(3*mib, "-AVRO-END-3M")
	avro := []byte{0, byte(avroID >> 24), byte(avroID >> 16), byte(avroID >> 8), byte(avroID)}
	avro = binenc.AppendUvarint(avro, uint64(len(avroText))<<1)
	avro = append(avro, avroText...)
	avro = append(avro, 14) // n = 7
	sent := []struct{ key, value []byte }{
		{[]byte("small-0"), []byte(`{"n":0}`)},
		{text(1*mib, "-KEY-END-1"), append(append([]byte(`{"pad":"`), text(5*mib, "")...), []byte(`","tail":"JSON-END-5M"}`)...)},
		{[]byte("small-2"), []byte(`{"n":2}`)},
		{text(6*mib, "-KEY-END-3"), text(8*mib, "-TEXT-END-8M")},
		{[]byte("small-4"), binary},
		{[]byte("small-5"), []byte(`{"n":5}`)},
		{[]byte("avro-6"), avro},
	}
	for i, m := range sent {
		rec := &kgo.Record{Topic: "v15-big", Partition: 0, Key: m.key, Value: m.value}
		if err := big.ProduceSync(context.Background(), rec).FirstErr(); err != nil {
			t.Fatalf("message %d (%d bytes): %v", i, len(m.value), err)
		}
	}
	before := v15PeakMemory(pid)

	// A page keeps at most 8 MiB read from Kafka (the v26), the first message of a page always given: the
	// 7 messages come in several pages, each followed from the next of the one before.
	p, pages, body, took := r.v15Pages("v15-big", "", len(sent))
	if len(p.Items) != len(sent) || pages < 2 {
		t.Fatalf("the pages: %d messages of %d in %d pages after %s", len(p.Items), len(sent), pages, took)
	}
	t.Logf("the 7 messages in %d pages", pages)
	read := b.fetch("v15-big", 0) // the oracle: what Kafka holds
	for i, m := range p.Items {
		if m.Key.Size != len(sent[i].key) || m.Value.Size != len(sent[i].value) {
			t.Errorf("message %d: size %d/%d, written %d/%d", i, m.Key.Size, m.Value.Size, len(sent[i].key), len(sent[i].value))
		}
		if !bytes.Equal(read[i].Value, sent[i].value) {
			t.Errorf("message %d: Kafka does not hold what was written", i)
		}
		for what, v := range map[string]v15Shown{"key": m.Key, "value": m.Value} {
			if len(v.Text) > 64<<10 || v.Truncated != (v.Size > 64<<10) {
				t.Errorf("message %d %s: %d bytes shown, truncated %v, size %d", i, what, len(v.Text), v.Truncated, v.Size)
			}
		}
	}
	// The cut is the start of what was written, the format is the one of the bytes.
	if v := p.Items[3].Value; v.Format != "text" || v.Text != string(sent[3].value[:64<<10]) {
		t.Errorf("the 8 MiB text: format %s, the first %d bytes differ", v.Format, len(v.Text))
	}
	if v := p.Items[4].Value; v.Format != "binary" || !v.Truncated {
		t.Errorf("the 6 MiB binary: format %s, truncated %v", v.Format, v.Truncated)
	}
	if v := p.Items[1].Value; v.Format != "text" || !strings.HasPrefix(v.Text, `{"pad":"`) {
		t.Errorf("the 5 MiB JSON, cut: format %s", v.Format)
	}
	if v := p.Items[6].Value; v.Schema == nil || v.Schema.ID != avroID || v.Format != "text" || !v.Truncated || !strings.HasPrefix(v.Text, "{\n  \"id\": \"") || v.Undecoded != "" {
		t.Errorf("the Avro message of 3 MiB: schema %+v, format %s, truncated %v, undecoded %q", v.Schema, v.Format, v.Truncated, v.Undecoded)
	}
	if body > 2<<20 {
		t.Errorf("a page of 7 messages (%d MiB read) weighs %d bytes", (len(sent[1].value)+len(sent[3].value)+len(binary)+len(avro)+len(sent[1].key)+len(sent[3].key))/mib, body)
	}
	// What is beyond the cut is searched all the same.
	for query, want := range map[string]int64{"value=JSON-END-5M": 1, "value=TEXT-END-8M": 3, "key=KEY-END-3": 3, "key=KEY-END-1": 1, "value=AVRO-END-3M": 6} {
		f, pages, _, _ := r.v15Pages("v15-big", "&"+query, len(sent))
		if len(f.Items) != 1 || f.Items[0].Offset != want {
			t.Errorf("search %q: %d messages in %d pages, wanted the one at offset %d", query, len(f.Items), pages, want)
		}
	}
	// Twice more, with a filter that reads everything: the memory does not grow with the readings.
	for range 2 {
		r.v15Page("v15-big", "offset=0&value=zzzzzzzzzzzzzzzzzzzz-nowhere")
	}
	after := v15PeakMemory(pid)
	if after > 0 && after > 700*mib {
		t.Errorf("the peak memory of Koncierge is %d MiB", after/mib)
	}
	var sum summary
	if status := r.c.get(r.path("/summary"), &sum); status != 200 {
		t.Errorf("the summary after the readings: %d", status)
	}
	t.Logf("fact: S15, 7 messages (a 5 MiB JSON with a 1 MiB key, an 8 MiB text with a 6 MiB key, 6 MiB of random bytes, an Avro one with a string of 3 MiB) of %d MiB in all: the page is read in %s, %d KiB of body, everything cut at 64 KiB with its size said, the searches find what is beyond the cut; the peak memory of Koncierge goes from %d to %d MiB", (len(sent[1].value)+len(sent[3].value)+len(binary)+len(avro)+len(sent[1].key)+len(sent[3].key))/mib, took.Round(time.Millisecond), body>>10, before/mib, after/mib)
}
