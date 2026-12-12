package clusters

import (
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	connectfake "koncierge/internal/connect/fake"
)

// Found on a real Connect: a source that has not produced yet has no topic, whether in the
// list of Connect (it is empty until the first record) or in its settings (a FileStream
// source names its topic in topic, not in topics). The lists are then empty and not null,
// which the interface reads with .length.
func TestAConnectorWithoutTopicsHasEmptyListsAndNotNull(t *testing.T) {
	f := connectfake.New()
	f.Add(connectfake.Spec{Name: "idle-source", Type: "source", Config: map[string]string{
		"connector.class": "org.apache.kafka.connect.file.FileStreamSourceConnector", "file": "/tmp/in.txt", "topic": "lines",
	}})
	r := connectOn(t, f)
	r.c.ReadConnectNow(r.ctx)

	status, list := r.rawGet("/api/v1/clusters/demo/connect")
	if status != 200 || !strings.Contains(string(list), `"name":"idle-source"`) {
		t.Fatalf("list: %d %s", status, list)
	}
	status, one := r.rawGet("/api/v1/clusters/demo/connect/main/idle-source")
	if status != 200 || !strings.Contains(string(one), `"name":"idle-source"`) {
		t.Fatalf("detail: %d %s", status, one)
	}
	for _, body := range [][]byte{list, one} {
		if strings.Contains(string(body), `"topics":null`) || strings.Contains(string(body), `"all_topics":null`) {
			t.Errorf("a null where a list is expected: %s", body)
		}
	}
	if !strings.Contains(string(one), `"all_topics":[]`) || !strings.Contains(string(one), `"topics":[]`) {
		t.Errorf("detail: %s", one)
	}
}

// Found on a real Connect: it lists the topics of a source once the source has written to
// them. A source that Koncierge reads before its first record has none; its topics must show
// at the reading that follows the first record, not five minutes later. A connector whose
// settings name its topics is not asked again at each reading for that.
func TestASourceShowsItsTopicsAtTheReadingAfterItsFirstRecord(t *testing.T) {
	f := connectfake.New()
	cfg := map[string]string{"connector.class": "org.apache.kafka.connect.file.FileStreamSourceConnector", "file": "/tmp/in.txt", "topic": "lines"}
	f.Add(connectfake.Spec{Name: "idle-source", Type: "source", Config: cfg})
	f.Add(connectfake.Spec{Name: "named-sink", Type: "sink", Config: map[string]string{"connector.class": "x.Sink", "topics": "lines"}})
	asked := map[string]int{}
	var mu sync.Mutex
	r := connectOn(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if strings.HasSuffix(req.URL.Path, "/topics") {
			mu.Lock()
			asked[req.URL.Path]++
			mu.Unlock()
		}
		f.ServeHTTP(w, req)
	}))
	r.c.readConnects(r.ctx, true)
	if its := r.connectList("?topic=lines").Items; len(its) != 1 || its[0].Name != "named-sink" {
		t.Fatalf("before the first record: %+v", its)
	}

	f.Add(connectfake.Spec{Name: "idle-source", Type: "source", Config: cfg, Topics: []string{"lines"}}) // the first record
	r.clk.Advance(31 * time.Second)
	r.c.readConnects(r.ctx, true)
	its := r.connectList("?topic=lines").Items
	if len(its) != 2 || its[0].Name != "idle-source" && its[1].Name != "idle-source" {
		t.Errorf("after the first record, at the next reading: %+v", its)
	}
	// Once it has topics, a connector is asked again in five minutes only.
	r.clk.Advance(31 * time.Second)
	r.c.readConnects(r.ctx, true)
	mu.Lock()
	defer mu.Unlock()
	if asked["/connectors/idle-source/topics"] != 2 || asked["/connectors/named-sink/topics"] != 1 {
		t.Errorf("Connect was asked for the topics: %v", asked)
	}
}
