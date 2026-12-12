package clusters

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"koncierge/internal/registry"
)

// The screens of the registry draw from the collection: after a pass, no request reaches the registry when they are asked for, a
// registry that stops answering leaves them showing what was read, with the date it began to fail and why; and the text of a
// version, the one thing that is asked, is asked once.
func TestSchemaRoutesDrawFromTheCollection(t *testing.T) {
	r, stub := stateRig(t, 3)
	var list schemasOut
	if status := r.get("/api/v1/clusters/demo/schemas", &list); status != 200 || !list.Reading || len(list.Items) != 0 || list.Items == nil {
		t.Fatalf("before the first pass: %d %+v", status, list)
	}
	if n := stub.count(""); n != 0 {
		t.Fatalf("%d requests to the registry before any pass", n)
	}
	r.c.schemaPass(r.ctx)
	asked := stub.count("")
	list = schemasOut{}
	var sub subjectOut
	var topic struct {
		Items []topicSchemaOut `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/schemas", &list); status != 200 || list.Reading || len(list.Items) != 3 || list.Items[0].Level != "BACKWARD" || list.ReadAt == 0 || list.Listed != 3 || list.DetailKnown != 3 {
		t.Fatalf("list: %d %+v", status, list)
	}
	if status := r.get("/api/v1/clusters/demo/schemas/s0001-value", &sub); status != 200 || sub.Version != 1 || sub.ID != 7 || len(sub.Versions) != 1 || sub.Level.Effective != "BACKWARD" {
		t.Fatalf("subject: %d %+v", status, sub)
	}
	if status := r.get("/api/v1/clusters/demo/topics/s0001/schemas", &topic); status != 200 || len(topic.Items) != 1 || topic.Items[0].Role != "value" {
		t.Fatalf("topic: %d %+v", status, topic)
	}
	if got := stub.count(""); got != asked {
		t.Fatalf("the routes asked the registry: %d requests more", got-asked)
	}
	// the text: asked once, then kept
	var v versionOut
	if status := r.get("/api/v1/clusters/demo/schemas/s0001-value/versions/latest", &v); status != 200 || v.Version != 1 || v.Schema == "" {
		t.Fatalf("version: %d %+v", status, v)
	}
	text := stub.count("/subjects/s0001-value/versions/1")
	r.get("/api/v1/clusters/demo/schemas/s0001-value/versions/1", &v)
	if got := stub.count("/subjects/s0001-value/versions/1"); got != text || text != 1 {
		t.Errorf("the text was asked %d then %d times", text, got)
	}
	// the registry stops answering: what was read stays, dated, with its reason
	stub.mu.Lock()
	stub.down = true
	stub.mu.Unlock()
	r.c.schemaPass(r.ctx)
	list = schemasOut{}
	if status := r.get("/api/v1/clusters/demo/schemas", &list); status != 200 || len(list.Items) != 3 || list.StaleSince == 0 || list.StaleReason != "unreachable" {
		t.Errorf("after the registry stopped: %d since %d reason %q", status, list.StaleSince, list.StaleReason)
	}
	if status := r.get("/api/v1/clusters/demo/schemas/s0001-value", &sub); status != 200 || sub.StaleSince == 0 || sub.Version != 1 {
		t.Errorf("subject after: %d %+v", status, sub)
	}
}

// The texts that are kept are bounded: the one read longest ago goes first.
func TestSchemaTextsAreBounded(t *testing.T) {
	var tx schemaTexts
	for i := 0; i < schemaTextsMax+10; i++ {
		tx.put(textKey{"s", i}, schemaText{s: registry.Schema{Schema: strings.Repeat("x", 10)}})
	}
	if _, ok := tx.get(textKey{"s", 0}); ok {
		t.Error("the oldest text is still there")
	}
	if _, ok := tx.get(textKey{"s", schemaTextsMax + 9}); !ok || tx.order.Len() != schemaTextsMax {
		t.Errorf("%d texts", tx.order.Len())
	}
	tx.put(textKey{"big", 1}, schemaText{s: registry.Schema{Schema: strings.Repeat("y", schemaTextsBytes)}})
	if tx.bytes > schemaTextsBytes {
		t.Errorf("%d bytes", tx.bytes)
	}
}

// "Try again" reads the registry now and answers when it is done; a second call within ten seconds is told to wait.
func TestSchemaRefreshReadsNowAndIsThrottled(t *testing.T) {
	r, stub := stateRig(t, 2)
	var out schemaRefreshOut
	post := func() int {
		status, body := r.post("/api/v1/clusters/demo/schemas/refresh", nil)
		out = schemaRefreshOut{}
		json.Unmarshal(body, &out)
		return status
	}
	if status := post(); status != 200 || out.ReadAt == 0 || out.DoneAt == 0 || stub.count("/subjects") == 0 {
		t.Fatalf("first: %d %+v", status, out)
	}
	before := stub.count("")
	r.clk.Advance(3 * time.Second)
	if status := post(); status != 429 || stub.count("") != before {
		t.Errorf("second: %d, %d requests more", status, stub.count("")-before)
	}
	r.clk.Advance(8 * time.Second)
	if status := post(); status != 200 {
		t.Errorf("after the wait: %d", status)
	}
	plain := newRig(t)
	if status, _ := plain.post("/api/v1/clusters/demo/schemas/refresh", nil); status != 404 {
		t.Errorf("a cluster without a registry: %d", status)
	}
}
