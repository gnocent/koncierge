package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"koncierge/internal/clock"
)

var t0 = time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)

func open(t *testing.T) (*Store, *clock.Manual) {
	t.Helper()
	clk := clock.NewManual(t0)
	st, err := Open(context.Background(), t.TempDir(), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st, clk
}

func TestOpenTwiceKeepsData(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := Open(ctx, dir, clock.NewManual(t0))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CreateUser(ctx, User{Name: "alice", Role: "reader", Source: "local", Password: "h"}); err != nil {
		t.Fatal(err)
	}
	st.Close()
	st, err = Open(ctx, dir, clock.NewManual(t0))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var v int
	if err := st.Meta.QueryRow("PRAGMA user_version").Scan(&v); err != nil || v != len(metaSchema) {
		t.Errorf("user_version %d %v, want %d", v, err, len(metaSchema))
	}
	if u, err := st.User(ctx, "alice"); err != nil || u.Password != "h" || u.CreatedMs != t0.UnixMilli() {
		t.Errorf("after reopen: %+v %v", u, err)
	}
}

func TestUsers(t *testing.T) {
	ctx := context.Background()
	st, clk := open(t)
	if _, err := st.User(ctx, "nobody"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown user: %v", err)
	}
	if err := st.CreateUser(ctx, User{Name: "alice", Role: "operator", Source: "local", Password: "h1"}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateUser(ctx, User{Name: "alice", Role: "reader", Source: "local", Password: "h2"}); !errors.Is(err, ErrExists) {
		t.Errorf("duplicate: %v", err)
	}
	if u, _ := st.User(ctx, "alice"); u.Role != "operator" || u.Password != "h1" || u.LastLoginMs != 0 || u.Prefs != "" {
		t.Errorf("after a refused duplicate: %+v", u)
	}
	// SaveUser refreshes role and source, keeps the password when empty.
	if err := st.SaveUser(ctx, User{Name: "alice", Role: "reader", Source: "local"}); err != nil {
		t.Fatal(err)
	}
	if u, _ := st.User(ctx, "alice"); u.Role != "reader" || u.Password != "h1" {
		t.Errorf("after SaveUser: %+v", u)
	}
	if err := st.SaveUser(ctx, User{Name: "bob", Role: "reader", Source: "ldap"}); err != nil {
		t.Fatal(err)
	}
	clk.Advance(time.Hour)
	if err := st.SetLastLogin(ctx, "bob"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetUserPrefs(ctx, "bob", `{"lang":"fr"}`); err != nil {
		t.Fatal(err)
	}
	if u, _ := st.User(ctx, "bob"); u.Source != "ldap" || u.Password != "" || u.LastLoginMs != t0.Add(time.Hour).UnixMilli() || u.Prefs != `{"lang":"fr"}` {
		t.Errorf("bob: %+v", u)
	}
	if err := st.SetUserPrefs(ctx, "nobody", `{}`); !errors.Is(err, ErrNotFound) {
		t.Errorf("prefs of an unknown user: %v", err)
	}
	if err := st.SetPassword(ctx, "alice", "h3"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetPassword(ctx, "nobody", "h3"); !errors.Is(err, ErrNotFound) {
		t.Errorf("password of an unknown user: %v", err)
	}
	users, err := st.Users(ctx)
	if err != nil || len(users) != 2 || users[0].Name != "alice" || users[0].Password != "h3" || users[1].Name != "bob" {
		t.Errorf("users: %+v %v", users, err)
	}
}

func TestSessions(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	now := t0.UnixMilli()
	for _, se := range []Session{
		{TokenHash: "h1", User: "alice", CSRF: "c", CreatedMs: now, LastSeenMs: now, ExpiresMs: now + 1000},
		{TokenHash: "h2", User: "alice", CSRF: "c", CreatedMs: now, LastSeenMs: now, ExpiresMs: now + 1000},
		{TokenHash: "h3", User: "bob", CSRF: "c", CreatedMs: now, LastSeenMs: now - 500, ExpiresMs: now + 1000},
		{TokenHash: "h4", User: "bob", CSRF: "c", CreatedMs: now, LastSeenMs: now, ExpiresMs: now},
	} {
		if err := st.CreateSession(ctx, se); err != nil {
			t.Fatal(err)
		}
	}
	if se, err := st.SessionByHash(ctx, "h3"); err != nil || se.User != "bob" || se.LastSeenMs != now-500 {
		t.Errorf("h3: %+v %v", se, err)
	}
	if err := st.TouchSession(ctx, "h3", now+10); err != nil {
		t.Fatal(err)
	}
	if se, _ := st.SessionByHash(ctx, "h3"); se.LastSeenMs != now+10 {
		t.Errorf("touched: %+v", se)
	}
	// h4 is past its end; h1, h2 and h3 stay (idle 1 s).
	if n, err := st.DeleteExpiredSessions(ctx, now, 1000); err != nil || n != 1 {
		t.Errorf("expired: %d %v", n, err)
	}
	if err := st.DeleteUserSessions(ctx, "alice", "h1"); err != nil {
		t.Fatal(err)
	}
	for hash, want := range map[string]bool{"h1": true, "h2": false, "h3": true, "h4": false} {
		_, err := st.SessionByHash(ctx, hash)
		if (err == nil) != want {
			t.Errorf("%s: %v, want present=%v", hash, err, want)
		}
	}
	if err := st.DeleteSession(ctx, "h1"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SessionByHash(ctx, "h1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted session: %v", err)
	}
}

func TestAudit(t *testing.T) {
	ctx := context.Background()
	st, clk := open(t)
	for i := 0; i < 5; i++ {
		var details any
		if i%2 == 0 {
			details = map[string]int{"i": i}
		}
		if err := st.Audit(ctx, "alice", "topic.create", "t", details); err != nil {
			t.Fatal(err)
		}
		clk.Advance(time.Second)
	}
	if err := st.Audit(ctx, "cli", "user.add", "", "plain"); err != nil {
		t.Fatal(err)
	}
	all, err := st.Audits(ctx, 0, 0)
	if err != nil || len(all) != 6 {
		t.Fatalf("all: %d %v", len(all), err)
	}
	if all[0].Action != "user.add" || all[0].Target != "" || string(all[0].Details) != `"plain"` || all[0].ID != 6 {
		t.Errorf("latest: %+v", all[0])
	}
	if all[1].Ts != t0.Add(4*time.Second).UnixMilli() || string(all[1].Details) != `{"i":4}` || all[2].Details != nil {
		t.Errorf("entries: %+v %+v", all[1], all[2])
	}
	page, _ := st.Audits(ctx, 2, 0)
	if len(page) != 2 || page[0].ID != 6 || page[1].ID != 5 {
		t.Errorf("first page: %+v", page)
	}
	page, _ = st.Audits(ctx, 2, page[1].ID)
	if len(page) != 2 || page[0].ID != 4 || page[1].ID != 3 {
		t.Errorf("second page: %+v", page)
	}
	if page, _ = st.Audits(ctx, 10, 1); len(page) != 0 {
		t.Errorf("past the end: %+v", page)
	}
	if n, err := st.PruneAudit(ctx, t0.Add(2*time.Second).UnixMilli()); err != nil || n != 2 {
		t.Errorf("prune: %d %v", n, err)
	}
}

// A change of password is one write: the password, the sessions that end and
// the tokens that go stand or fall together (T9.6).
func TestChangePassword(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	now := t0.UnixMilli()
	if err := st.CreateUser(ctx, User{Name: "alice", Role: "operator", Source: "local", Password: "h1"}); err != nil {
		t.Fatal(err)
	}
	for _, h := range []string{"keep", "other"} {
		if err := st.CreateSession(ctx, Session{TokenHash: h, User: "alice", CSRF: "c", CreatedMs: now, LastSeenMs: now, ExpiresMs: now + 1000}); err != nil {
			t.Fatal(err)
		}
	}
	// The tokens cannot be removed: nothing of the change stays.
	if _, err := st.Meta.ExecContext(ctx, `CREATE TRIGGER no_token_delete BEFORE DELETE ON api_token BEGIN SELECT RAISE(ABORT, 'disk'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Meta.ExecContext(ctx, `INSERT INTO api_token(user_name, name, token_hash, created_ms, expires_ms) VALUES ('alice','t','x',?,?)`, now, now+1000); err != nil {
		t.Fatal(err)
	}
	if err := st.ChangePassword(ctx, "alice", "h2", "keep"); err == nil {
		t.Fatal("the change went through although a write failed")
	}
	if u, _ := st.User(ctx, "alice"); u.Password != "h1" {
		t.Errorf("password after a failed change: %q", u.Password)
	}
	if _, err := st.SessionByHash(ctx, "other"); err != nil {
		t.Errorf("session after a failed change: %v", err)
	}
	if _, err := st.Meta.ExecContext(ctx, `DROP TRIGGER no_token_delete`); err != nil {
		t.Fatal(err)
	}
	if err := st.ChangePassword(ctx, "alice", "h2", "keep"); err != nil {
		t.Fatal(err)
	}
	if u, _ := st.User(ctx, "alice"); u.Password != "h2" {
		t.Errorf("password: %q", u.Password)
	}
	if _, err := st.SessionByHash(ctx, "other"); !errors.Is(err, ErrNotFound) {
		t.Errorf("other session kept: %v", err)
	}
	if _, err := st.SessionByHash(ctx, "keep"); err != nil {
		t.Errorf("own session: %v", err)
	}
	var n int
	if err := st.Meta.QueryRowContext(ctx, `SELECT count(*) FROM api_token WHERE user_name = 'alice'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("tokens left: %d %v", n, err)
	}
	if err := st.ChangePassword(ctx, "nobody", "h3", ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown account: %v", err)
	}
}
