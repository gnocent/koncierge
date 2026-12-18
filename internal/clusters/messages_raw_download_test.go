package clusters

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"koncierge/internal/kafkaclient"
	"koncierge/internal/source"
)

// rawGet calls the download of raw bytes as a person and gives the status, the body and the headers.
func (m *maskRig) rawDownload(p *person, topic string, offset int64, query string) (int, []byte, http.Header) {
	m.t.Helper()
	req, _ := http.NewRequest("GET", fmt.Sprintf("%s/api/v1/clusters/demo/topics/%s/messages/raw?partition=0&offset=%d%s", m.srv.URL, topic, offset, query), nil)
	resp, err := p.http.Do(req)
	if err != nil {
		m.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b, resp.Header
}

// The bytes of a key, of a value or of a header are given whole, as Kafka gave them: not cut where the display is, not decoded. The
// message is the one at the offset, never the next one; a part that the message does not have is a 404; each download is audited.
func TestRawDownload(t *testing.T) {
	m := newMaskRig(t)
	ctx := context.Background()
	value := append([]byte{0, 0, 0, 0x27, 0x0f}, bytes.Repeat([]byte{0xff, 'b'}, 100<<10)...) // 200 KiB, over the 64 KiB of the display
	key := []byte{0xde, 0xad, 0xbe, 0xef}
	hdr := []byte{0xa3, 0xf1, 0x9c, 0x04}
	first := m.produce("hot-events", string(key), value, source.Header{Key: "content-hash", Value: hdr}, source.Header{Key: "trace-id", Value: []byte("t-1")})
	m.produce("hot-events", "gone", nil)

	for _, tc := range []struct {
		query string
		want  []byte
	}{{"&part=value", value}, {"&part=key", key}, {"&part=header&name=content-hash", hdr}} {
		status, body, h := m.rawDownload(m.carol, "hot-events", first, tc.query)
		if h.Get("Cache-Control") != "private, no-store" {
			t.Errorf("%s: Cache-Control %q", tc.query, h.Get("Cache-Control"))
		}
		if status != 200 || !bytes.Equal(body, tc.want) || h.Get("Content-Type") != "application/octet-stream" || !strings.Contains(h.Get("Content-Disposition"), "attachment") {
			t.Errorf("%s: %d, %d bytes (want %d), %v", tc.query, status, len(body), len(tc.want), h)
		}
	}
	if _, _, h := m.rawDownload(m.carol, "hot-events", first, "&part=header&name=trace-id"); !strings.Contains(h.Get("Content-Disposition"), `filename="hot-events-0-`) || !strings.HasSuffix(h.Get("Content-Disposition"), `-header-trace-id.bin"`) {
		t.Errorf("file name: %s", h.Get("Content-Disposition"))
	}
	// Not what the display gives (cut): the whole value is more than that.
	if page := m.page(m.carol, "hot-events", first, ""); !page[0].Value.Truncated {
		t.Errorf("the page does not cut the value: %+v", page[0].Value.Size)
	}
	// What is not there is a 404: a header, a value that is null, an offset that holds no message, one past the end.
	for _, tc := range []struct {
		off   int64
		query string
	}{
		{first, "&part=header&name=absent"},
		{first + 1, "&part=value"},
		{first + 100000, "&part=value"},
	} {
		if status, _, _ := m.rawDownload(m.carol, "hot-events", tc.off, tc.query); status != 404 {
			t.Errorf("offset %d %s: %d, want 404", tc.off, tc.query, status)
		}
	}
	// A bad request is a 400.
	for _, q := range []string{"&part=other", "&part=header", ""} {
		if status, _, _ := m.rawDownload(m.carol, "hot-events", first, q); status != 400 {
			t.Errorf("%q: %d, want 400", q, status)
		}
	}
	// The offset asked for is the offset given: a hole in the log (compaction) is a 404, not the next message.
	m.c.src = &holeySource{Source: m.c.src, skip: first + 1}
	if status, _, _ := m.rawDownload(m.carol, "hot-events", first+1, "&part=key"); status != 404 {
		t.Errorf("an offset the log has no record for gave %d", status)
	}

	// The audit says what was downloaded, never the bytes.
	entries, _ := m.server.Store().AuditsOf(ctx, "demo/hot-events/0", 20, 0)
	n := 0
	for _, e := range entries {
		if e.Action == "messages.raw" {
			n++
			if !strings.Contains(string(e.Details), `"part"`) || strings.Contains(string(e.Details), "t-1") {
				t.Errorf("audit: %s", e.Details)
			}
		}
	}
	if n != 4 {
		t.Errorf("%d entries messages.raw, want 4", n)
	}

	// Closed while the masking rules are not in force.
	m.server.SetMaskingClosed(true)
	if status, _, _ := m.rawDownload(m.carol, "hot-events", first, "&part=value"); status != http.StatusServiceUnavailable {
		t.Errorf("repair mode: %d", status)
	}
	m.server.SetMaskingClosed(false)
}

// holeySource has no record at an offset, as a compacted log does: the scan goes on at the next one.
type holeySource struct {
	source.Source
	skip int64
}

func (s *holeySource) Scan(ctx context.Context, topic string, p int32, from int64, fn func(source.Record) bool) error {
	return s.Source.Scan(ctx, topic, p, from, func(rec source.Record) bool {
		if rec.Offset == s.skip {
			return true
		}
		return fn(rec)
	})
}

// Masking: the bytes come before any masking, so a caller whose masking aims at the topic gets none of them; the exempted one does.
func TestRawDownloadRefusedWhereTheTopicIsMasked(t *testing.T) {
	m := newMaskRig(t)
	first := m.produce("audit-log", "k1", []byte(customerJSON))
	for _, part := range []string{"value", "key"} {
		status, body, _ := m.rawDownload(m.alice, "audit-log", first, "&part="+part)
		if status != 403 || strings.Contains(string(body), "zorglub") {
			t.Errorf("alice, %s: %d %s", part, status, body)
		}
	}
	if status, body, _ := m.rawDownload(m.carol, "audit-log", first, "&part=value"); status != 200 || string(body) != customerJSON {
		t.Errorf("carol: %d %s", status, body)
	}
	// Nothing was audited as downloaded for the refused one.
	entries, _ := m.server.Store().AuditsOf(context.Background(), "demo/audit-log/0", 20, 0)
	for _, e := range entries {
		if e.Action == "messages.raw" && e.Actor == "alice" {
			t.Errorf("a refused download was audited: %+v", e)
		}
	}
	// A reader who may not read the messages gets none.
	if status, _, _ := m.rawDownload(m.rita, "audit-log", first, "&part=value"); status != 403 {
		t.Errorf("rita: %d", status)
	}
}

// silentSource says nothing of a partition: its scans end on a silence, as a leader that does not answer, or a log with a hole up to its end.
type silentSource struct{ source.Source }

func (silentSource) Scan(ctx context.Context, topic string, p int32, from int64, fn func(source.Record) bool) error {
	return kafkaclient.ErrScanIdle
}

// At the end of the log, where nothing is left after the offset, the silence of the scan is the end: 404, as for an offset that holds no
// message. A silence before the end stays a failure of the cluster (502): the bytes may be there.
func TestRawDownloadAtTheEndOfTheLogIsNotFound(t *testing.T) {
	m := newMaskRig(t)
	first := m.produce("hot-events", "k", []byte("v"))
	m.c.src = silentSource{m.c.src}
	if status, body, _ := m.rawDownload(m.carol, "hot-events", first+100, "&part=value"); status != http.StatusNotFound {
		t.Errorf("past the end of the log: %d %s, want 404", status, body)
	}
	if status, _, _ := m.rawDownload(m.carol, "hot-events", first, "&part=value"); status != http.StatusBadGateway {
		t.Errorf("a silence before the end: %d, want 502", status)
	}
}

// The entry of the audit trail comes before the bytes: when the journal does not take it, nothing is given (503) and no entry is half-written.
func TestRawDownloadGivesNothingWhenTheJournalFails(t *testing.T) {
	m := newMaskRig(t)
	first := m.produce("hot-events", "k", []byte("secret-bytes"))
	if _, err := m.server.Store().Meta.Exec(`CREATE TRIGGER no_audit BEFORE INSERT ON audit BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	status, body, _ := m.rawDownload(m.carol, "hot-events", first, "&part=value")
	if status != http.StatusServiceUnavailable || strings.Contains(string(body), "secret-bytes") {
		t.Errorf("journal that fails: %d %s, want 503 and no bytes", status, body)
	}
}

// A header name that a message holds twice is told by its first value everywhere: on the page, in the RAW view and in the bytes that are
// downloaded.
func TestDuplicateHeaderIsTheFirstEverywhere(t *testing.T) {
	m := newMaskRig(t)
	off := m.produce("hot-events", "k", []byte("v"), source.Header{Key: "trace", Value: []byte("first")}, source.Header{Key: "trace", Value: []byte("second")})
	got := m.one(m.carol, "hot-events", off)
	if got.Headers["trace"] != "first" {
		t.Errorf("page: %q, want the first", got.Headers["trace"])
	}
	if got.Raw == nil || got.Raw.Headers["trace"].Base64 != base64.StdEncoding.EncodeToString([]byte("first")) {
		t.Errorf("RAW view: %+v, want the first", got.Raw)
	}
	if status, body, _ := m.rawDownload(m.carol, "hot-events", off, "&part=header&name=trace"); status != 200 || string(body) != "first" {
		t.Errorf("download: %d %q, want the first", status, body)
	}
}
