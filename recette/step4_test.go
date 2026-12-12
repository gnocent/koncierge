//go:build bench

package recette

import (
	"math"
	"testing"
	"time"

	"koncierge/internal/diag"
)

func flowNode(nodes []diag.FlowNode, id string) *diag.FlowNode {
	for i := range nodes {
		if nodes[i].ID == id {
			return &nodes[i]
		}
	}
	return nil
}

// TestC3Flow is criterion 3 on the bench: which topics are read, the rate of
// clickstream, the state of the groups.
func TestC3Flow(t *testing.T) {
	s := start(t, "auth:\n  mode: none\n", fastCluster("banc"))
	c := s.client()
	var f diag.Flow
	// The rate needs a few samples, the growing lag eight of them.
	waitFor(t, "the flow", 60*time.Second, func() bool {
		if c.get("/api/v1/clusters/banc/flow", &f) != 200 {
			return false
		}
		g := flowNode(f.Groups, "gf:clickstream")
		n := flowNode(f.Topics, "f:clickstream")
		return g != nil && g.State == diag.StateBad && n != nil && n.Rate > 0
	})
	// Lit ones: orders, clickstream, payments.
	for _, id := range []string{"f:orders", "f:clickstream", "f:payments"} {
		if n := flowNode(f.Topics, id); n == nil || n.Readers == 0 {
			t.Errorf("%s is read: %+v", id, n)
		}
	}
	for _, id := range []string{"f:audit-log", "f:legacy-events", "f:hot-events"} {
		if n := flowNode(f.Topics, id); n == nil || n.Readers != 0 {
			t.Errorf("%s stands alone: %+v", id, n)
		}
	}
	if n := flowNode(f.Topics, "f:__consumer_offsets"); n != nil {
		t.Errorf("internal topic in the flow: %+v", n)
	}
	// The rate settles over the window: 60 msg/s within 10 %.
	waitFor(t, "the rate of clickstream", 60*time.Second, func() bool {
		c.get("/api/v1/clusters/banc/flow", &f)
		return math.Abs(flowNode(f.Topics, "f:clickstream").Rate-60) <= 6
	})
	if g := flowNode(f.Groups, "gf:billing"); g == nil || g.State != diag.StateOK || g.Members != 2 {
		t.Errorf("billing: %+v", g)
	}
	if g := flowNode(f.Groups, "gf:analytics"); g == nil || g.State != diag.StateBad {
		t.Errorf("analytics, stopped: %+v", g)
	}
	if g := flowNode(f.Groups, "gf:clickstream"); g == nil || g.State != diag.StateBad {
		t.Errorf("clickstream-agg: %+v", g)
	}

	// Zoom: the topic and its groups, with the members.
	var topic diag.Flow
	if status := c.get("/api/v1/clusters/banc/flow?topic=orders", &topic); status != 200 {
		t.Fatalf("flow of orders: %d", status)
	}
	if b := flowNode(topic.Groups, "g:billing"); b == nil || b.Members != 2 || flowNode(topic.Groups, "g:analytics") == nil {
		t.Errorf("groups of orders: %+v", topic.Groups)
	}

	var hits struct {
		Items []struct {
			Kind, Value string
		} `json:"items"`
	}
	if status := c.get("/api/v1/search?q=clickstream", &hits); status != 200 {
		t.Fatalf("search: %d", status)
	}
	kinds := map[string]bool{}
	for _, h := range hits.Items {
		kinds[h.Kind+":"+h.Value] = true
	}
	if !kinds["topic:clickstream"] || !kinds["group:clickstream-agg"] {
		t.Errorf("search: %+v", hits.Items)
	}
}
