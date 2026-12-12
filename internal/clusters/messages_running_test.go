package clusters

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/source"
)

// trickle is a log that gives a message every few milliseconds up to offset 500, and ends the read with its
// context: a reading slow enough to be watched and stopped.
type trickle struct {
	source.Source
	every time.Duration
}

func (s trickle) Scan(ctx context.Context, _ string, p int32, from int64, fn func(source.Record) bool) error {
	for off := from; off < 500; off++ {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(s.every):
		}
		if !fn(source.Record{Partition: p, Offset: off, Timestamp: 1000 + off, Key: []byte("k"), Value: []byte(`{"a":1}`)}) {
			return nil
		}
	}
	return nil
}

// bgRead runs a GET in the background and gives its answer when it ends.
type bgRead struct {
	wg     sync.WaitGroup
	status int
	body   []byte
}

func (r *rig) startReading(path string) *bgRead {
	rd := &bgRead{}
	rd.wg.Add(1)
	go func() {
		defer rd.wg.Done()
		rd.status, rd.body = r.rawGet(path)
	}()
	return rd
}

type progressOut struct {
	ID         string         `json:"id"`
	Scanned    int64          `json:"scanned"`
	Kept       int64          `json:"kept"`
	Bytes      int64          `json:"bytes"`
	Partitions []progressPart `json:"partitions"`
}

// waitProgress polls the progress until pred holds.
func (r *rig) waitProgress(path string, pred func(progressOut) bool) progressOut {
	r.t.Helper()
	for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		var p progressOut
		if r.get(path, &p) == 200 && pred(p) {
			return p
		}
	}
	r.t.Fatalf("progress %s: the condition was not met", path)
	return progressOut{}
}

