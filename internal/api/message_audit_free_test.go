package api

import (
	"encoding/json"
	"testing"

	"koncierge/internal/auth"
)

// An entry of a mail without cluster is read by its author and the super administrators only.
func TestMessageEntryWithoutClusterIsForItsAuthor(t *testing.T) {
	free := json.RawMessage(`{"recipients":["x@example"],"clusters":[]}`)
	op := auth.User{Name: "o", Role: auth.RoleOperator}
	for _, c := range []struct {
		who        auth.User
		actor, act string
		hidden     bool
	}{
		{op, "o", "alert.message", false},
		{op, "someone", "alert.message", true},
		{op, "someone", "alert.message_export", true},
		{auth.User{Name: "s", Super: true}, "someone", "alert.message", false},
		{op, "someone", "user.add", false},
	} {
		if got := messageEntryHidden(c.who, c.actor, c.act, free); got != c.hidden {
			t.Errorf("%s by %s read by %s: hidden %v, want %v", c.act, c.actor, c.who.Name, got, c.hidden)
		}
	}
}
