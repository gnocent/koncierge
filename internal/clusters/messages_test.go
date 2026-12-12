package clusters

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"koncierge/internal/source"
)

type pageOut struct {
	Items   []messageOut `json:"items"`
	From    int64        `json:"from"`
	Next    int64        `json:"next"`
	Scanned int          `json:"scanned"`
	Stopped string       `json:"stopped"`
}

func TestTopicLog(t *testing.T) {
	r := newRig(t)
	r.run(5)
	var log struct {
		Live       bool           `json:"live"`
		Partitions []logPartition `json:"partitions"`
		Readable   bool           `json:"readable"`
		Enabled    bool           `json:"enabled"`
	}
	if status := r.get("/api/v1/clusters/demo/topics/orders/log", &log); status != 200 {
		t.Fatalf("log: %d", status)
	}
	if !log.Live || !log.Readable || !log.Enabled || len(log.Partitions) != 6 {
		t.Fatalf("log: %+v", log)
	}
	p := log.Partitions[2]
	if p.Start == nil || p.End == nil || *p.End <= *p.Start || len(p.Groups) != 2 {
		t.Fatalf("partition 2: %+v", p)
	}
	byName := map[string]logGroup{}
	for _, g := range p.Groups {
		byName[g.Group] = g
	}
	if a := byName["analytics"]; a.Active || a.Lag <= 0 || a.Offset >= *p.End {
		t.Errorf("analytics: %+v", a)
	}
	if b := byName["billing"]; !b.Active {
		t.Errorf("billing: %+v", b)
	}
	if status := r.get("/api/v1/clusters/demo/topics/nope/log", nil); status != 404 {
		t.Errorf("unknown topic: %d", status)
	}
}

func TestLogAtADate(t *testing.T) {
	r := newRig(t)
	r.run(25)
	at := r.clk.Now().Add(-30 * time.Second)
	r.run(10)
	var log struct {
		Live       bool           `json:"live"`
		Partitions []logPartition `json:"partitions"`
	}
	if status := r.get(fmt.Sprintf("/api/v1/clusters/demo/topics/clickstream/log?at=%d", at.UnixMilli()), &log); status != 200 || log.Live {
		t.Fatalf("log at a date: %d %+v", status, log)
	}
	if p := log.Partitions[0]; p.End == nil || len(p.Groups) != 1 || p.Groups[0].Group != "clickstream-agg" {
		t.Errorf("partition at a date: %+v", p)
	}
}

func TestMessagesPage(t *testing.T) {
	r := newRig(t)
	r.run(2)
	var p pageOut
	if status := r.get("/api/v1/clusters/demo/topics/orders/messages?partition=2&offset=100&limit=5", &p); status != 200 {
		t.Fatalf("messages: %d", status)
	}
	if len(p.Items) != 5 || p.Items[0].Offset != 100 || p.Next != 105 || p.Stopped != "limit" {
		t.Fatalf("page: %+v", p)
	}
	m := p.Items[0]
	if m.Key.Format != "text" || m.Value.Format != "json" || !strings.Contains(m.Value.Text, "\"currency\": \"EUR\"") || m.Timestamp == 0 {
		t.Errorf("message: %+v", m)
	}
	var again pageOut
	r.get(fmt.Sprintf("/api/v1/clusters/demo/topics/orders/messages?partition=2&offset=%d&limit=1", p.Next), &again)
	if again.Items[0].Offset != 105 {
		t.Errorf("next page: %+v", again)
	}

	// By date: the first message at or after it.
	var dated pageOut
	r.get(fmt.Sprintf("/api/v1/clusters/demo/topics/orders/messages?partition=2&from=%d&limit=1", m.Timestamp), &dated)
	if len(dated.Items) != 1 || dated.Items[0].Offset > 100 {
		t.Errorf("by date: %+v", dated)
	}

	// A filter scans past what it does not keep, up to the end of the log.
	var filtered pageOut
	r.get("/api/v1/clusters/demo/topics/orders/messages?partition=2&value=PAID&limit=200", &filtered)
	if len(filtered.Items) == 0 || filtered.Stopped != "end" || filtered.Scanned <= len(filtered.Items) {
		t.Fatalf("filter: %d of %d, %s", len(filtered.Items), filtered.Scanned, filtered.Stopped)
	}
	for _, it := range filtered.Items {
		if !strings.Contains(it.Value.Text, "paid") {
			t.Errorf("kept: %s", it.Value.Text)
		}
	}
	var byKey pageOut
	r.get("/api/v1/clusters/demo/topics/orders/messages?partition=2&key=c0&limit=3", &byKey)
	if len(byKey.Items) != 3 {
		t.Errorf("by key: %+v", byKey)
	}

	var plain pageOut
	r.get("/api/v1/clusters/demo/topics/legacy-events/messages?partition=0", &plain)
	if len(plain.Items) == 0 || plain.Items[0].Value.Format != "text" || plain.Items[0].Key.Size != 0 {
		t.Errorf("text message: %+v", plain.Items)
	}

	for path, want := range map[string]int{
		"/api/v1/clusters/demo/topics/orders/messages":                      400,
		"/api/v1/clusters/demo/topics/orders/messages?partition=x":          400,
		"/api/v1/clusters/demo/topics/orders/messages?partition=1&offset=x": 400,
		"/api/v1/clusters/demo/topics/nope/messages?partition=0":            404,
		"/api/v1/clusters/demo/topics/nope/config":                          404,
	} {
		if status := r.get(path, nil); status != want {
			t.Errorf("%s: %d, want %d", path, status, want)
		}
	}
}

