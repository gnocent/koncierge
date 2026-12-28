package clusters

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/auth"
)

// "My actions" answers a cluster one has no role on and a name that is none alike; a chosen cluster leaves the connections
// and the rights unread; the save of a
// dashboard is on its cluster, under the bare name too when no cluster is chosen.
func TestAuditGesturesScopeLeaks(t *testing.T) {
	r := serveRoles(t, localClusters)
	r.addLocal("dana", auth.RoleOperator, map[string]auth.Role{"c": auth.RoleNone})
	for _, target := range []string{"a", "a/"} { // the bare name of an older line, and the form of today
		if err := r.st.Audit(context.Background(), "zed", "dashboard.save", target, nil); err != nil {
			t.Fatal(err)
		}
	}
	s := r.must("dana", localPassword)
	for _, path := range []string{"/api/v1/audit/gestures/mine", "/api/v1/audit/summary?mine=1", "/api/v1/audit/mine"} {
		sep := "?"
		if strings.Contains(path, "?") {
			sep = "&"
		}
		hidden, a := s.do("GET", path+sep+"cluster=c", nil)
		unknown, b := s.do("GET", path+sep+"cluster=ghost", nil)
		if hidden != 404 || unknown != 404 || a != b {
			t.Errorf("%s: hidden %d %s, unknown %d %s", path, hidden, a, unknown, b)
		}
	}
	read := func(query string) (auditGesturesAnswer, string) {
		t.Helper()
		status, body := s.do("GET", "/api/v1/audit/gestures"+query, nil)
		a := auditGesturesAnswer{gestureRowsAnswer: &gestureRowsAnswer{}}
		if status != 200 || json.Unmarshal([]byte(body), &a) != nil {
			t.Fatalf("%s: %d %s", query, status, body)
		}
		return a, body
	}
	a, body := read("?by=cluster")
	if !slices.Contains(gestureKeys(a.gestureRowsAnswer), ":a") || a.Logins == nil {
		t.Errorf("every cluster: %s", body)
	}
	if _, has := a.Natures["change"]; has {
		t.Errorf("changes are not read here: %s", body)
	}
	a, body = read("?by=cluster&cluster=a")
	if !slices.Equal(gestureKeys(a.gestureRowsAnswer), []string{":a"}) || a.Total != 1 {
		t.Errorf("cluster a: %s", body)
	}
	if a.Logins != nil || a.Rights != nil {
		t.Errorf("connections and rights under a cluster: %s", body)
	}
}
