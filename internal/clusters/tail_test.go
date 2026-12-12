package clusters

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/model"

	"koncierge/internal/source"
)

type tailEvent struct {
	name string
	data string
}

// readTail reads events until the stream ends or stop says enough.
func readTail(t *testing.T, resp *http.Response, stop func(tailEvent) bool) []tailEvent {
	t.Helper()
	var out []tailEvent
	sc := bufio.NewScanner(resp.Body)
	var cur tailEvent
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "event: "):
			cur.name = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			cur.data = strings.TrimPrefix(line, "data: ")
		case line == "":
			out = append(out, cur)
			if stop(cur) {
				return out
			}
			cur = tailEvent{}
		}
	}
	return out
}

// advanceWhile moves the clock of the simulator until ctx ends.
func (r *rig) advanceWhile(ctx context.Context, step time.Duration) {
	go func() {
		for ctx.Err() == nil {
			r.clk.Advance(step)
			time.Sleep(5 * time.Millisecond)
		}
	}()
}

func TestTail(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    messages: {readers: true}\n")
	r.run(2)
	ctx, cancel := context.WithCancel(r.ctx)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, r.http.URL+"/api/v1/clusters/demo/topics/clickstream/tail", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("tail: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	r.advanceWhile(ctx, 100*time.Millisecond)
	seen := 0
	partitions := map[int32]bool{}
	events := readTail(t, resp, func(e tailEvent) bool {
		if e.name != "" {
			return false
		}
		var m messageOut
		if err := json.Unmarshal([]byte(e.data), &m); err != nil {
			t.Fatalf("event: %v %s", err, e.data)
		}
		partitions[m.Partition] = true
		seen++
		return seen == 30
	})
	if seen != 30 || len(partitions) < 2 {
		t.Errorf("%d messages on %d partitions: %+v", seen, len(partitions), events)
	}
	cancel()
	entries, _ := r.server.Store().AuditsOf(r.ctx, "demo/", 10, 0)
	if len(entries) == 0 || entries[len(entries)-1].Action != "messages.tail" {
		t.Errorf("journal: %+v", entries)
	}
}

// burst writes far faster than a screen reads, the one message wanted last.
type burst struct{ source.Source }

func (burst) Tail(ctx context.Context, _ string, fn func(source.Record) bool) error {
	for i := range int64(200_000) {
		fn(source.Record{Offset: i, Key: []byte("other")})
	}
	fn(source.Record{Offset: 200_000, Key: []byte("wanted")})
	<-ctx.Done()
	return ctx.Err()
}

// A filter narrows a topic too fast to show: what it keeps is not what the
// screen could not take.
func TestTailFiltersBeforeItDrops(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    messages: {readers: true}\n")
	r.run(2)
	r.c.src = burst{r.c.src}
	ctx, cancel := context.WithTimeout(r.ctx, 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, r.http.URL+"/api/v1/clusters/demo/topics/clickstream/tail?key=wanted", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var read int64
	seen := false
	readTail(t, resp, func(e tailEvent) bool {
		if e.name == "stats" {
			var s struct {
				Read int64 `json:"read"`
			}
			json.Unmarshal([]byte(e.data), &s)
			read = s.Read
		}
		seen = seen || e.name == ""
		return seen && read > 0
	})
	if !seen || read != 200_001 {
		t.Errorf("shown: %v, read %d", seen, read)
	}
}

// burstHeaders is burst with a header, the one wanted last carrying the value wanted.
type burstHeaders struct{ source.Source }

func (burstHeaders) Tail(ctx context.Context, _ string, fn func(source.Record) bool) error {
	for i := range int64(200_000) {
		fn(source.Record{Offset: i, Headers: []source.Header{{Key: "trace-id", Value: []byte("other")}}})
	}
	fn(source.Record{Offset: 200_000, Headers: []source.Header{{Key: "trace-id", Value: []byte("wanted")}}})
	<-ctx.Done()
	return ctx.Err()
}

// A header filter narrows a topic before the screen drops, as a key filter does.
func TestTailHeaderFilterBeforeItDrops(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    messages: {readers: true}\n")
	r.run(2)
	r.c.src = burstHeaders{r.c.src}
	ctx, cancel := context.WithTimeout(r.ctx, 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, r.http.URL+"/api/v1/clusters/demo/topics/clickstream/tail?header=Trace-ID%3Dwant", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var read int64
	shown := 0
	readTail(t, resp, func(e tailEvent) bool {
		if e.name == "stats" {
			var s struct {
				Read int64 `json:"read"`
			}
			json.Unmarshal([]byte(e.data), &s)
			read = s.Read
		}
		if e.name == "" {
			shown++
		}
		return shown > 0 && read > 0
	})
	if shown != 1 || read != 200_001 {
		t.Errorf("shown: %d, read %d", shown, read)
	}
}

// The end comes by itself, and says why; what a screen cannot read is counted.
func TestTailEndsAndCounts(t *testing.T) {
	tailFor = 2500 * time.Millisecond
	defer func() { tailFor = 10 * time.Minute }()
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    messages: {readers: true}\n")
	r.run(2)
	ctx, cancel := context.WithCancel(r.ctx)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, r.http.URL+"/api/v1/clusters/demo/topics/clickstream/tail", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	// 60 msg/s on the simulator, and its clock runs far ahead of the wall.
	r.advanceWhile(ctx, 10*time.Second)
	shown, read, skipped, ended := 0, int64(0), int64(0), ""
	readTail(t, resp, func(e tailEvent) bool {
		switch e.name {
		case "":
			shown++
		case "stats":
			var s struct {
				Read    int64 `json:"read"`
				Skipped int64 `json:"skipped"`
			}
			json.Unmarshal([]byte(e.data), &s)
			read, skipped = s.Read, s.Skipped
		case "end":
			var s struct {
				Reason string `json:"reason"`
			}
			json.Unmarshal([]byte(e.data), &s)
			ended = s.Reason
			return true
		}
		return false
	})
	if ended != "time" {
		t.Errorf("end: %q", ended)
	}
	if shown > 3*tailShown+tailShown {
		t.Errorf("%d shown in 3 s", shown)
	}
	if read == 0 || skipped == 0 {
		t.Errorf("read %d, skipped %d", read, skipped)
	}
}

func TestTailRights(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    messages: {enabled: false}\n")
	r.run(2)
	if status := r.get("/api/v1/clusters/demo/topics/orders/tail", nil); status != 403 {
		t.Errorf("closed: %d", status)
	}
	r = newRig(t)
	r.run(2)
	if status := r.get("/api/v1/clusters/demo/topics/nope/tail", nil); status != 404 {
		t.Errorf("unknown topic: %d", status)
	}
}

func TestMetrics(t *testing.T) {
	r := newRig(t)
	r.run(4)
	r.c.coll.SetSource(failing{r.sim})
	r.run(2)
	resp, err := http.Get(r.http.URL + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain") {
		t.Fatalf("metrics: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	parser := expfmt.NewTextParser(model.UTF8Validation)
	families, err := parser.TextToMetricFamilies(resp.Body)
	if err != nil {
		t.Fatalf("the format of Prometheus: %v", err)
	}
	for _, name := range []string{
		"koncierge_build_info", "koncierge_cluster_up", "koncierge_topology_duration_seconds", "koncierge_offsets_duration_seconds",
		"koncierge_persist_duration_seconds", "koncierge_disk_bytes", "koncierge_topology_failures_total", "koncierge_offsets_failures_total",
		"koncierge_alerts_open", "koncierge_heap_bytes", "koncierge_goroutines",
	} {
		if families[name] == nil {
			t.Errorf("no %s", name)
		}
	}
	up := families["koncierge_cluster_up"].Metric[0]
	if up.GetGauge().GetValue() != 0 || up.Label[0].GetValue() != "demo" {
		t.Errorf("up: %+v", up)
	}
	if v := families["koncierge_topology_failures_total"].Metric[0].GetCounter().GetValue(); v == 0 {
		t.Errorf("failures: %v", v)
	}
}
