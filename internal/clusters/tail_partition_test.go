package clusters

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"

	"koncierge/internal/source"
)

// plainTail hides the optional PartitionTailer of the source: only Tail follows.
type plainTail struct{ source.Source }

// followed opens a tail and collects what it shows until it has n messages and one stats event after them.
func (r *rig) followed(query string, n int) (partitions map[int32]bool, stats struct{ Read, Passed int64 }, status int) {
	r.t.Helper()
	ctx, cancel := context.WithTimeout(r.ctx, 20*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, r.http.URL+"/api/v1/clusters/demo/topics/clickstream/tail"+query, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, stats, resp.StatusCode
	}
	r.advanceWhile(ctx, 100*time.Millisecond)
	partitions = map[int32]bool{}
	seen := 0
	readTail(r.t, resp, func(e tailEvent) bool {
		switch e.name {
		case "":
			var m messageOut
			if err := json.Unmarshal([]byte(e.data), &m); err != nil {
				r.t.Fatalf("event: %v %s", err, e.data)
			}
			partitions[m.Partition] = true
			seen++
		case "stats":
			json.Unmarshal([]byte(e.data), &stats)
			return seen >= n || n == 0
		}
		return false
	})
	return partitions, stats, 200
}

func TestTailPartition(t *testing.T) {
	for name, wrap := range map[string]func(*rig){
		"a source that follows one partition": func(*rig) {},
		"a source that follows the topic":     func(r *rig) { r.c.src = plainTail{r.c.src} },
	} {
		r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    messages: {readers: true}\n")
		r.run(2)
		wrap(r)
		parts, stats, status := r.followed("?partition=1", 25)
		if status != 200 || len(parts) != 1 || !parts[1] {
			t.Errorf("%s: %d, partitions %v", name, status, parts)
		}
		if stats.Read < 25 || stats.Passed != stats.Read {
			t.Errorf("%s: read %d, passed %d: without a filter every message passes", name, stats.Read, stats.Passed)
		}
		entries, _ := r.server.Store().AuditsOf(r.ctx, "demo/clickstream/1", 5, 0)
		if len(entries) == 0 || entries[0].Action != "messages.tail" {
			t.Errorf("%s: the journal names the partition: %+v", name, entries)
		}
	}
}

// With a filter the counter tells how many of the messages that were read pass it, and the tail shows those.
func TestTailPartitionCountsWhatPasses(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n    messages: {readers: true}\n")
	r.run(2)
	_, stats, status := r.followed("?partition=0&key=zzzzzz", 0)
	if status != 200 || stats.Passed != 0 || stats.Read == 0 {
		t.Errorf("a filter that nothing passes: %d, read %d, passed %d", status, stats.Read, stats.Passed)
	}
	where := url.QueryEscape(`{"and":[{"on":"key","op":"null"}]}`)
	_, stats, status = r.followed("?partition=0&where="+where, 0)
	if status != 200 || stats.Passed != 0 || stats.Read == 0 {
		t.Errorf("where: %d, read %d, passed %d", status, stats.Read, stats.Passed)
	}
}

func TestTailPartitionRefusals(t *testing.T) {
	r := newRig(t)
	r.run(2)
	for query, want := range map[string]int{"?partition=x": 400, "?partition=-1": 400, "?partition=99": 404} {
		if status := r.get("/api/v1/clusters/demo/topics/clickstream/tail"+query, nil); status != want {
			t.Errorf("%s: %d, want %d", query, status, want)
		}
	}
}
