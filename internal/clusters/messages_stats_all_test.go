package clusters

import (
	"encoding/json"
	"testing"
	"time"
)

// allStats is the page of a reading of every partition with what it counts.
type allStats struct {
	Items        []messageOut  `json:"items"`
	Scanned      int           `json:"scanned"`
	Stopped      string        `json:"stopped"`
	ReadAt       int64         `json:"read_at"`
	ScannedFirst int64         `json:"scanned_first"`
	ScannedLast  int64         `json:"scanned_last"`
	Stats        *readStatsOut `json:"stats"`
}

// A reading of every partition, of the last N offsets of every partition, and a reading that its author stopped count what they
// judged on all the partitions: as many messages as `scanned`, and the dates of the oldest and of the newest.
func TestReadStatsAll(t *testing.T) {
	r := newRig(t)
	r.run(2)
	total, _ := r.logSize("hot-events")

	var whole allStats
	if status := r.get(hotAllRoute+"&from=0&limit=1000", &whole); status != 200 {
		t.Fatalf("all: %d", status)
	}
	if whole.Stats == nil || whole.Stats.Sizes.Count != total || whole.Scanned != total || whole.ReadAt == 0 {
		t.Fatalf("all: %d messages judged of %d, stats %+v", whole.Scanned, total, whole.Stats)
	}
	var sum int
	var bytes int64
	for _, m := range whole.Items {
		sum++
		bytes += int64(m.Size)
	}
	if sum != total || whole.Stats.Sizes.Total != bytes {
		t.Errorf("sizes: %d bytes over the stats, %d over the messages", whole.Stats.Sizes.Total, bytes)
	}
	first, last := whole.Items[0].Timestamp, whole.Items[0].Timestamp
	for _, m := range whole.Items {
		first, last = min(first, m.Timestamp), max(last, m.Timestamp)
	}
	if whole.ScannedFirst != first || whole.ScannedLast != last {
		t.Errorf("dates: %d to %d, the messages go from %d to %d", whole.ScannedFirst, whole.ScannedLast, first, last)
	}

	// The last 60: every message judged counts, the ones kept and the ones that the share of a partition left to the keeper.
	var l allStats
	if status := r.get(hotAllRoute+"&last=60", &l); status != 200 || len(l.Items) != 60 {
		t.Fatalf("last: %d, %d messages", status, len(l.Items))
	}
	if l.Stats == nil || l.Stats.Sizes.Count != l.Scanned || l.Scanned < 60 || l.ScannedFirst == 0 || l.ScannedLast < l.ScannedFirst {
		t.Errorf("last: %d judged, stats %+v, dates %d to %d", l.Scanned, l.Stats, l.ScannedFirst, l.ScannedLast)
	}

	// One partition, the last N.
	var one allStats
	if status := r.get("/api/v1/clusters/demo/topics/hot-events/messages?partition=0&last=20", &one); status != 200 || one.Stats == nil || one.Stats.Sizes.Count != one.Scanned {
		t.Errorf("last on a partition: %d, %d judged, %+v", status, one.Scanned, one.Stats)
	}
}

// A reading that its author stops gives the account of what it went through until then, on one partition and on all of them.
func TestReadStatsOfAStoppedReading(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.c.src = trickle{Source: r.c.src, every: 3 * time.Millisecond}
	for _, tc := range []struct{ name, query, id string }{
		{"one partition", "?partition=2&offset=0&limit=1000&value=zzzz&id=one", "one"},
		{"all partitions", "?from=0&limit=1000&value=zzzz&id=all", "all"},
	} {
		rd := r.startReading(runBase + tc.query)
		r.waitProgress(runBase+"/progress?id="+tc.id, func(p progressOut) bool { return p.Scanned >= 10 })
		if status := r.del(runBase + "/running/" + tc.id); status != 204 {
			t.Fatalf("%s: stop: %d", tc.name, status)
		}
		rd.wg.Wait()
		var p allStats
		if err := json.Unmarshal(rd.body, &p); err != nil || rd.status != 200 || p.Stopped != "stopped" {
			t.Fatalf("%s: %d %s", tc.name, rd.status, rd.body)
		}
		if p.Stats == nil || p.Stats.Sizes.Count != p.Scanned || p.Scanned < 10 || p.ScannedFirst == 0 {
			t.Errorf("%s: %d judged, stats %+v", tc.name, p.Scanned, p.Stats)
		}
	}
}

// On every partition as on one, no count of the schemas is given to a caller whose masking aims at the value; the sizes are.
func TestReadStatsAllMasked(t *testing.T) {
	m := newMaskRig(t)
	m.produce("audit-log", "k1", []byte(`{"id":"X1","customer":{"email":"zorglub@example.com"}}`))
	m.produce("audit-log", "k2", m.encode("orders", `{"id":"X2","customer":{"email":"a@b.c","name":"D"}}`))
	for _, tc := range []struct {
		who   *person
		query string
	}{{m.alice, "from=0&limit=1000"}, {m.alice, "last=50"}} {
		status, out := tc.who.do("GET", "/api/v1/clusters/demo/topics/audit-log/messages?"+tc.query, nil)
		var p allStats
		if err := json.Unmarshal([]byte(out), &p); err != nil || status != 200 {
			t.Fatalf("%s: %d %s", tc.query, status, out)
		}
		if p.Stats == nil || p.Stats.Schemas != nil || !p.Stats.SchemasMasked || p.Stats.Sizes.Count == 0 {
			t.Errorf("%s: %+v", tc.query, p.Stats)
		}
	}
	status, out := m.carol.do("GET", "/api/v1/clusters/demo/topics/audit-log/messages?from=0&limit=1000", nil)
	var c allStats
	if err := json.Unmarshal([]byte(out), &c); err != nil || status != 200 || c.Stats == nil || c.Stats.Schemas == nil || c.Stats.Schemas.IDs[0].ID != 1 {
		t.Errorf("carol: %d %s", status, out)
	}
}
