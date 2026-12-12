package auth

import (
	"context"
	"errors"
	"testing"

	"koncierge/internal/auth/ldaptest"
	"koncierge/internal/store"
)

// The names that the audit trail keeps for what Koncierge does by itself are never an account: a person of the directory who bears
// one is refused at sign-in and gets no account, and the name is not a person for a platform access either.
func TestADirectoryPersonNamedLikeTheMachineGetsNoAccount(t *testing.T) {
	ctx := context.Background()
	r := newRescueRig(t)
	// The others sign in as before.
	if _, _, err := r.login("alice", ldaptest.AlicePassword); err != nil {
		t.Errorf("alice: %v", err)
	}
	for _, name := range []string{"system", "cli", "platform", "koncierge", "System"} {
		r.srv.AddPerson(name, "reserved-password", ldaptest.OperatorGroupDN)
		if _, _, err := r.login(name, "reserved-password"); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s signed in: %v", name, err)
		}
		if _, err := r.st.User(ctx, name); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("an account was made for %s: %v", name, err)
		}
		if !ReservedName(name) {
			t.Errorf("%s is not reserved", name)
		}
		if p := r.svc.person(ctx, name); p.found || p.unreachable {
			t.Errorf("%s is a person for a platform access: %+v", name, p)
		}
	}
	for _, name := range []string{"admin", "alice", "systems", "t.durand"} {
		if ReservedName(name) {
			t.Errorf("%s is reserved", name)
		}
	}
}
