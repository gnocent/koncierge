package api

import (
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/config"
)

// GET /api/v1/session and the login say whether the caller reads the masked
// fields in the clear: true for an account named in masking.exempt.users, false
// for the others, for a caller without a session, and in mode none.
func TestSessionSaysWhetherTheCallerIsUnmasked(t *testing.T) {
	e := localEnv(t)
	e.srv.auth.SetMasking(config.Masking{Exempt: config.MaskExempt{Users: []string{"alice"}}})
	e.addLocal("alice", auth.RoleReader)
	e.addLocal("bob", auth.RoleOperator)

	for name, want := range map[string]bool{"alice": true, "bob": false} {
		cookie, _, code := e.login(name, testPassword)
		if code != 200 {
			t.Fatalf("login %s: %d", name, code)
		}
		if got := e.session(cookie).Unmasked; got != want {
			t.Errorf("session of %s: unmasked %v, want %v", name, got, want)
		}
	}
	if e.session(nil).Unmasked {
		t.Error("a caller without a session is unmasked")
	}

	none := newEnv(t, authConfig(auth.ModeNone), Options{})
	none.srv.auth.SetMasking(config.Masking{Exempt: config.MaskExempt{Users: []string{"anonymous"}}})
	if none.session(nil).Unmasked {
		t.Error("mode none: unmasked")
	}
}
