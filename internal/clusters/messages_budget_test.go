package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/registry/fake"
	"koncierge/internal/source"
)

// batchSource serves a partition as the real client does: a whole batch goes to the
// callback without a look at the context. Its first Scan, when waitAt is not negative,
// waits for the end of the context of the page at the record of that offset: the budget
// of a page that falls in the middle of a batch.
type batchSource struct {
	source.Source
	recs   []source.Record
	waitAt int64
	scans  atomic.Int32
}

func (s *batchSource) Scan(ctx context.Context, _ string, _ int32, from int64, fn func(source.Record) bool) error {
	first := s.scans.Add(1) == 1
	for _, rec := range s.recs[min(from, int64(len(s.recs))):] {
		if first && rec.Offset == s.waitAt {
			<-ctx.Done()
		}
		if !fn(rec) {
			return nil
		}
	}
	return nil
}

// A budget that falls in the middle of a batch judges no message after it: the page stops
// at the message that came next, and the pages that follow lose none. The values are
// written for the registry, which cannot decode under a context that has ended, and the
// filter on a field must not take that for a message that is not JSON.
func TestABudgetThatFallsMidBatchLosesNoMatchingMessage(t *testing.T) {
	r := rigWith(t, decodedSim)
	r.run(2)
	enc, reg := encoder(t)
	const n, fall = 40, 15
	recs := make([]source.Record, n)
	for i := range recs {
		val, err := enc.Encode(r.ctx, reg.ID("orders-value", 2), fmt.Appendf(nil, `{"id":"O%d","customer":"C1","amount":%d,"currency":"EUR"}`, i, i))
		if err != nil {
			t.Fatal(err)
		}
		recs[i] = source.Record{Partition: 2, Offset: int64(i), Timestamp: 1000 + int64(i), Key: []byte("k"), Value: val}
	}
	src := &batchSource{Source: r.c.src, recs: recs, waitAt: -1}
	r.c.src = src
	h := &handlers{}
	want, err := readFilters(url.Values{"field": {"currency=eur"}})
	if err != nil {
		t.Fatal(err)
	}
	read := func(ctx context.Context, from int64) pageRead {
		t.Helper()
		res, err := h.readPage(ctx, r.c, pageSpec{topic: "orders", partition: 2, from: from, want: want, limit: maxMessages})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	offsets := func(items []messageOut) (out []int64) {
		for _, m := range items {
			out = append(out, m.Offset)
		}
		return out
	}

	// Without a budget: every message matches.
	whole := read(context.Background(), 0)
	if len(whole.items) != n || whole.notJSON != 0 || whole.stopped != "end" {
		t.Fatalf("without budget: %d messages, not_json %d, %s", len(whole.items), whole.notJSON, whole.stopped)
	}

	// The same, in pages of a budget that falls at the message `fall` of the first.
	src.scans.Store(0)
	src.waitAt = fall
	var got []int64
	next, notJSON, stops := int64(0), 0, []string{}
	for range 10 {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		res := read(ctx, next)
		cancel()
		got = append(got, offsets(res.items)...)
		next, notJSON = res.next, notJSON+res.notJSON
		stops = append(stops, fmt.Sprintf("%s@%d", res.stopped, res.next))
		if res.stopped == "end" {
			break
		}
	}
	if notJSON != 0 {
		t.Errorf("%d messages counted as not JSON", notJSON)
	}
	if !slices.Equal(got, offsets(whole.items)) {
		t.Errorf("the pages gave %v, the reading without budget %v (stops %v)", got, offsets(whole.items), stops)
	}
	if want := fmt.Sprintf("time@%d", fall); len(stops) < 2 || stops[0] != want {
		t.Errorf("the page whose budget fell stops %v, want %s first", stops, want)
	}
}

// A message that the registry cannot decode for now (it does not answer) is no message that
// is not JSON: a filter on a field cannot judge it, it is not counted as such and not dropped
// in silence, it is shown as what it is, with the reason.
func TestAFieldFilterDoesNotDropWhatTheRegistryCannotDecodeForNow(t *testing.T) {
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()
	r := rigWith(t, fmt.Sprintf("clusters:\n  - id: demo\n    sim: small\n    schema_registry: {urls: ['%s']}\n", down.URL))
	r.run(2)
	enc, reg := encoder(t)
	good, err := enc.Encode(r.ctx, reg.ID("orders-value", 2), []byte(`{"id":"O1","customer":"C1","amount":1,"currency":"EUR"}`))
	if err != nil {
		t.Fatal(err)
	}
	first := r.produce("orders", 1, "a", good)
	r.produce("orders", 1, "b", []byte(`{"currency":"usd"}`))
	r.produce("orders", 1, "c", []byte(`just text`))
	r.produce("orders", 1, "d", good)
	var p struct {
		pageOut
		NotJSON *int `json:"not_json"`
	}
	path := fmt.Sprintf("/api/v1/clusters/demo/topics/orders/messages?partition=1&offset=%d&field=currency=eur", first)
	if status := r.get(path, &p); status != 200 {
		t.Fatalf("%d", status)
	}
	var kept []string
	for _, m := range p.Items {
		kept = append(kept, m.Key.Text)
		if m.Value.Undecoded == "" {
			t.Errorf("%s kept without being undecoded: %+v", m.Key.Text, m.Value)
		}
	}
	// a and d cannot be judged: shown; b is JSON without the text; c is not JSON.
	if !slices.Equal(kept, []string{"a", "d"}) || p.NotJSON == nil || *p.NotJSON != 1 {
		t.Errorf("kept %v, not_json %v", kept, p.NotJSON)
	}
}

// listing is a source that tells where a partition ends and, past a silence, what is left
// of the log, as a topic with transactions does: the markers of the transactions are
// not given to a scan in read_uncommitted, so that a log that ends on one ends on a silence.
type listing struct {
	source.Source
	given  int64 // the messages the scan gives: offsets 0 to given-1, then a silence
	end    int64 // the end offset of the log
	stable int64 // its last stable offset
	// left is what a scan in read_committed gives from where the scan went silent.
	left  []source.Record
	scans atomic.Int32
}

func (s *listing) Scan(_ context.Context, _ string, _ int32, from int64, fn func(source.Record) bool) error {
	s.scans.Add(1)
	for o := from; o < s.given; o++ {
		if !fn(source.Record{Offset: o, Timestamp: 1000 + o, Value: []byte("m")}) {
			return nil
		}
	}
	if from < s.end {
		return kafkaclient.ErrScanIdle
	}
	return nil
}

func (s *listing) Offsets(_ context.Context, topics []string, _ []string) (*source.OffsetsSample, error) {
	return &source.OffsetsSample{End: map[string]map[int32]int64{topics[0]: {2: s.end}}}, nil
}

func (s *listing) StableOffsets(context.Context, string) (start, stable map[int32]int64, err error) {
	return map[int32]int64{2: 0}, map[int32]int64{2: s.stable}, nil
}

func (s *listing) ScanCommittedTo(_ context.Context, _ string, _ int32, from, stable int64, fn func(source.Record) bool) error {
	for _, rec := range s.left {
		if rec.Offset >= from && rec.Offset < stable && !fn(rec) {
			return nil
		}
	}
	return nil
}

func marker(offset int64) source.Record { return source.Record{Offset: offset, Control: true} }

// A log that ends on the marker of a transaction ends on a silence: the export of the
// topic at rest gives it whole and says the end, whatever the marker is followed by nothing;
// a silence before the end, whatever it looks like, is still a 502.
func TestExportOfALogThatEndsOnASilenceIsTheEndOnlyAtTheEnd(t *testing.T) {
	r := newRig(t)
	r.run(2)
	real := r.c.src
	cases := []struct {
		name    string
		src     *listing
		stopped string // "" is a 502
		items   int
		next    int64
	}{
		{"a marker ends the log", &listing{given: 5, end: 6, stable: 6, left: []source.Record{marker(5)}}, "end", 5, 5},
		{"two markers end it", &listing{given: 5, end: 7, stable: 7, left: []source.Record{marker(5), marker(6)}}, "end", 5, 5},
		{"a message is missing before the marker", &listing{given: 5, end: 7, stable: 7, left: []source.Record{{Offset: 5, Value: []byte("m")}, marker(6)}}, "", 5, 5},
		{"the last message is missing", &listing{given: 5, end: 6, stable: 6, left: []source.Record{{Offset: 5, Value: []byte("m")}}}, "", 5, 5},
		{"nothing says what is left", &listing{given: 5, end: 9, stable: 9}, "", 5, 5},
		{"a transaction is still open", &listing{given: 5, end: 8, stable: 5, left: []source.Record{marker(5)}}, "", 5, 5},
	}
	for _, c := range cases {
		r.c.src = c.src
		c.src.Source = real
		var out rawPage
		status, body := r.rawGet(ordersExport)
		_ = json.Unmarshal(body, &out)
		if c.stopped == "" {
			if status != 502 || !strings.Contains(string(body), "cluster_unreachable") || strings.Contains(string(body), `"items"`) {
				t.Errorf("%s: %d %s", c.name, status, body)
			}
			continue
		}
		if status != 200 || out.Stopped != c.stopped || len(out.Items) != c.items || out.Next != c.next {
			t.Errorf("%s: %d %s, %d messages, next %d: %s", c.name, status, out.Stopped, len(out.Items), out.Next, body)
		}
	}
	entries := exportAudits(t, r.server.Store(), "messages.export") // the latest first
	if len(entries) != len(cases) {
		t.Fatalf("%d entries, want %d", len(entries), len(cases))
	}
	for i, c := range cases {
		d := detailsOf(t, entries[len(cases)-1-i])
		want := c.stopped
		if want == "" {
			want = "error"
		}
		if d["stopped"] != want || d["read"] != float64(c.items) || d["next"] != float64(c.next) {
			t.Errorf("%s: audit %v", c.name, d)
		}
		if _, has := d["error"]; has != (c.stopped == "") {
			t.Errorf("%s: error in the audit: %v", c.name, d["error"])
		}
	}
	// The page of /messages does not change: it says the silence.
	r.c.src = cases[0].src
	var page pageOut
	if status := r.get(ordersPages, &page); status != 200 || page.Stopped != "idle" || len(page.Items) != 5 {
		t.Errorf("page: %d %s %d messages", status, page.Stopped, len(page.Items))
	}
}

// countedStream is a stream whose first Scan ends on its budget of time after n messages, as
// a page does that the clock cuts, and that counts its scans.
type countedStream struct {
	stream
	cut   int // the messages of the first scan
	scans atomic.Int32
}

func (s *countedStream) Scan(ctx context.Context, topic string, partition int32, from int64, fn func(source.Record) bool) error {
	if s.scans.Add(1) > 1 {
		return s.stream.Scan(ctx, topic, partition, from, fn)
	}
	val := []byte(strings.Repeat("m", max(s.size, 1)))
	for o := from; o < from+int64(s.cut); o++ {
		if !fn(source.Record{Offset: o, Timestamp: 1000 + o, Value: val}) {
			return nil
		}
	}
	return context.DeadlineExceeded
}

// The page that crosses the 50 MiB ends on its budget of time before it meets another
// message: the export stops there, says cap, and reads no more, the pages after it having
// no byte left to count with.
func TestExportThatCrossesTheCapOnABudgetStopsThere(t *testing.T) {
	r := newRig(t)
	r.run(2)
	real := r.c.src
	// How many messages of 100 KiB cross the cap: what an export that reads without limit says.
	r.c.src = stream{real, 5000, 100 << 10}
	var ref struct {
		Items   []json.RawMessage `json:"items"`
		Stopped string            `json:"stopped"`
	}
	if status := r.get(ordersExport, &ref); status != 200 || ref.Stopped != "cap" || len(ref.Items) < 700 {
		t.Fatalf("reference: %d %s %d", status, ref.Stopped, len(ref.Items))
	}
	cut := len(ref.Items)

	src := &countedStream{stream: stream{real, 5000, 100 << 10}, cut: cut}
	r.c.src = src
	var out rawPage
	if status := r.get(ordersExport, &out); status != 200 || out.Stopped != "cap" || len(out.Items) != cut || out.Next != int64(cut) {
		t.Fatalf("%d %s, %d messages, next %d, want cap with %d", status, out.Stopped, len(out.Items), out.Next, cut)
	}
	if n := src.scans.Load(); n != 1 {
		t.Errorf("%d scans, the export read again after the cap", n)
	}
	entries := exportAudits(t, r.server.Store(), "messages.export")
	if d := detailsOf(t, entries[0]); d["stopped"] != "cap" || d["read"] != float64(cut) {
		t.Errorf("audit: %v", d)
	}
}

// A budget that falls while a message is judged (the registry was still being asked for its
// schema) does not drop it on the bytes it could not decode: the page ends on it, and the next
// one begins with it. The filter on a text of the value had that hole before the filter on a field.
func TestABudgetThatFallsWhileAMessageIsJudgedGivesItBack(t *testing.T) {
	reg := fake.Demo()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if strings.HasPrefix(req.URL.Path, "/schemas/ids/") {
			<-req.Context().Done() // never answers in time
			return
		}
		reg.ServeHTTP(w, req)
	}))
	t.Cleanup(srv.Close)
	r := rigWith(t, fmt.Sprintf("clusters:\n  - id: demo\n    sim: small\n    schema_registry: {urls: ['%s']}\n", srv.URL))
	r.run(2)
	enc, _ := encoder(t)
	val, err := enc.Encode(r.ctx, reg.ID("orders-value", 2), []byte(`{"id":"O1","customer":"C1","amount":1,"currency":"EUR"}`))
	if err != nil {
		t.Fatal(err)
	}
	recs := []source.Record{{Partition: 2, Offset: 0, Value: val}, {Partition: 2, Offset: 1, Value: val}}
	r.c.src = &batchSource{Source: r.c.src, recs: recs, waitAt: -1}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	res, err := (&handlers{}).readPage(ctx, r.c, pageSpec{topic: "orders", partition: 2, want: filters{value: `"currency": "eur"`}, limit: maxMessages})
	if err != nil {
		t.Fatal(err)
	}
	if res.stopped != "time" || res.next != 0 || res.scanned != 0 || len(res.items) != 0 {
		t.Errorf("%s, next %d, scanned %d, %d messages: the first message is given back to the next page", res.stopped, res.next, res.scanned, len(res.items))
	}
}

