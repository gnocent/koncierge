package clusters

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"koncierge/internal/source"
)

// statsPage is the page of a reading with what it counts.
type statsPage struct {
	Items        []messageOut  `json:"items"`
	Scanned      int           `json:"scanned"`
	ReadAt       int64         `json:"read_at"`
	ScannedFirst int64         `json:"scanned_first"`
	ScannedLast  int64         `json:"scanned_last"`
	Stats        *readStatsOut `json:"stats"`
}

// sizedRecord is a record whose value (null when n is 0) weighs n bytes, with the key "k" (1 byte): the message weighs n+1.
func sizedRecord(off int64, ts int64, n int, header ...byte) source.Record {
	rec := source.Record{Partition: 2, Offset: off, Timestamp: ts, Key: []byte("k")}
	if n > 0 {
		rec.Value = append(append([]byte{}, header...), []byte(strings.Repeat("x", n-len(header)))...)
	}
	return rec
}

// A reading counts the sizes, the schemas and the dates of every message it judged, not of those it kept: the slices are exact,
// the median and the 99th percentile are told to the bin, the schemas are read in the header as Kafka gave it, and the dates are the
// oldest and the newest of the messages judged, whatever their order.
func TestReadStats(t *testing.T) {
	r := newRig(t)
	r.run(2)
	sizes := []int{100, 100, 100, 1500, 3000, 3000, 20 << 10, 100 << 10, 300 << 10, 0}
	recs := make([]source.Record, len(sizes))
	for i, n := range sizes {
		recs[i] = sizedRecord(int64(i), 5000-int64(i)*10, n)
	}
	// Two schemas in the header, and one date out of order.
	recs[0].Value = append([]byte{0, 0, 0, 0, 7}, recs[0].Value[5:]...)
	recs[1].Value = append([]byte{0, 0, 0, 0, 7}, recs[1].Value[5:]...)
	recs[4].Value = append([]byte{0, 0, 0, 0, 9}, recs[4].Value[5:]...)
	recs[3].Timestamp = 9000
	r.c.src = &batchSource{Source: r.c.src, recs: recs, waitAt: -1}

	var p statsPage
	where := url.QueryEscape(`{"and":[{"on":"message","op":"size_ge","value":"100000"}]}`)
	if status := r.get(ordersMessages+"&offset=0&where="+where, &p); status != 200 || len(p.Items) != 2 || p.Scanned != len(sizes) {
		t.Fatalf("the reading: %d, %d messages kept, %d judged", status, len(p.Items), p.Scanned)
	}
	if p.Stats == nil || p.ReadAt == 0 {
		t.Fatalf("no stats: %+v", p)
	}
	sz := p.Stats.Sizes
	total := int64(0)
	for _, n := range sizes {
		total += int64(n + 1)
	}
	if sz.Count != len(sizes) || sz.Total != total || sz.Max != 300<<10+1 || sz.Mean != int(total/int64(len(sizes))) {
		t.Errorf("sizes: %+v", sz)
	}
	// 100+1 x3 and the null one (1 byte): under 1 KiB; 1500: 1-2; 3000 x2: 2-4; none in 4-16; 20 KiB: 16-64; 100 KiB: 64-256; 300 KiB: 256 and more.
	if fmt.Sprint(sz.Buckets) != "[4 1 2 0 1 1 1]" {
		t.Errorf("buckets: %v", sz.Buckets)
	}
	// The 5th of 10 (the median) is the 1,501-byte message, the 99th percentile is the greatest.
	if sz.Median < 1400 || sz.Median > 1600 || sz.P99 < 280<<10 || sz.P99 > 300<<10+1 {
		t.Errorf("median %d, p99 %d", sz.Median, sz.P99)
	}
	if p.ScannedFirst != 5000-90 || p.ScannedLast != 9000 {
		t.Errorf("dates: %d to %d, want %d to 9000", p.ScannedFirst, p.ScannedLast, 5000-90)
	}
	sc := p.Stats.Schemas
	if sc == nil || len(sc.IDs) != 2 || sc.IDs[0] != (schemaCount{7, 2}) || sc.IDs[1] != (schemaCount{9, 1}) || sc.None != len(sizes)-3 {
		t.Errorf("schemas: %+v", sc)
	}
	if p.Stats.SchemasMasked {
		t.Errorf("schemas masked on a topic with no rule")
	}

	// A bare reading carries none of it.
	var raw map[string]json.RawMessage
	if status := r.get(ordersMessages+"&around=3&before=1&after=1&bare=true", &raw); status != 200 {
		t.Fatalf("bare: %d", status)
	}
	for _, k := range []string{"stats", "read_at", "scanned_first", "scanned_last"} {
		if _, ok := raw[k]; ok {
			t.Errorf("a bare reading carries %s", k)
		}
	}
}

