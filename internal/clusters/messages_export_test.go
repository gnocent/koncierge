package clusters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

const (
	ordersExport = "/api/v1/clusters/demo/topics/orders/messages/export?partition=2"
	ordersPages  = "/api/v1/clusters/demo/topics/orders/messages?partition=2"
)

// rawPage is a page whose messages are kept as written, to compare two readings byte for byte.
type rawPage struct {
	Items   []json.RawMessage `json:"items"`
	From    int64             `json:"from"`
	Next    int64             `json:"next"`
	Scanned int               `json:"scanned"`
	Stopped string            `json:"stopped"`
	NotJSON *int              `json:"not_json"`
}

// stream is a partition of n messages that a source gives in place of the real one:
// the offsets 0 to n-1, each a value of size bytes.
type stream struct {
	source.Source
	n, size int
}

func (s stream) Scan(ctx context.Context, _ string, _ int32, from int64, fn func(source.Record) bool) error {
	val := []byte(strings.Repeat("m", max(s.size, 1)))
	for o := from; o < int64(s.n); o++ {
		if !fn(source.Record{Offset: o, Timestamp: 1000 + o, Value: val}) {
			return nil
		}
	}
	return nil
}

// valueStream is a partition of n messages that all have the value val.
type valueStream struct {
	source.Source
	n   int
	val []byte
}

func (s valueStream) Scan(ctx context.Context, _ string, _ int32, from int64, fn func(source.Record) bool) error {
	for o := from; o < int64(s.n); o++ {
		if !fn(source.Record{Offset: o, Timestamp: 1000 + o, Value: s.val}) {
			return nil
		}
	}
	return nil
}

