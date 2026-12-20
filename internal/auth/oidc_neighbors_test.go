package auth

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"koncierge/internal/auth/oidctest"
	"koncierge/internal/store"
)

func TestOIDCOneSubjectOneName(t *testing.T) {
	ctx := context.Background()
	r := newOIDCRig(t, "koncierge-ops")
	if _, _, err := r.signIn(); err != nil {
		t.Fatal(err)
	}
	// The same person under the name of a super administrator.
	r.srv.Update(func(s *oidctest.Settings) { s.Name = "boss" })
	if _, _, err := r.signIn(); !errors.Is(err, ErrOIDCDenied) {
		t.Fatalf("got %v", err)
	}
	if _, err := r.st.User(ctx, "boss"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("an account was made: %v", err)
	}
	// The index backs the rule: the store refuses a second name for a bound subject.
	err := r.st.SaveUser(ctx, store.User{Name: "boss", Role: string(RoleOperator), Source: SourceOIDC, Subject: r.srv.URL + " sub-alice"})
	if err == nil {
		t.Error("the store took a subject twice")
	}
}

func TestOIDCAccountIsNotRechecked(t *testing.T) {
	ctx := context.Background()
	r := newOIDCRig(t, "koncierge-ops")
	u, rec, err := r.signIn()
	if err != nil || u.Role != RoleOperator {
		t.Fatalf("%+v %v", u, err)
	}
	raw, _, err := r.svc.CreateToken(ctx, "alice", "ci")
	if err != nil {
		t.Fatal(err)
	}
	// Long after any directory cadence, with no directory configured: the roles of the sign-in stand.
	r.clk.Advance(2 * time.Hour)
	if got, err := r.svc.Resolve(ctx, withSession(rec, "GET", "/")); err != nil || got.Role != RoleOperator {
		t.Errorf("session: %+v %v", got, err)
	}
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer "+raw)
	if got, err := r.svc.ResolveToken(ctx, req); err != nil || got.Role != RoleOperator {
		t.Errorf("token: %+v %v", got, err)
	}
}

func TestOIDCTokenIsBoundedBySessionMax(t *testing.T) {
	ctx := context.Background()
	r := newOIDCRig(t, "koncierge-ops")
	if _, _, err := r.signIn(); err != nil {
		t.Fatal(err)
	}
	_, tok, err := r.svc.CreateToken(ctx, "alice", "ci")
	if err != nil {
		t.Fatal(err)
	}
	if want := r.clk.Now().Add(r.svc.cfg.Session.Max).UnixMilli(); tok.ExpiresMs != want {
		t.Errorf("oidc token expires at %d, want %d", tok.ExpiresMs, want)
	}
	addLocal(t, r.st, "bob", RoleOperator, "a-long-enough-password")
	_, tok, err = r.svc.CreateToken(ctx, "bob", "ci")
	if want := r.clk.Now().Add(TokenLifetime).UnixMilli(); err != nil || tok.ExpiresMs != want {
		t.Errorf("local token expires at %d, want %d (%v)", tok.ExpiresMs, want, err)
	}
}

func TestOIDCRescueAccount(t *testing.T) {
	ctx := context.Background()
	r := newOIDCRig(t, "koncierge-ops")
	if err := r.svc.Bootstrap(ctx, rescuePassword); err != nil {
		t.Fatal(err)
	}
	if !r.svc.RescueOpen() {
		t.Fatal("the rescue account is not open in oidc mode")
	}
	rec := httptest.NewRecorder()
	u, err := r.svc.Login(ctx, rec, loginFrom("10.0.0.1"), "admin", rescuePassword)
	if err != nil || !u.Rescue || u.Role != RoleOperator {
		t.Fatalf("%+v %v", u, err)
	}
	if got, err := r.svc.Resolve(ctx, withSession(rec, "GET", "/")); err != nil || !got.Rescue {
		t.Errorf("the rescue session is not served: %+v %v", got, err)
	}
	// Nobody else signs in by password.
	addLocal(t, r.st, "bob", RoleOperator, "a-long-enough-password")
	if _, err := r.svc.Login(ctx, httptest.NewRecorder(), loginFrom("10.0.0.1"), "bob", "a-long-enough-password"); !errors.Is(err, ErrInvalid) {
		t.Errorf("password login of another account: %v", err)
	}
	if _, err := r.svc.Login(ctx, httptest.NewRecorder(), loginFrom("10.0.0.1"), "admin", "wrong-password-here"); !errors.Is(err, ErrInvalid) {
		t.Errorf("wrong rescue password: %v", err)
	}
}

func TestOIDCConfirmPassword(t *testing.T) {
	ctx := context.Background()
	r := newOIDCRig(t, "koncierge-ops")
	if _, _, err := r.signIn(); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.Bootstrap(ctx, rescuePassword); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.ConfirmPassword(ctx, loginFrom("10.0.0.1"), "alice", "anything-at-all-1"); !errors.Is(err, ErrOIDCNoPassword) || errors.Is(err, ErrUnavailable) {
		t.Errorf("oidc account: %v", err)
	}
	if err := r.svc.ConfirmPassword(ctx, loginFrom("10.0.0.1"), "alice", ""); !errors.Is(err, ErrOIDCNoPassword) {
		t.Errorf("oidc account, empty password: %v", err)
	}
	if err := r.svc.ConfirmPassword(ctx, loginFrom("10.0.0.1"), "admin", rescuePassword); err != nil {
		t.Errorf("rescue account: %v", err)
	}
}