// The sketch of sizes tells the median and the 99th percentile to the bin, from one byte to the largest messages, and puts every
// size in the slice of the histogram it belongs to.
func TestSizeSketch(t *testing.T) {
	for _, size := range []int{0, 1, 2, 3, 7, 8, 9, 100, 1023, 1024, 1025, 2047, 2048, 4095, 4096, 16383, 16384, 1 << 20, 1<<30 + 12345} {
		bin := sizeBin(size)
		lo, hi := binLow(bin), binHigh(bin, 1<<62)+1
		if size < lo || size >= hi {
			t.Errorf("size %d: bin %d holds %d to %d", size, bin, lo, hi)
		}
		if size >= 8 && bin > 0 && hi-lo > size/8+1 {
			t.Errorf("size %d: bin %d is wide (%d to %d)", size, bin, lo, hi)
		}
	}
	s := newReadStats(nil)
	for i := 1; i <= 1000; i++ {
		s.add(source.Record{}, i*100)
	}
	for q, want := range map[float64]int{0.5: 50_000, 0.99: 99_000} {
		if got := s.quantile(q); got < want*93/100 || got > want*107/100 {
			t.Errorf("quantile %v: %d, want about %d", q, got, want)
		}
	}
}

// A rule of the masking that aims at the value for the caller: the count of its schemas is not given (it would tell what the
// masking hides), and the page says why; the sizes stay. An exempted account has both.
func TestReadStatsMasked(t *testing.T) {
	m := newMaskRig(t)
	first := m.produce("audit-log", "k1", []byte(`{"id":"X1","customer":{"email":"zorglub@example.com"}}`))
	m.produce("audit-log", "k2", m.encode("orders", `{"id":"X2","customer":{"email":"a@b.c","name":"D"}}`))
	read := func(p *person) statsPage {
		status, out := p.do("GET", fmt.Sprintf("/api/v1/clusters/demo/topics/audit-log/messages?partition=0&offset=%d&limit=50", first), nil)
		if status != 200 {
			t.Fatalf("%d %s", status, out)
		}
		var page statsPage
		if err := json.Unmarshal([]byte(out), &page); err != nil {
			t.Fatal(err)
		}
		return page
	}
	a, c := read(m.alice), read(m.carol)
	if a.Stats == nil || a.Stats.Schemas != nil || !a.Stats.SchemasMasked || a.Stats.Sizes.Count != 2 {
		t.Errorf("alice: %+v", a.Stats)
	}
	if c.Stats == nil || c.Stats.Schemas == nil || c.Stats.SchemasMasked || len(c.Stats.Schemas.IDs) != 1 || c.Stats.Schemas.None != 1 {
		t.Errorf("carol: %+v", c.Stats)
	}
	if a.Stats.Sizes.Total != c.Stats.Sizes.Total {
		t.Errorf("sizes differ with the masking: %d and %d", a.Stats.Sizes.Total, c.Stats.Sizes.Total)
	}
}
