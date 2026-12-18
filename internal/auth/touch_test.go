package auth

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// failWrites makes the activity of sessions and tokens impossible to write,
// as on a full disk, whatever else meta.db accepts; stop lifts it.
func failWrites(t *testing.T, svc *Service) (stop func()) {
	t.Helper()
	ctx := context.Background()
	for _, q := range []string{
		`CREATE TRIGGER no_touch_session BEFORE UPDATE OF last_seen_ms ON session BEGIN SELECT RAISE(ABORT, 'database or disk is full'); END`,
		`CREATE TRIGGER no_touch_token BEFORE UPDATE OF last_used_ms ON api_token BEGIN SELECT RAISE(ABORT, 'database or disk is full'); END`,
	} {
		if _, err := svc.st.Meta.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	return func() {
		for _, q := range []string{`DROP TRIGGER no_touch_session`, `DROP TRIGGER no_touch_token`} {
			if _, err := svc.st.Meta.ExecContext(ctx, q); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// syncBuffer is a log destination that tests read while the service writes.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// A valid session whose activity cannot be written is served; it is logged
// once a minute, the write is tried again after that, and the idle timeout
// keeps counting from the last activity that was written.
func TestSessionServedWhenItsActivityCannotBeWritten(t *testing.T) {
	ctx := context.Background()
	svc, st, clk := newTestService(t, authConfig(ModeLocal))
	var logs syncBuffer
	svc.log = slog.New(slog.NewTextHandler(&logs, nil))
	addLocal(t, st, "alice", RoleOperator, "a-long-enough-pw")
	rec := httptest.NewRecorder()
	if _, err := svc.Login(ctx, rec, loginFrom("10.0.0.1"), "alice", "a-long-enough-pw"); err != nil {
		t.Fatal(err)
	}
	r := withSession(rec, "GET", "/api/v1/summary")
	stop := failWrites(t, svc)

	clk.Advance(2 * touchInterval)
	for i := 0; i < 5; i++ { // five requests in the same minute
		if u, err := svc.Resolve(ctx, r); err != nil || u.Name != "alice" {
			t.Fatalf("request %d: %+v %v", i, u, err)
		}
	}
	if n := strings.Count(logs.String(), "activity not recorded"); n != 1 {
		t.Errorf("%d lines for five requests of one minute:\n%s", n, logs.String())
	}
	if se, _ := st.SessionByHash(ctx, SessionHash(r)); se.LastSeenMs != t0.UnixMilli() {
		t.Errorf("last activity moved to %d though it was not written", se.LastSeenMs)
	}
	clk.Advance(touchInterval) // the next period: tried again, logged again
	if _, err := svc.Resolve(ctx, r); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(logs.String(), "activity not recorded"); n != 2 {
		t.Errorf("%d lines after two periods:\n%s", n, logs.String())
	}
	// The activity that was not written extends nothing: past the idle timeout
	// counted from the last one written, the session is refused.
	clk.Advance(svc.cfg.Session.Idle)
	if _, err := svc.Resolve(ctx, r); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("session idle for longer than the timeout: %v", err)
	}

	// The disk is freed: a new session is written again at the next period.
	stop()
	rec = httptest.NewRecorder()
	if _, err := svc.Login(ctx, rec, loginFrom("10.0.0.1"), "alice", "a-long-enough-pw"); err != nil {
		t.Fatal(err)
	}
	r = withSession(rec, "GET", "/")
	clk.Advance(2 * touchInterval)
	if _, err := svc.Resolve(ctx, r); err != nil {
		t.Fatal(err)
	}
	if se, _ := st.SessionByHash(ctx, SessionHash(r)); se.LastSeenMs != clk.Now().UnixMilli() {
		t.Errorf("activity not written after the disk was freed: %d", se.LastSeenMs)
	}
}

// The same for a personal token.
func TestTokenServedWhenItsActivityCannotBeWritten(t *testing.T) {
	ctx := context.Background()
	svc, st, clk := newTestService(t, authConfig(ModeLocal))
	addLocal(t, st, "alice", RoleOperator, "a-long-enough-pw")
	raw, _, err := svc.CreateToken(ctx, "alice", "claude")
	if err != nil {
		t.Fatal(err)
	}
	req := func() *http.Request {
		r := httptest.NewRequest("GET", "/mcp", nil)
		r.Header.Set("Authorization", "Bearer "+raw)
		return r
	}
	failWrites(t, svc)
	clk.Advance(2 * touchInterval)
	if u, err := svc.ResolveToken(ctx, req()); err != nil || u.Name != "alice" {
		t.Fatalf("token: %+v %v", u, err)
	}
	if u, err := svc.ResolveToken(ctx, req()); err != nil || u.Name != "alice" {
		t.Fatalf("token, again: %+v %v", u, err)
	}
}

// Nothing else is relaxed: with the writes failing, a session that is
// revoked or expired, a token that is expired or unknown stay refused.
func TestRefusalsHoldWhenActivityCannotBeWritten(t *testing.T) {
	ctx := context.Background()
	svc, st, clk := newTestService(t, authConfig(ModeLocal))
	addLocal(t, st, "alice", RoleOperator, "a-long-enough-pw")
	login := func() *http.Request {
		rec := httptest.NewRecorder()
		if _, err := svc.Login(ctx, rec, loginFrom("10.0.0.1"), "alice", "a-long-enough-pw"); err != nil {
			t.Fatal(err)
		}
		return withSession(rec, "GET", "/")
	}
	revoked, expired := login(), login()
	raw, tok, err := svc.CreateToken(ctx, "alice", "claude")
	if err != nil {
		t.Fatal(err)
	}
	failWrites(t, svc)
	clk.Advance(2 * touchInterval)
	if err := st.DeleteUserSessions(ctx, "alice", SessionHash(expired)); err != nil { // revokes `revoked`
		t.Fatal(err)
	}
	if _, err := svc.Resolve(ctx, revoked); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("revoked session: %v", err)
	}
	if _, err := svc.Resolve(ctx, expired); err != nil {
		t.Fatalf("live session: %v", err)
	}
	clk.Advance(svc.cfg.Session.Idle + time.Second)
	if _, err := svc.Resolve(ctx, expired); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("expired session: %v", err)
	}
	bearer := func(tok string) *http.Request {
		r := httptest.NewRequest("GET", "/mcp", nil)
		r.Header.Set("Authorization", "Bearer "+tok)
		return r
	}
	if _, err := svc.ResolveToken(ctx, bearer(TokenPrefix+"unknown")); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("unknown token: %v", err)
	}
	if err := st.DeleteToken(ctx, "alice", tok.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ResolveToken(ctx, bearer(raw)); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("revoked token: %v", err)
	}
	raw, _, _ = svc.CreateToken(ctx, "alice", "late")
	clk.Advance(TokenLifetime + time.Second)
	if _, err := svc.ResolveToken(ctx, bearer(raw)); !errors.Is(err, ErrUnauthenticated) {
		t.Errorf("expired token: %v", err)
	}
}

