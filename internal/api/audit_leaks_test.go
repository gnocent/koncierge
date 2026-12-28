package api

import (
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// The arguments of a call of a tool name no cluster that the reader has no role on; a message that names a cluster gone from
// the configuration is read by its author and the super administrators only, as on the screen of the messages.
func TestAuditHidesArgumentsAndRemovedClusters(t *testing.T) {
	dana := auth.User{Name: "dana", Role: auth.RoleOperator, Clusters: map[string]auth.Role{"c": auth.RoleNone}}
	for _, details := range []string{`{"args":{"cluster":["c"]}}`, `{"args":{"cluster":["a","c"]}}`, `{"args":{"clusters":"c"}}`, `{"args":{"clusters":["c"]}}`} {
		if got := string(visibleClusters(dana, json.RawMessage(details))); strings.Contains(got, `"c"`) {
			t.Errorf("%s: %s", details, got)
		}
	}
	rd := AuditReader{me: dana, known: func(id string) bool { return id == "a" }}
	e := store.AuditEntry{Actor: "ann", Action: "alert.message", Details: json.RawMessage(`{"clusters":["a","gone"]}`)}
	if rd.Keep(e) {
		t.Error("a removed cluster is read by another operator")
	}
	if e.Actor = "dana"; !rd.Keep(e) {
		t.Error("the author does not read their message")
	}
}