func (r *rig) del(path string) int {
	r.t.Helper()
	req, _ := http.NewRequest(http.MethodDelete, r.http.URL+path, nil)
	req.Header.Set("X-Requested-With", "koncierge")
	resp, err := r.http.Client().Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

const runBase = "/api/v1/clusters/demo/topics/orders/messages"

func TestRunningReads(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.c.src = trickle{Source: r.c.src, every: 3 * time.Millisecond}

	// One partition with a filter that keeps nothing: the progress counts what is judged, the stop gives the page.
	rd := r.startReading(runBase + "?partition=2&offset=0&limit=1000&id=one&value=zzzz")
	p := r.waitProgress(runBase+"/progress?id=one", func(p progressOut) bool { return p.Scanned >= 10 })
	if len(p.Partitions) != 1 || p.Partitions[0].Partition != 2 || p.Kept != 0 || p.Bytes <= 0 || p.Partitions[0].Done {
		t.Errorf("progress: %+v", p)
	}
	if status := r.del(runBase + "/running/one"); status != 204 {
		t.Fatalf("stop: %d", status)
	}
	rd.wg.Wait()
	var page struct {
		Items   []messageOut `json:"items"`
		Next    int64        `json:"next"`
		Scanned int          `json:"scanned"`
		Stopped string       `json:"stopped"`
	}
	if err := json.Unmarshal(rd.body, &page); err != nil || rd.status != 200 || page.Stopped != "stopped" || page.Scanned < 10 || page.Next < 10 {
		t.Fatalf("the page of the stopped reading: %d %s", rd.status, rd.body)
	}
	if status := r.get(runBase+"/progress?id=one", nil); status != 404 {
		t.Errorf("progress of a reading that is over: %d", status)
	}
	if status := r.del(runBase + "/running/one"); status != 404 {
		t.Errorf("stop of a reading that is over: %d", status)
	}

	// With no filter what was found is given, and counted as kept.
	rd = r.startReading(runBase + "?partition=2&offset=0&limit=1000&id=two")
	r.waitProgress(runBase+"/progress?id=two", func(p progressOut) bool { return p.Kept >= 15 })
	r.del(runBase + "/running/two")
	rd.wg.Wait()
	json.Unmarshal(rd.body, &page)
	if page.Stopped != "stopped" || len(page.Items) < 15 || page.Items[0].Offset != 0 || page.Next != int64(len(page.Items)) {
		t.Errorf("kept: %d messages, next %d, %s", len(page.Items), page.Next, page.Stopped)
	}

	// The progress says counts only, never a content.
	rd = r.startReading(runBase + "?partition=2&offset=0&id=three&limit=100")
	status, body := r.rawGet(runBase + "/progress?id=three")
	for status != 200 {
		time.Sleep(5 * time.Millisecond)
		status, body = r.rawGet(runBase + "/progress?id=three")
	}
	var generic map[string]any
	json.Unmarshal(body, &generic)
	for k := range generic {
		if k == "items" || k == "key" || k == "value" {
			t.Errorf("progress carries %q", k)
		}
	}
	r.del(runBase + "/running/three")
	rd.wg.Wait()

	// A name that is not valid, a name that is taken, an unknown reading.
	if status := r.get(runBase+"?partition=2&id=a%20b", nil); status != 400 {
		t.Errorf("bad id: %d", status)
	}
	rd = r.startReading(runBase + "?partition=2&offset=0&id=taken&limit=1000")
	r.waitProgress(runBase+"/progress?id=taken", func(p progressOut) bool { return p.Scanned > 0 })
	if status := r.get(runBase+"?partition=2&id=taken", nil); status != 409 {
		t.Errorf("taken id: %d", status)
	}
	r.del(runBase + "/running/taken")
	rd.wg.Wait()
	if status := r.get(runBase+"/progress?id=nobody", nil); status != 404 {
		t.Errorf("unknown: %d", status)
	}
}

func TestRunningReadsEveryPartition(t *testing.T) {
	r := newRig(t)
	r.run(2)
	r.c.src = trickle{Source: r.c.src, every: 3 * time.Millisecond}
	rd := r.startReading(runBase + "?from=0&limit=1000&id=all")
	p := r.waitProgress(runBase+"/progress?id=all", func(p progressOut) bool { return len(p.Partitions) >= 6 && p.Scanned >= 60 })
	var todo int
	for _, part := range p.Partitions {
		if part.Todo != nil && *part.Todo == 500 {
			todo++
		}
	}
	if todo == 0 {
		t.Errorf("the offsets to read are told: %+v", p.Partitions)
	}
	r.del(runBase + "/running/all")
	rd.wg.Wait()
	var page allPageOut
	if err := json.Unmarshal(rd.body, &page); err != nil || rd.status != 200 || page.Stopped != "stopped" || len(page.Items) < 20 {
		t.Fatalf("stopped reading of every partition: %d %d messages %s", rd.status, len(page.Items), rd.body[:min(200, len(rd.body))])
	}
	if page.Cursor == "" {
		t.Error("a stopped reading can go on: it gives a cursor")
	}
	byPart := map[int32]int64{}
	for i, m := range page.Items {
		if i > 0 && earlier(m, page.Items[i-1]) {
			t.Fatal("the messages kept are merged by date")
		}
		if m.Offset != byPart[m.Partition] {
			t.Fatalf("partition %d: offset %d where %d is next: a message was lost", m.Partition, m.Offset, byPart[m.Partition])
		}
		byPart[m.Partition]++
	}
	// It goes on from the cursor.
	r.c.src = r.c.src.(trickle).Source
	var more allPageOut
	if status := r.get(runBase+"?from=0&limit=50&cursor="+page.Cursor, &more); status != 200 || len(more.Items) == 0 {
		t.Errorf("continue: %d, %d messages", status, len(more.Items))
	}
	for _, m := range more.Items {
		if m.Offset < byPart[m.Partition] {
			t.Fatalf("partition %d: offset %d was already given", m.Partition, m.Offset)
		}
	}
}

// The progress and the stop belong to the author of the reading.
func TestRunningReadsAreTheirAuthors(t *testing.T) {
	m := newMaskRig(t)
	m.c.src = trickle{Source: m.c.src, every: 3 * time.Millisecond}
	path := "/api/v1/clusters/demo/topics/orders/messages"
	var wg sync.WaitGroup
	wg.Add(1)
	var status int
	var body string
	go func() {
		defer wg.Done()
		status, body = m.alice.do("GET", path+"?partition=2&offset=0&limit=1000&id=mine", nil)
	}()
	for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if st, _ := m.alice.do("GET", path+"/progress?id=mine", nil); st == 200 {
			break
		}
	}
	if st, out := m.carol.do("GET", path+"/progress?id=mine", nil); st != 404 {
		t.Errorf("carol sees the progress of alice: %d %s", st, out)
	}
	if st := m.delAs(m.carol, path+"/running/mine"); st != 404 {
		t.Errorf("carol stops the reading of alice: %d", st)
	}
	if st := m.delAs(m.alice, path+"/running/mine"); st != 204 {
		t.Errorf("alice stops her own: %d", st)
	}
	wg.Wait()
	if status != 200 || !strings.Contains(body, `"stopped":"stopped"`) {
		t.Errorf("alice's reading: %d %s", status, body[:min(200, len(body))])
	}
}

// delAs sends a DELETE as the person.
func (m *maskRig) delAs(p *person, path string) int {
	m.t.Helper()
	req, _ := http.NewRequest(http.MethodDelete, m.srv.URL+path, nil)
	req.Header.Set("X-Requested-With", "koncierge")
	req.Header.Set("X-CSRF-Token", p.csrf)
	resp, err := p.http.Do(req)
	if err != nil {
		m.t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}
