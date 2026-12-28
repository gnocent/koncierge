package clusters

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"koncierge/internal/auth"
)

// A name typed at the login in another case is that of the account, listed or known from its logins.
func TestAuditGesturesNameTypedInAnotherCase(t *testing.T) {
	r := serveRoles(t, localClusters)
	ctx := context.Background()
	r.addLocal("dana", auth.RoleOperator, nil)
	for _, e := range []struct{ actor, action string }{
		{"Dana", "login.failure"}, {"jdoe", "login"}, {"JDoe", "login.failure"},
	} {
		if err := r.st.Audit(ctx, e.actor, e.action, "10.0.0.1", nil); err != nil {
			t.Fatal(err)
		}
	}
	status, body := r.must("dana", localPassword).do("GET", "/api/v1/audit/gestures", nil)
	a := auditGesturesAnswer{gestureRowsAnswer: &gestureRowsAnswer{}}
	if err := json.Unmarshal([]byte(body), &a); err != nil || status != 200 {
		t.Fatalf("%d %s", status, body)
	}
	if got := gestureKeys(a.gestureRowsAnswer); !slices.Equal(got, []string{"person:dana", "person:jdoe"}) || a.People != 2 {
		t.Errorf("%v, %d people", got, a.People)
	}
}

// Only a change of role that raised one gives a right.
func TestGivesRight(t *testing.T) {
	r := serveRoles(t, localClusters)
	ctx := context.Background()
	r.addLocal("dana", auth.RoleOperator, nil)
	for _, e := range []struct{ to, details string }{
		{"removed", `{"role":"none","before":{"role":"operator"}}`},
		{"same", `{"role":"operator","before":{"role":"operator"}}`},
		{"lowered", `{"role":"reader","clusters":{"a":"operator"},"before":{"role":"operator"}}`},
		{"unkept", `{"role":"operator"}`},
		{"raised", `{"role":"operator","before":{"role":"reader"}}`},
		{"onone", `{"role":"reader","clusters":{"a":"operator"},"before":{"role":"reader"}}`},
		{"unrestricted", `{"role":"operator","before":{"role":"operator","clusters":{"a":"none"}}}`},
	} {
		if err := r.st.Audit(ctx, "cli", "user.role", e.to, json.RawMessage(e.details)); err != nil {
			t.Fatal(err)
		}
	}
	status, body := r.must("dana", localPassword).do("GET", "/api/v1/audit/gestures", nil)
	a := auditGesturesAnswer{gestureRowsAnswer: &gestureRowsAnswer{}}
	if err := json.Unmarshal([]byte(body), &a); err != nil || status != 200 || a.Rights == nil {
		t.Fatalf("%d %s", status, body)
	}
	var got []string
	for _, x := range a.Rights.Entries {
		got = append(got, x.To)
	}
	slices.Sort(got)
	if want := []string{"onone", "raised", "unrestricted"}; !slices.Equal(got, want) || a.Rights.Total != 3 {
		t.Errorf("%v, want %v", got, want)
	}
}

// The moment links no change of role that lowered one.
func TestAuditMomentNoRightGiven(t *testing.T) {
	var l momentLog
	l.put(0, "eve", "login", "", "")
	l.put(5, "cli", "user.role", "mallory", `{"role":"none","before":{"role":"operator"}}`)
	got := auditMoment(l.entries, newOnly("eve"), true)
	if got == nil || got.Gives != nil {
		t.Fatalf("got %+v", got)
	}
}
