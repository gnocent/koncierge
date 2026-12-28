package clusters

import (
	"encoding/json"
	"strings"
	"testing"
)

// The usual values in the lists, the headers and the flow: live only, from the pass the background reads.

func TestUsualIsServedByTheListsTheHeadersAndTheFlow(t *testing.T) {
	r := usualRig(t)
	r.run(9)
	topics := func() map[string]topicOut {
		var l struct {
			Items []topicOut `json:"items"`
		}
		if s := r.get("/api/v1/clusters/demo/topics", &l); s != 200 {
			t.Fatalf("topics: %d", s)
		}
		m := map[string]topicOut{}
		for _, o := range l.Items {
			m[o.Name] = o
		}
		return m
	}
	groups := func() map[string]groupOut {
		var l struct {
			Items []groupOut `json:"items"`
		}
		if s := r.get("/api/v1/clusters/demo/groups", &l); s != 200 {
			t.Fatalf("groups: %d", s)
		}
		m := map[string]groupOut{}
		for _, o := range l.Items {
			m[o.Name] = o
		}
		return m
	}
	// The first call starts the pass and does not wait for it: nothing yet.
	if o := topics()["orders"]; o.Name == "" || o.Usual != nil {
		t.Fatalf("orders before the pass = %+v", o)
	}
	r.c.bgWG.Wait()

	// The topic list and the header of a topic.
	orders := topics()
	u := orders["orders"].Usual
	if u == nil || u.Rate == nil || u.Rate.Value == nil || !usualNear(*u.Rate.Value, 23) || !usualNear(*u.Rate.Now, 500) || u.Rate.Days != 7 {
		t.Fatalf("orders = %+v, want the usual 23 (the clock has moved on: the last hour is wholly of the hour 13) and 500 now over 7 days", u)
	}
	for name, o := range orders {
		if name != "orders" && o.Usual != nil {
			t.Errorf("topic %s has a usual and no series: %+v", name, o.Usual)
		}
	}
	var topic struct {
		Summary topicOut `json:"summary"`
	}
	r.get("/api/v1/clusters/demo/topics/orders", &topic)
	if topic.Summary.Usual == nil || topic.Summary.Usual.Rate == nil || topic.Summary.Usual.Rate.Value == nil {
		t.Fatalf("topic header = %+v", topic.Summary.Usual)
	}

	// The group list and the header of a group.
	g := groups()["billing"].Usual
	if g == nil || g.Read == nil || !usualNear(*g.Read.Value, 25) || g.Lag == nil || !usualNear(*g.Lag.Value, 1130) || !usualNear(*g.Lag.Now, 5000) ||
		g.ReadP95 == nil || !usualNear(*g.ReadP95.Value, 25) || g.ReadP95.Days != 7 || g.ReadP95.Now != nil {
		t.Fatalf("billing = %+v", g)
	}
	var group struct {
		Summary groupOut `json:"summary"`
	}
	r.get("/api/v1/clusters/demo/groups/billing", &group)
	if group.Summary.Usual == nil || group.Summary.Usual.Read == nil {
		t.Fatalf("group header = %+v", group.Summary.Usual)
	}

	// The flow: by node id, the nodes of one topic and of one group.
	for _, q := range []struct{ query, id string }{{"topic=orders", "t:orders"}, {"group=billing", "g:billing"}} {
		var f struct {
			Usual map[string]json.RawMessage `json:"usual"`
		}
		r.get("/api/v1/clusters/demo/flow?"+q.query, &f)
		if _, ok := f.Usual[q.id]; !ok {
			t.Errorf("flow %s: usual = %v, want an entry %s", q.query, f.Usual, q.id)
		}
	}

	// The exact shape.
	code, body := r.rawGet("/api/v1/clusters/demo/topics?q=orders")
	if code != 200 || !strings.Contains(string(body), `"usual":{"rate":{"value":23,"now":500,"days":7,"weekly":true}}`) {
		t.Errorf("topics JSON: %s", body)
	}
	code, body = r.rawGet("/api/v1/clusters/demo/groups?q=billing")
	if code != 200 || !strings.Contains(string(body), `"usual":{"read":{"value":25,"now":25,"days":7,"weekly":true},"lag":{"value":1130,"now":5000,"days":7,"weekly":true},"read_p95":{"value":25,"days":7}}`) {
		t.Errorf("groups JSON: %s", body)
	}

	// A view at a date has none: the usual is of now.
	if p := r.c.usualFor(&view{Live: false}); p != nil {
		t.Errorf("a view at a date has the pass %v", p)
	}
}
