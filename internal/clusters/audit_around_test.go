package clusters

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth"
)

// One answer for the clusters where the caller has a role; a gesture is linked for whoever may read it, and nobody else.
func TestAuditAround(t *testing.T) {
	var yaml strings.Builder
	yaml.WriteString("auth:\n  mode: local\nclusters:\n")
	for i := range 40 {
		fmt.Fprintf(&yaml, "  - {id: c%02d, sim: small, actions: {enabled: true}}\n", i)
	}
	r := serveRoles(t, yaml.String())
	defer func(d time.Duration) { auditAroundWait = d }(auditAroundWait)
	auditAroundWait = time.Minute
	ctx := context.Background()
	r.addLocal("dana", auth.RoleOperator, nil)
	r.addLocal("rita", auth.RoleNone, map[string]auth.Role{"c01": auth.RoleReader})
	now := r.clk.Now()
	res, err := r.st.Meta.ExecContext(ctx, `INSERT INTO audit(ts, actor, action, target, details) VALUES (?, 'dana', 'action.topic.delete', 'c00/orders', '{}')`,
		now.Add(-time.Minute).UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	entry, _ := res.LastInsertId()
	type answer struct {
		Events struct {
			Told []aroundTold `json:"told"`
		} `json:"events"`
		Alerts     []aroundAlert `json:"alerts"`
		Operations []aroundOperation
		Away       []string     `json:"away"`
		Links      []aroundLink `json:"links"`
	}
	read := func(name string) (answer, string, time.Duration) {
		t.Helper()
		who := r.must(name, localPassword)
		start := time.Now()
		status, body := who.do("GET", fmt.Sprintf("/api/v1/audit/around?entry=%d", entry), nil)
		took := time.Since(start)
		var a answer
		if err := json.Unmarshal([]byte(body), &a); err != nil || status != 200 {
			t.Fatalf("%s: %d %s", name, status, body)
		}
		return a, body, took
	}
	a, body, cold := read("dana")
	_, _, hot := read("dana")
	t.Logf("40 clusters: cold %v, hot %v, %d bytes", cold, hot, len(body))
	if len(a.Away) != 0 || hot > 500*time.Millisecond {
		t.Errorf("away %v, hot %v", a.Away, hot)
	}
	// A reader of one cluster: nothing of the others, nor of a gesture of somebody else.
	a, body, _ = read("rita")
	if len(a.Links) != 0 || strings.Contains(body, `"c00"`) || strings.Contains(body, `"c02"`) {
		t.Errorf("reader of c01: %s", body)
	}
}