func TestReadingIsAudited(t *testing.T) {
	r := newRig(t)
	r.run(2)
	if status := r.get("/api/v1/clusters/demo/topics/orders/messages?partition=1&limit=1&key=C0", nil); status != 200 {
		t.Fatalf("messages: %d", status)
	}
	entries, err := r.server.Store().Audits(r.ctx, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range entries {
		found = found || (e.Action == "messages.read" && e.Target == "demo/orders/1" && strings.Contains(fmt.Sprint(e.Details), "C0"))
	}
	if !found {
		t.Errorf("audit: %+v", entries)
	}
}

func TestShow(t *testing.T) {
	if v := show(nil); v.Format != "" || v.Size != 0 {
		t.Errorf("nil: %+v", v)
	}
	if v := show([]byte(`{"a":1}`)); v.Format != "json" || !strings.Contains(v.Text, "\n") {
		t.Errorf("json: %+v", v)
	}
	if v := show([]byte(`42`)); v.Format != "text" {
		t.Errorf("a bare number stays text: %+v", v)
	}
	if v := show([]byte{0x00, 0xff, 0xfe, 0x01}); v.Format != "binary" || !strings.Contains(v.Text, "ff fe") {
		t.Errorf("binary: %+v", v)
	}
	long := strings.Repeat("é", maxShown)
	if v := show([]byte(long)); !v.Truncated || v.Size != len(long) || len(v.Text) > maxShown+8 {
		t.Errorf("long: truncated %v, size %d, shown %d", v.Truncated, v.Size, len(v.Text))
	}
	if v := show([]byte(long)); v.Format != "text" {
		t.Errorf("long text stays text: %s", v.Format)
	}
	// Cut in the middle of a character, a long text stays text.
	odd := "a" + strings.Repeat("é", maxShown)
	if v := show([]byte(odd)); v.Format != "text" || !v.Truncated {
		t.Errorf("text cut in a character: %s, truncated %v", v.Format, v.Truncated)
	}
	// A long binary value (Avro, Protobuf) is shown in hexadecimal, not as replacement characters.
	bin := make([]byte, maxShown+100)
	for i := range bin {
		bin[i] = byte(i * 7)
	}
	if v := show(bin); v.Format != "binary" || !v.Truncated {
		t.Errorf("long binary: %s, truncated %v", v.Format, v.Truncated)
	}
}

func TestConfigRoutes(t *testing.T) {
	r := newRig(t)
	r.run(1)
	var cfg struct {
		Items []source.ConfigEntry `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/topics/audit-log/config", &cfg); status != 200 || cfg.Items[0].Key != "cleanup.policy" {
		t.Errorf("topic config: %d %+v", status, cfg)
	}
	if status := r.get("/api/v1/clusters/demo/brokers/1/config", &cfg); status != 200 || len(cfg.Items) == 0 {
		t.Errorf("broker config: %d", status)
	}
	if status := r.get("/api/v1/clusters/demo/brokers/x/config", nil); status != 400 {
		t.Errorf("bad broker: %d", status)
	}
}