// exportAudits gives the entries of the audit trail of an action, the latest first.
func exportAudits(t *testing.T, st *store.Store, action string) []store.AuditEntry {
	t.Helper()
	entries, err := st.Audits(context.Background(), 200, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []store.AuditEntry
	for _, e := range entries {
		if e.Action == action {
			out = append(out, e)
		}
	}
	return out
}

func detailsOf(t *testing.T, e store.AuditEntry) map[string]any {
	t.Helper()
	var d map[string]any
	if err := json.Unmarshal(e.Details, &d); err != nil {
		t.Fatalf("details %s: %v", e.Details, err)
	}
	return d
}

// sameWithoutRaw says whether two messages are the same once the RAW view, the cells of the table and the shape of each are left
// out: the export carries none of them (the file takes the value).
func sameWithoutRaw(t *testing.T, a, b json.RawMessage) bool {
	t.Helper()
	var ma, mb map[string]any
	if json.Unmarshal(a, &ma) != nil || json.Unmarshal(b, &mb) != nil {
		t.Fatalf("not a message: %s %s", a, b)
	}
	for _, k := range []string{"raw", "cells", "shape", "shape_masked"} {
		delete(ma, k)
		delete(mb, k)
	}
	return reflect.DeepEqual(ma, mb)
}

// An export of a window is what the pages of /messages give one after the other,
// from the first to the end of the log, and it takes the same filters; it leaves one
// entry of the audit trail, and none of a reading.
func TestExportIsThePagesOneAfterTheOther(t *testing.T) {
	r := newRig(t)
	r.run(2)
	for _, query := range []string{"", "&value=paid"} {
		var want []json.RawMessage
		var from, next int64
		scanned, pages, stopped := 0, 0, ""
		at := int64(100)
		for stopped == "" || stopped == "limit" {
			var p rawPage
			if status := r.get(fmt.Sprintf("%s%s&limit=20&offset=%d", ordersPages, query, at), &p); status != 200 {
				t.Fatalf("page: %d", status)
			}
			if pages == 0 {
				from = p.From
			}
			want = append(want, p.Items...)
			scanned += p.Scanned
			at, next, stopped = p.Next, p.Next, p.Stopped
			pages++
		}
		if stopped != "end" || pages < 3 || len(want) < 3 {
			t.Fatalf("%s: the pages end on %s with %d messages", query, stopped, len(want))
		}
		var got rawPage
		if status := r.get(ordersExport+"&offset=100"+query, &got); status != 200 {
			t.Fatalf("export: %d", status)
		}
		if got.Stopped != "end" || got.From != from || got.Next != next || got.Scanned != scanned || got.NotJSON != nil {
			t.Errorf("%s: export %s from %d next %d scanned %d, pages from %d next %d scanned %d", query, got.Stopped, got.From, got.Next, got.Scanned, from, next, scanned)
		}
		if len(got.Items) != len(want) {
			t.Fatalf("%s: export %d messages, pages %d", query, len(got.Items), len(want))
		}
		for i := range want {
			// The pages carry the RAW view and the cells of a message, which the export leaves out (26-2, 26-R2): all the rest is the same.
			if !sameWithoutRaw(t, got.Items[i], want[i]) {
				t.Fatalf("%s: message %d differs:\n%s\n%s", query, i, got.Items[i], want[i])
			}
		}
	}
	if n := len(exportAudits(t, r.server.Store(), "messages.export")); n != 2 {
		t.Errorf("%d exports in the audit trail, want 2", n)
	}

	// The bound until and the window: the export stops where the pages stop.
	var all pageOut
	r.get(ordersPages+"&offset=100&limit=200", &all)
	bound := all.Items[150].Timestamp
	var win rawPage
	if status := r.get(fmt.Sprintf("%s&offset=100&until=%d&field=currency", ordersExport, bound), &win); status != 200 || win.Stopped != "until" || win.NotJSON == nil {
		t.Fatalf("window: %d %s", status, win.Stopped)
	}
	if first := firstAt(all.Items, bound); win.Next != first {
		t.Errorf("window next %d, want %d", win.Next, first)
	}
}

// Masked for an account that is not exempted, in the clear for one that is; one entry
// of the audit trail for each export, with the account, and none of a reading.
func TestExportMasksAndIsAudited(t *testing.T) {
	m := newMaskRig(t)
	first := m.produce("audit-log", "k", []byte(customerJSON))
	m.produce("audit-log", "k2", []byte(customerJSON))
	path := fmt.Sprintf("/api/v1/clusters/demo/topics/audit-log/messages/export?partition=0&offset=%d", first)
	read := func(p *person) rawPage {
		status, body := p.do("GET", path, nil)
		if status != 200 {
			t.Fatalf("export: %d %s", status, body)
		}
		var out rawPage
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	alice, carol := read(m.alice), read(m.carol)
	if len(alice.Items) != 2 || len(carol.Items) != 2 {
		t.Fatalf("alice %d, carol %d messages", len(alice.Items), len(carol.Items))
	}
	for _, it := range alice.Items {
		if strings.Contains(string(it), "zorglub@example.com") || !strings.Contains(string(it), `"masked"`) {
			t.Errorf("alice reads %s", it)
		}
	}
	for _, it := range carol.Items {
		if !strings.Contains(string(it), "zorglub@example.com") || strings.Contains(string(it), `"masked"`) {
			t.Errorf("carol reads %s", it)
		}
	}
	// What the pages say, the export says.
	if want := m.page(m.alice, "audit-log", first, ""); len(want) != 2 || want[1].Key.Text != "k2" {
		t.Fatalf("pages: %+v", want)
	}
	// Only the readings of the pages count as readings.
	entries := exportAudits(t, m.server.Store(), "messages.export")
	if len(entries) != 2 {
		t.Fatalf("%d exports in the audit trail, want 2", len(entries))
	}
	byActor := map[string]map[string]any{}
	for _, e := range entries {
		if e.Target != "demo/audit-log/0" {
			t.Errorf("target %s", e.Target)
		}
		byActor[e.Actor] = detailsOf(t, e)
	}
	for actor, masked := range map[string]bool{"alice": true, "carol": false} {
		d := byActor[actor]
		if d == nil || d["masked"] != masked || d["read"] != float64(2) || d["stopped"] != "end" || d["from"] != float64(first) || d["scanned"] == nil {
			t.Errorf("%s: %v", actor, d)
		}
	}
	if n := len(exportAudits(t, m.server.Store(), "messages.read")); n != 1 { // the one of m.page
		t.Errorf("%d readings in the audit trail, want the one of the page", n)
	}
	// A reader of the cluster may not export; a bad request exports nothing.
	if status, _ := m.rita.do("GET", path, nil); status != 403 {
		t.Errorf("reader: %d", status)
	}
	if status, _ := m.alice.do("GET", strings.Replace(path, "partition=0", "partition=x", 1), nil); status != 400 {
		t.Errorf("partition x: %d", status)
	}
	if status, _ := m.alice.do("GET", path+"&field=", nil); status != 400 {
		t.Errorf("empty field: %d", status)
	}
	if n := len(exportAudits(t, m.server.Store(), "messages.export")); n != 2 {
		t.Errorf("%d exports in the audit trail after the refusals, want 2", n)
	}
}

// The export stops at 10,000 messages, or at 50 MiB of answer, and says cap; next is
// where to go on. A log that ends at the bound is end. A page that ends on its budget
// of messages scanned does not end the export.
func TestExportCaps(t *testing.T) {
	r := newRig(t)
	r.run(2)
	real := r.c.src
	var out rawPage

	r.c.src = stream{real, exportMessages + 50, 1}
	if status := r.get(ordersExport, &out); status != 200 || out.Stopped != "cap" || len(out.Items) != exportMessages || out.Next != exportMessages || out.From != 0 {
		t.Fatalf("messages: %d %s %d next %d", status, out.Stopped, len(out.Items), out.Next)
	}
	// The export that goes on from next gives the rest.
	if status := r.get(ordersExport+fmt.Sprintf("&offset=%d", out.Next), &out); status != 200 || out.Stopped != "end" || len(out.Items) != 50 {
		t.Fatalf("rest: %d %s %d", status, out.Stopped, len(out.Items))
	}
	// Exactly the bound, with nothing after it: the log ended.
	r.c.src = stream{real, exportMessages, 1}
	if status := r.get(ordersExport, &out); status != 200 || out.Stopped != "end" || len(out.Items) != exportMessages {
		t.Fatalf("exact: %d %s %d", status, out.Stopped, len(out.Items))
	}
	entries := exportAudits(t, r.server.Store(), "messages.export")
	if len(entries) != 3 {
		t.Fatalf("%d entries, want 3", len(entries))
	}
	if d := detailsOf(t, entries[2]); d["stopped"] != "cap" || d["read"] != float64(exportMessages) || d["next"] != float64(exportMessages) {
		t.Errorf("audit of the first: %v", d)
	}

	// Past 50 MiB: each message is about 64 KiB once shown.
	r.c.src = stream{real, 5000, 100 << 10}
	status, body := r.rawGet(ordersExport)
	if status != 200 {
		t.Fatalf("bytes: %d", status)
	}
	var big struct {
		Items   []json.RawMessage `json:"items"`
		Next    int64             `json:"next"`
		Stopped string            `json:"stopped"`
	}
	if err := json.Unmarshal(body, &big); err != nil {
		t.Fatal(err)
	}
	if big.Stopped != "cap" || len(big.Items) >= 5000 || len(big.Items) < 700 || big.Next != int64(len(big.Items)) {
		t.Fatalf("bytes: %s, %d messages, next %d", big.Stopped, len(big.Items), big.Next)
	}
	if len(body) < exportBytes || len(body) > exportBytes+200<<10 {
		t.Errorf("answer of %d bytes, the cap is %d", len(body), exportBytes)
	}

	// A filter that keeps nothing goes past the budget of 200,000 messages scanned of a page.
	r.c.src = stream{real, maxScanned + 30_000, 1}
	if status := r.get(ordersExport+"&value=zzz", &out); status != 200 || out.Stopped != "end" || len(out.Items) != 0 || out.Scanned != maxScanned+30_000 || out.Next != maxScanned+30_000 {
		t.Fatalf("scan: %d %s scanned %d next %d", status, out.Stopped, out.Scanned, out.Next)
	}
}

// A cluster that goes silent or is lost on the way is a 502, never a partial export
// given as whole; the entry of the audit trail says the failure.
func TestExportThatBreaksIsAnError(t *testing.T) {
	r := newRig(t)
	r.run(2)
	real := r.c.src
	lost := fmt.Errorf("%w: connection reset", kafkaclient.ErrUnreachable)
	cases := []struct {
		name string
		src  source.Source
		read float64 // what was read before it broke
		said string  // what the entry says of the failure
	}{
		{"lost at once", cutScan{real, 0, lost}, 0, "connection reset"},
		{"lost after three", cutScan{real, 3, lost}, 3, "connection reset"},
		{"silent", cutScan{real, 3, kafkaclient.ErrScanIdle}, 3, "silent"},
		{"failed", cutScan{real, 3, errors.New("boom")}, 3, "boom"},
	}
	for _, c := range cases {
		r.c.src = c.src
		status, body := r.rawGet(ordersExport)
		if status != 502 || !strings.Contains(string(body), "cluster_unreachable") || strings.Contains(string(body), `"items"`) {
			t.Errorf("%s: %d %s", c.name, status, body)
		}
	}
	entries := exportAudits(t, r.server.Store(), "messages.export") // the latest first
	if len(entries) != len(cases) {
		t.Fatalf("%d entries, want %d", len(entries), len(cases))
	}
	for i, c := range cases {
		d := detailsOf(t, entries[len(cases)-1-i])
		// what was read is told, not given
		if d["stopped"] != "error" || d["read"] != c.read || !strings.Contains(fmt.Sprint(d["error"]), c.said) {
			t.Errorf("%s: %v", c.name, d)
		}
	}
	if n := len(exportAudits(t, r.server.Store(), "messages.read")); n != 0 {
		t.Errorf("%d readings in the audit trail", n)
	}
}

// The 50 MiB of an export hold the messages as the file shows them: the cells of the table, that the page
// draws and the file does not use, are neither given nor counted. Messages of JSON objects of 200 fields
// weigh about 10 KiB each once shown without them; with them, the export would stop at about half.
func TestExportCapCountsNothingThatItDoesNotGive(t *testing.T) {
	r := newRig(t)
	r.run(2)
	var val strings.Builder
	val.WriteString("{")
	for i := 0; i < 200; i++ {
		if i > 0 {
			val.WriteString(",")
		}
		fmt.Fprintf(&val, `"f%03d":"%s"`, i, strings.Repeat("v", 16))
	}
	val.WriteString("}")
	r.c.src = valueStream{r.c.src, exportMessages, []byte(val.String())}
	status, body := r.rawGet(ordersExport)
	if status != 200 {
		t.Fatalf("export: %d", status)
	}
	var out struct {
		Items   []map[string]json.RawMessage `json:"items"`
		Stopped string                       `json:"stopped"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Items) == 0 {
		t.Fatal("no message")
	}
	if strings.Contains(string(body), `"cells"`) || strings.Contains(string(body), `"columns"`) {
		t.Errorf("the export carries cells or columns")
	}
	// What the cap holds: the messages of the page without their cells (the one of the export has none to take off).
	var m map[string]json.RawMessage = out.Items[0]
	delete(m, "cells")
	plain, _ := json.Marshal(m)
	most := exportBytes / (len(plain) + 1)
	if out.Stopped != "cap" || len(out.Items) < most*95/100 {
		t.Errorf("%s after %d messages of %d bytes: the 50 MiB hold %d", out.Stopped, len(out.Items), len(plain), most)
	}
}

// An export that the screen makes itself, of a selection of its lines or of the page it holds, writes the same entry of the audit trail as
// the export of the server, with selection: true, the count and the places: never the content. Nothing is exported without it: a
// refusal (an account that may not read, a masking not in force, a bad body) writes none.
func TestExportSelectionIsAudited(t *testing.T) {
	m := newMaskRig(t)
	first := m.produce("audit-log", "k", []byte(customerJSON))
	m.produce("audit-log", "k2", []byte(customerJSON))
	path := "/api/v1/clusters/demo/topics/audit-log/messages/export/selection"
	body := map[string]any{"format": "csv", "messages": []map[string]any{{"partition": 0, "offset": first}, {"partition": 0, "offset": first + 1}, {"partition": 2, "offset": 7}}}
	if status, out := m.alice.do("POST", path, body); status != 204 {
		t.Fatalf("selection: %d %s", status, out)
	}
	entries := exportAudits(t, m.server.Store(), "messages.export")
	if len(entries) != 1 || entries[0].Actor != "alice" || entries[0].Target != "demo/audit-log/selection" {
		t.Fatalf("audit: %+v", entries)
	}
	var d struct {
		Selection         bool        `json:"selection"`
		Format            string      `json:"format"`
		Read              int         `json:"read"`
		Masked            bool        `json:"masked"`
		Offsets           []readRange `json:"offsets"`
		OffsetsPartitions int         `json:"offsets_partitions"`
	}
	if err := json.Unmarshal(entries[0].Details, &d); err != nil {
		t.Fatal(err)
	}
	if !d.Selection || d.Format != "csv" || d.Read != 3 || !d.Masked || d.OffsetsPartitions != 2 || len(d.Offsets) != 2 || d.Offsets[0] != (readRange{0, first, first + 1}) {
		t.Errorf("details: %s", entries[0].Details)
	}
	if strings.Contains(string(entries[0].Details), "zorglub") || strings.Contains(string(entries[0].Details), "customer") {
		t.Errorf("the audit holds content: %s", entries[0].Details)
	}
	// The exempted account is told apart: masked is false.
	if status, _ := m.carol.do("POST", path, body); status != 204 {
		t.Fatalf("carol: %d", status)
	}
	if all := exportAudits(t, m.server.Store(), "messages.export"); len(all) != 2 || all[0].Actor != "carol" || strings.Contains(string(all[0].Details), `"masked":true`) {
		t.Errorf("exempted: %+v", all)
	}
	// Refusals write nothing.
	before := len(exportAudits(t, m.server.Store(), "messages.export"))
	for name, tc := range map[string]struct {
		who  *person
		body any
		want int
	}{
		"a reader that may not read": {m.rita, body, 403},
		"no messages":                {m.alice, map[string]any{"format": "csv", "messages": []any{}}, 400},
		"a format that is not one":   {m.alice, map[string]any{"format": "xml", "messages": body["messages"]}, 400},
		"a negative offset":          {m.alice, map[string]any{"format": "json", "messages": []map[string]any{{"partition": 0, "offset": -1}}}, 400},
		"a field that is not one":    {m.alice, map[string]any{"format": "json", "value": "x", "messages": body["messages"]}, 400},
	} {
		if status, out := tc.who.do("POST", path, tc.body); status != tc.want {
			t.Errorf("%s: %d %s, want %d", name, status, out, tc.want)
		}
	}
	m.server.SetMaskingClosed(true)
	if status, _ := m.alice.do("POST", path, body); status != http.StatusServiceUnavailable {
		t.Errorf("masking not in force: %d", status)
	}
	m.server.SetMaskingClosed(false)
	if after := len(exportAudits(t, m.server.Store(), "messages.export")); after != before {
		t.Errorf("a refusal was audited: %d entries, was %d", after, before)
	}
}

// The entry of the audit trail comes before the file: when the journal does not take it, the answer is a 503 and the screen writes nothing.
func TestExportSelectionIsRefusedWhenTheJournalFails(t *testing.T) {
	m := newMaskRig(t)
	first := m.produce("audit-log", "k", []byte(customerJSON))
	path := "/api/v1/clusters/demo/topics/audit-log/messages/export/selection"
	body := map[string]any{"format": "json", "messages": []map[string]any{{"partition": 0, "offset": first}}}
	if _, err := m.server.Store().Meta.Exec(`CREATE TRIGGER no_audit BEFORE INSERT ON audit BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	if status, out := m.alice.do("POST", path, body); status != http.StatusServiceUnavailable || !strings.Contains(string(out), "audit_unavailable") {
		t.Errorf("journal that fails: %d %s, want 503 audit_unavailable", status, out)
	}
}

// gate is a source whose scan says it has begun, then waits until its context ends or it is released.
type gate struct {
	source.Source
	entered chan struct{}
	release chan struct{}
}

func (g gate) Scan(ctx context.Context, _ string, _ int32, _ int64, _ func(source.Record) bool) error {
	g.entered <- struct{}{}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-g.release:
		return nil
	}
}

// Two exports at a time: the third is refused at once with 429, and goes through when one is done.
func TestExportThirdAtOnceIsThrottled(t *testing.T) {
	r := newRig(t)
	r.run(2)
	g := gate{r.c.src, make(chan struct{}, 3), make(chan struct{})}
	r.c.src = g
	done := make(chan int, 2)
	for range 2 {
		go func() {
			resp, err := http.Get(r.http.URL + ordersExport + "&offset=100")
			if err != nil {
				done <- -1
				return
			}
			resp.Body.Close()
			done <- resp.StatusCode
		}()
	}
	<-g.entered
	<-g.entered
	status, body := r.rawGet(ordersExport + "&offset=100")
	if status != 429 || !strings.Contains(string(body), `"throttled"`) {
		t.Errorf("third export: %d %s", status, body)
	}
	close(g.release)
	for range 2 {
		if s := <-done; s != 200 {
			t.Errorf("held export: %d", s)
		}
	}
	if s, _ := r.rawGet(ordersExport + "&offset=100"); s != 200 {
		t.Errorf("export after the others: %d", s)
	}
}

// An export under way ends when the server is asked to stop, and gives no partial file.
func TestExportEndsWhenTheServerStops(t *testing.T) {
	r := newRig(t)
	r.run(2)
	stop, stopped := context.WithCancel(context.Background())
	defer stopped()
	r.server.StopWith(stop)
	g := gate{r.c.src, make(chan struct{}, 1), make(chan struct{})}
	r.c.src = g
	done := make(chan int, 1)
	go func() {
		resp, err := http.Get(r.http.URL + ordersExport + "&offset=100")
		if err != nil {
			done <- -1
			return
		}
		resp.Body.Close()
		done <- resp.StatusCode
	}()
	<-g.entered
	stopped()
	if s := <-done; s != http.StatusServiceUnavailable {
		t.Errorf("export stopped by the server: %d, want 503", s)
	}
}

// A server that stops while the export looks for its start says why: 503, not a cluster that does not answer.
type startGate struct {
	source.Source
	entered chan struct{}
}

func (g startGate) OffsetAfter(ctx context.Context, _ string, _ int32, _ int64) (int64, error) {
	g.entered <- struct{}{}
	<-ctx.Done()
	return 0, ctx.Err()
}

func TestExportStoppedWhileItLooksForItsStartIs503(t *testing.T) {
	r := newRig(t)
	r.run(2)
	stop, stopped := context.WithCancel(context.Background())
	defer stopped()
	r.server.StopWith(stop)
	g := startGate{r.c.src, make(chan struct{}, 1)}
	r.c.src = g
	type answer struct {
		code int
		body string
	}
	done := make(chan answer, 1)
	go func() {
		resp, err := http.Get(r.http.URL + ordersExport + "&from=2020-01-01T00:00:00Z")
		if err != nil {
			done <- answer{-1, err.Error()}
			return
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		done <- answer{resp.StatusCode, string(b)}
	}()
	<-g.entered
	stopped()
	if a := <-done; a.code != http.StatusServiceUnavailable || !strings.Contains(a.body, "server_stopping") {
		t.Errorf("export stopped while it looks for its start: %d %s, want 503 server_stopping", a.code, a.body)
	}
}
