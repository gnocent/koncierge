package clusters

import (
	"encoding/json"
	"testing"

	"koncierge/internal/store"
)

func TestGestureSaysWhichElectionOfLeaders(t *testing.T) {
	for _, c := range []struct{ action, details, want string }{
		{"action.placement.leaders", `{}`, ""},
		{"action.placement.leaders", `{"after":{"leader_spread":{"1":2}}}`, "balance"},
		{"action.failed.placement.leaders", `{"away":[2]}`, "away"},
		{"action.placement.leaders", `{"away":[],"after":{}}`, ""},
		{"action.topic.delete", `{"away":[2]}`, ""},
	} {
		e := store.AuditEntry{Action: c.action, Details: json.RawMessage(c.details)}
		if got := openedGesture(e, "").Entry.Leaders; got != c.want {
			t.Errorf("%s %s: %q, want %q", c.action, c.details, got, c.want)
		}
	}
}
