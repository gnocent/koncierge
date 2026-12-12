package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"koncierge/internal/auth"
	"koncierge/internal/store"
)

// diskFullError is the error SQLite gives for a write that finds no room:
// a database that cannot grow past eight pages is filled until it refuses.
func diskFullError(t *testing.T) error {
	t.Helper()
	ctx := context.Background()
	db, err := store.OpenDB(filepath.Join(t.TempDir(), "full.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{`PRAGMA max_page_count = 8`, `CREATE TABLE t (b BLOB)`} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 100; i++ {
		if _, err := db.ExecContext(ctx, `INSERT INTO t VALUES (zeroblob(4096))`); err != nil {
			if !store.IsDiskFull(err) {
				t.Fatalf("not a full disk: %v", err)
			}
			return err
		}
	}
	t.Fatal("the database never filled")
	return nil
}

// A write that the full disk refused is a 503 storage_full, whatever the
// handler: the error is not a 500 internal, and other errors keep theirs.
func TestFullDiskIsStorageFull(t *testing.T) {
	full := diskFullError(t)
	e := localEnv(t)
	e.addLocal("alice", auth.RoleOperator)
	e.srv.Handle("POST /api/v1/clusters/{id}/topics", Operator, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("fail") {
		case "full":
			e.srv.Fail(w, r, fmt.Errorf("put prefs: %w", full))
		case "other":
			e.srv.Fail(w, r, errors.New("boom"))
		}
	})
	alice, csrf, _ := e.login("alice", testPassword)
	for fail, want := range map[string]struct {
		status int
		code   string
	}{"full": {503, "storage_full"}, "other": {500, "internal"}} {
		rec := e.do(call{method: "POST", path: "/api/v1/clusters/banc/topics?fail=" + fail, body: `{}`, cookie: alice, csrf: csrf})
		if rec.Code != want.status || !strings.Contains(rec.Body.String(), `"code":"`+want.code+`"`) {
			t.Errorf("%s: %d %s", fail, rec.Code, rec.Body.String())
		}
		if fail == "full" && !strings.Contains(rec.Body.String(), "disk is full") {
			t.Errorf("the message does not say the disk is full: %s", rec.Body.String())
		}
	}
	// The answer to a login or a session read that failed on the same cause.
	rec := httptest.NewRecorder()
	e.srv.authUnavailable(rec, httptest.NewRequest("POST", "/api/v1/login", nil), fmt.Errorf("create session: %w", full))
	if rec.Code != 503 || !strings.Contains(rec.Body.String(), `"code":"storage_full"`) {
		t.Errorf("login: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	e.srv.authUnavailable(rec, httptest.NewRequest("GET", "/api/v1/session", nil), errors.New("unreadable"))
	if rec.Code != 503 || !strings.Contains(rec.Body.String(), `"code":"auth_unavailable"`) {
		t.Errorf("unreadable: %d %s", rec.Code, rec.Body.String())
	}
}