// With no filter, a budget that falls while a message is decoded does not give it back: a registry that stays mute
// would give it back at every page, with the same next, and the reader would turn in a loop. It is shown undecoded,
// and the page ends after it. (With a filter the message is judged, and given back: see the test above.)
func TestABudgetThatFallsWhileAMessageIsDecodedWithNoFilterShowsItUndecoded(t *testing.T) {
	reg := fake.Demo()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if strings.HasPrefix(req.URL.Path, "/schemas/ids/") {
			<-req.Context().Done() // never answers in time
			return
		}
		reg.ServeHTTP(w, req)
	}))
	t.Cleanup(srv.Close)
	r := rigWith(t, fmt.Sprintf("clusters:\n  - id: demo\n    sim: small\n    schema_registry: {urls: ['%s']}\n", srv.URL))
	r.run(2)
	enc, _ := encoder(t)
	val, err := enc.Encode(r.ctx, reg.ID("orders-value", 2), []byte(`{"id":"O1","customer":"C1","amount":1,"currency":"EUR"}`))
	if err != nil {
		t.Fatal(err)
	}
	recs := []source.Record{{Partition: 2, Offset: 0, Value: val}, {Partition: 2, Offset: 1, Value: val}}
	r.c.src = &batchSource{Source: r.c.src, recs: recs, waitAt: -1}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	res, err := (&handlers{}).readPage(ctx, r.c, pageSpec{topic: "orders", partition: 2, limit: maxMessages})
	if err != nil {
		t.Fatal(err)
	}
	if res.stopped != "time" || res.next != 1 || res.scanned != 1 || len(res.items) != 1 {
		t.Errorf("%s, next %d, scanned %d, %d messages: the first message is shown undecoded and the next page begins after it",
			res.stopped, res.next, res.scanned, len(res.items))
	}
}