// Check looks at a request again as Resolve does, but does not touch the session: a flow that checks from time to time
// does not keep it alive; Resolve moves the last activity.
func TestCheckDoesNotTouchTheSession(t *testing.T) {
	ctx := context.Background()
	svc, st, clk := newTestService(t, authConfig(ModeLocal))
	addLocal(t, st, "alice", RoleOperator, "a-long-enough-pw")
	rec := httptest.NewRecorder()
	if _, err := svc.Login(ctx, rec, loginFrom("10.0.0.1"), "alice", "a-long-enough-pw"); err != nil {
		t.Fatal(err)
	}
	r := withSession(rec, "GET", "/api/v1/summary")
	clk.Advance(2 * touchInterval)
	if u, err := svc.Check(ctx, r); err != nil || u.Name != "alice" {
		t.Fatalf("check: %+v %v", u, err)
	}
	if se, _ := st.SessionByHash(ctx, SessionHash(r)); se.LastSeenMs != t0.UnixMilli() {
		t.Errorf("Check moved the last activity to %d", se.LastSeenMs)
	}
	if _, err := svc.Resolve(ctx, r); err != nil {
		t.Fatal(err)
	}
	if se, _ := st.SessionByHash(ctx, SessionHash(r)); se.LastSeenMs != clk.Now().UnixMilli() {
		t.Errorf("Resolve left the last activity at %d", se.LastSeenMs)
	}
}
