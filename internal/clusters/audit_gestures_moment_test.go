package clusters

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"koncierge/internal/auth"
)

// The moment is told by the routes of the journal from what the caller reads, and by neither "my actions" nor one access.
func TestAuditGesturesMoment(t *testing.T) {
	r := serveRoles(t, localClusters)
	ctx := context.Background()
	r.addLocal("dana", auth.RoleOperator, nil)
	r.addLocal("olga", auth.RoleNone, map[string]auth.Role{"a": auth.RoleOperator})
	now := r.clk.Now()
	put := func(before time.Duration, actor, action, target, details string) {
		t.Helper()
		if _, err := r.st.Meta.ExecContext(ctx, `INSERT INTO audit(ts, actor, action, target, details) VALUES (?, ?, ?, ?, ?)`,
			now.Add(-before).UnixMilli(), actor, action, target, details); err != nil {
			t.Fatal(err)
		}
	}
	for _, who := range []string{"carol", "dana"} { // a journal old enough to judge, where the reader has written
		put(40*24*time.Hour, who, "action.topic.config", "a/orders", "{}")
	}
	for range 3 {
		put(50*time.Minute, "Rescue", "login.failure", "10.0.0.9", "{}")
	}
	put(49*time.Minute, "rescue", "login.rescue", "", "{}")
	put(49*time.Minute, "rescue", "login", "", `{"ip":"10.0.0.9"}`)
	put(30*time.Minute, "cli", "user.role", "mallory", operatorGiven)
	put(20*time.Minute, "mallory", "action.topic.delete", "a/orders", "{}")

	read := func(name, path string) (*AuditMoment, string) {
		t.Helper()
		status, body := r.must(name, localPassword).do("GET", "/api/v1/audit/gestures"+path, nil)
		var a struct {
			Moment *AuditMoment `json:"moment"`
		}
		if err := json.Unmarshal([]byte(body), &a); err != nil || status != 200 {
			t.Fatalf("%s%s: %d %s", name, path, status, body)
		}
		return a.Moment, body
	}
	m, body := read("dana", "")
	if m == nil || m.Actor != "rescue" || m.Refused != 3 || m.Entered == nil || !m.Entered.Rescue || m.Entered.IP != "10.0.0.9" ||
		m.Gives == nil || m.Gives.To != "mallory" || m.Then == nil || m.Then.Cluster != "a" || len(m.Links) != 2 {
		t.Errorf("operator by default: %s", body)
	}
	for _, path := range []string{"/mine", "?platform=chatops"} {
		if m, body = read("dana", path); m != nil {
			t.Errorf("%s: %s", path, body)
		}
	}
	// Who reads no connection gets the first gesture of a new account, and nothing of who got in.
	m, body = read("olga", "")
	if m == nil || m.Actor != "mallory" || !m.New || m.Entered != nil || m.Gives != nil || strings.Contains(body, "10.0.0.9") {
		t.Errorf("operator of a: %s", body)
	}
}
