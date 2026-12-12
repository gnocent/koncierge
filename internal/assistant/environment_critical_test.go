package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/auth"
)

// list_clusters and cluster_status say the environment and the priority of a cluster; a cluster that
// declares none says an empty environment and the last rank.
func TestTheToolsSayTheEnvironmentOfTheClusters(t *testing.T) {
	b := newBench(t, "clusters:\n  - {id: prod, sim: small, environment: production}\n  - {id: dev, sim: small, environment: development}\n  - {id: none, sim: small}\n")
	b.collect(4)
	want := map[string][2]any{"prod": {"production", 1.0}, "dev": {"development", 6.0}, "none": {"", 7.0}}
	list, _ := b.run("list_clusters", `{}`)["clusters"].([]any)
	if len(list) != 3 {
		t.Fatalf("clusters: %v", list)
	}
	for _, c := range list {
		m := c.(map[string]any)
		if w := want[m["id"].(string)]; m["environment"] != w[0] || m["priority"] != w[1] {
			t.Errorf("list_clusters %v: %v %v", m["id"], m["environment"], m["priority"])
		}
	}
	for id, w := range want {
		m := b.run("cluster_status", `{"cluster":"`+id+`"}`)
		if m["environment"] != w[0] || m["priority"] != w[1] {
			t.Errorf("cluster_status %s: %v %v", id, m["environment"], m["priority"])
		}
	}
}

// The tools tell what an operator marked critical, and filter on it; they have no tool to write it.
func TestTheToolsReadTheCriticalMark(t *testing.T) {
	b := newBench(t, "clusters:\n  - {id: demo, sim: small}\n")
	b.collect(4)
	var groups struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	b.apiGet("/clusters/demo/groups", &groups)
	if len(groups.Items) == 0 {
		t.Fatal("no group")
	}
	group := groups.Items[0].Name
	ctx := context.Background()
	for _, p := range []string{"/api/v1/clusters/demo/topics/orders/critical", "/api/v1/clusters/demo/groups/" + group + "/critical"} {
		if code, body, err := b.srv.Call(ctx, operator, "PUT", p, map[string]any{"critical": true}); err != nil || code != 200 {
			t.Fatalf("PUT %s: %d %s %v", p, code, body, err)
		}
	}
	topics := b.run("list_topics", `{"cluster":"demo","critical":true}`)
	if got := names(topics["topics"], "name"); len(got) != 1 || got[0] != "orders" || topics["topics"].([]any)[0].(map[string]any)["critical"] != true {
		t.Errorf("list_topics critical: %v", topics["topics"])
	}
	if _, ok := topics["topics_in_cluster"]; ok {
		t.Error("a filtered list says it counts the topics of the cluster")
	}
	for _, it := range b.run("list_topics", `{"cluster":"demo"}`)["topics"].([]any) {
		m := it.(map[string]any)
		if (m["critical"] == true) != (m["name"] == "orders") {
			t.Errorf("list_topics %v: critical %v", m["name"], m["critical"])
		}
	}
	if d := b.run("topic_detail", `{"cluster":"demo","topic":"orders"}`); d["critical"] != true {
		t.Errorf("topic_detail orders: %v", d["critical"])
	}
	if d := b.run("topic_detail", `{"cluster":"demo","topic":"payments"}`); d["critical"] != nil {
		t.Errorf("topic_detail payments: %v", d["critical"])
	}
	gs := b.run("list_groups", `{"cluster":"demo","critical":true}`)
	if got := names(gs["groups"], "name"); len(got) != 1 || got[0] != group || gs["groups"].([]any)[0].(map[string]any)["critical"] != true {
		t.Errorf("list_groups critical: %v", gs["groups"])
	}
	if d := b.run("group_detail", `{"cluster":"demo","group":"`+group+`"}`); d["critical"] != true {
		t.Errorf("group_detail: %v", d["critical"])
	}
	// Nothing writes the mark from the assistant: every tool, run with the arguments a person would give,
	// calls the API without writing the mark (a write on a .../critical route is a failure).
	rec := &recorder{inner: b.srv}
	cat := New(rec)
	every := `{"cluster":"demo","topic":"orders","group":"` + group + `","broker":1,"critical":true,"q":"orders","screen":"topic","scope":"broker","name":"1","resource":"topic:orders","principal":"ops"}`
	for _, tool := range cat.Tools() {
		cat.Run(ctx, b.env(operator), tool.Name, json.RawMessage(every)) // the answer does not matter, the calls do
	}
	if len(rec.calls) == 0 {
		t.Fatal("the tools made no call")
	}
	for _, c := range rec.calls {
		if c.method != "GET" && strings.Contains(c.target, "/critical") {
			t.Errorf("a tool writes the mark: %s %s", c.method, c.target)
		}
	}
}

// recorder is a Caller that remembers what is asked of the API and passes it on.
type recorder struct {
	inner Caller
	calls []struct{ method, target string }
}

func (r *recorder) Call(ctx context.Context, u auth.User, method, target string, body any) (int, []byte, error) {
	r.calls = append(r.calls, struct{ method, target string }{method, target})
	return r.inner.Call(ctx, u, method, target, body)
}
