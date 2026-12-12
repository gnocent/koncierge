package auth

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"koncierge/internal/store"
)

// failDeletes makes the deletion of sessions impossible, as on a full disk;
// stop lifts it.
func failDeletes(t *testing.T, svc *Service) (stop func()) {
	t.Helper()
	ctx := context.Background()
	if _, err := svc.st.Meta.ExecContext(ctx, `CREATE TRIGGER no_delete_session BEFORE DELETE ON session BEGIN SELECT RAISE(ABORT, 'database or disk is full'); END`); err != nil {
		t.Fatal(err)
	}
	return func() {
		if _, err := svc.st.Meta.ExecContext(ctx, `DROP TRIGGER no_delete_session`); err != nil {
			t.Fatal(err)
		}
	}
}

// A logout whose deletion fails (a full disk) still logs out: the session
// stays in the base, but whoever holds the cookie is refused at once, the
// deletion is tried again once a minute, and done when the disk works again.
func TestLogoutRefusesTheSessionWhenItsDeletionFails(t *testing.T) {
	ctx := context.Background()
	svc, st, clk := newTestService(t, authConfig(ModeLocal))
	addLocal(t, st, "alice", RoleOperator, "a-long-enough-pw")
	open := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		if _, err := svc.Login(ctx, rec, loginFrom("10.0.0.1"), "alice", "a-long-enough-pw"); err != nil {
			t.Fatal(err)
		}
		return rec
	}
	out, other := open(), open()
	r, rOther := withSession(out, "POST", "/api/v1/logout"), withSession(other, "GET", "/")
	stop := failDeletes(t, svc)

	svc.Logout(ctx, httptest.NewRecorder(), r)
	if _, err := svc.Resolve(ctx, r); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("session logged out, not deleted: %v", err)
	}
	if _, err := svc.st.SessionByHash(ctx, SessionHash(r)); err != nil {
		t.Fatalf("the failing deletion was expected to leave the session in the base: %v", err)
	}
	if _, err := svc.Resolve(ctx, rOther); err != nil {
		t.Errorf("another session of the account is refused: %v", err)
	}

	// The disk works again, but the next try comes only a minute after the last: still refused, still stored.
	stop()
	clk.Advance(touchInterval - time.Second)
	if _, err := svc.Resolve(ctx, r); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("within the minute: %v", err)
	}
	if _, err := svc.st.SessionByHash(ctx, SessionHash(r)); err != nil {
		t.Errorf("deletion tried again before a minute: %v", err)
	}
	// A minute after: the request that presents the session finishes the deletion.
	clk.Advance(2 * time.Second)
	if _, err := svc.Resolve(ctx, r); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("after the minute: %v", err)
	}
	if _, err := svc.st.SessionByHash(ctx, SessionHash(r)); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("session still stored after the retry: %v", err)
	}
	if n := len(svc.ending); n != 0 {
		t.Errorf("%d sessions still to delete in memory", n)
	}
}

// With the deletion working, a logout leaves nothing in memory.
func TestLogoutLeavesNothingToDelete(t *testing.T) {
	ctx := context.Background()
	svc, st, _ := newTestService(t, authConfig(ModeLocal))
	addLocal(t, st, "alice", RoleOperator, "a-long-enough-pw")
	rec := httptest.NewRecorder()
	if _, err := svc.Login(ctx, rec, loginFrom("10.0.0.1"), "alice", "a-long-enough-pw"); err != nil {
		t.Fatal(err)
	}
	r := withSession(rec, "POST", "/api/v1/logout")
	svc.Logout(ctx, httptest.NewRecorder(), r)
	if _, err := svc.Resolve(ctx, r); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal(err)
	}
	if n := len(svc.ending); n != 0 {
		t.Errorf("%d sessions in memory", n)
	}
}
