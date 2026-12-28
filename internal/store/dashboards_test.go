package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
)

func dashAdd(item string) func([]byte) ([]byte, error) {
	return func(cur []byte) ([]byte, error) {
		var items []string
		if cur != nil {
			if err := json.Unmarshal(cur, &items); err != nil {
				return nil, err
			}
		}
		return json.Marshal(append(items, item))
	}
}

func TestDashboardCreateReadAndParent(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	if _, err := st.CurrentDashboard(ctx, "alice", ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("current of nothing: %v", err)
	}
	w := DashboardWrite{User: "alice", Actor: "alice", Source: "ui", Batch: "b1"}
	v1, err := st.UpdateDashboard(ctx, w, dashAdd("a"))
	if err != nil || v1.Parent != 0 || string(v1.Doc) != `["a"]` || len(v1.SHA) != 64 {
		t.Fatalf("v1: %+v %v", v1, err)
	}
	v2, err := st.UpdateDashboard(ctx, w, dashAdd("b"))
	if err != nil || v2.Parent != v1.ID || v2.ID <= v1.ID {
		t.Fatalf("v2: %+v %v", v2, err)
	}
	cur, err := st.CurrentDashboard(ctx, "alice", "")
	if err != nil || cur.ID != v2.ID || string(cur.Doc) != `["a","b"]` || cur.Bytes != len(cur.Doc) || cur.Batch != "b1" || cur.Source != "ui" {
		t.Errorf("current: %+v %v", cur, err)
	}
	if _, err := st.UpdateDashboard(ctx, DashboardWrite{User: "alice", Actor: "alice", Source: "bad"}, dashAdd("x")); err == nil {
		t.Error("bad source accepted")
	}
	boom := errors.New("boom")
	if _, err := st.UpdateDashboard(ctx, w, func([]byte) ([]byte, error) { return nil, boom }); !errors.Is(err, boom) {
		t.Errorf("fn error: %v", err)
	}
	if cur2, _ := st.CurrentDashboard(ctx, "alice", ""); cur2.ID != v2.ID {
		t.Error("a failed fn wrote a version")
	}
}

func TestDashboardConcurrentUpdatesLoseNothing(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	w := DashboardWrite{User: "alice", Actor: "alice", Source: "ui"}
	var wg sync.WaitGroup
	for _, item := range []string{"x", "y"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := st.UpdateDashboard(ctx, w, dashAdd(item)); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	cur, err := st.CurrentDashboard(ctx, "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	var items []string
	if err := json.Unmarshal(cur.Doc, &items); err != nil || len(items) != 2 {
		t.Fatalf("items: %s %v", cur.Doc, err)
	}
	if (items[0] == "x") == (items[1] == "x") {
		t.Errorf("both items expected: %v", items)
	}
}

func TestDashboardKeepsFiftyVersions(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	w := DashboardWrite{User: "alice", Actor: "alice", Source: "mcp"}
	other := DashboardWrite{User: "bob", Actor: "bob", Source: "mcp"}
	if _, err := st.UpdateDashboard(ctx, other, dashAdd("b")); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 55; i++ {
		if _, err := st.UpdateDashboard(ctx, w, dashAdd(fmt.Sprint(i))); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := st.Meta.QueryRowContext(ctx, `SELECT count(*) FROM dashboard_version WHERE user = 'alice' AND scope = ''`).Scan(&n); err != nil || n != 50 {
		t.Errorf("alice versions: %d %v", n, err)
	}
	if err := st.Meta.QueryRowContext(ctx, `SELECT count(*) FROM dashboard_version WHERE user = 'bob'`).Scan(&n); err != nil || n != 1 {
		t.Errorf("bob versions: %d %v", n, err)
	}
}

func TestDashboardAuditLine(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	v, err := st.UpdateDashboard(ctx, DashboardWrite{User: "alice", Scope: "prod", Actor: "alice", Source: "assistant", Batch: "b7"}, dashAdd("a"))
	if err != nil {
		t.Fatal(err)
	}
	var actor, details string
	if err := st.Meta.QueryRowContext(ctx, `SELECT actor, coalesce(details, '') FROM audit WHERE action = 'dashboard.save' AND target = 'prod/'`).Scan(&actor, &details); err != nil {
		t.Fatal(err)
	}
	var d map[string]any
	if err := json.Unmarshal([]byte(details), &d); err != nil || actor != "alice" || d["source"] != "assistant" || d["batch"] != "b7" || int(d["bytes"].(float64)) != v.Bytes {
		t.Errorf("audit: %s %s %v", actor, details, err)
	}
}

func TestDashboardIsolationAndScopes(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	for _, w := range []DashboardWrite{
		{User: "alice", Scope: "", Actor: "alice", Source: "ui"},
		{User: "alice", Scope: "prod", Actor: "alice", Source: "ui"},
		{User: "bob", Scope: "dev", Actor: "bob", Source: "ui"},
	} {
		if _, err := st.UpdateDashboard(ctx, w, dashAdd(w.User+"/"+w.Scope)); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct{ user, scope, want string }{{"alice", "", `["alice/"]`}, {"alice", "prod", `["alice/prod"]`}, {"bob", "dev", `["bob/dev"]`}} {
		v, err := st.CurrentDashboard(ctx, c.user, c.scope)
		if err != nil || string(v.Doc) != c.want || v.Parent != 0 {
			t.Errorf("%s/%s: %+v %v", c.user, c.scope, v, err)
		}
	}
	if _, err := st.CurrentDashboard(ctx, "bob", ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("bob global: %v", err)
	}
	sc, err := st.DashboardScopes(ctx, "alice")
	if err != nil || len(sc) != 2 || sc[0] != "" || sc[1] != "prod" {
		t.Errorf("scopes: %v %v", sc, err)
	}
	if sc, _ := st.DashboardScopes(ctx, "carol"); len(sc) != 0 {
		t.Errorf("carol: %v", sc)
	}
}

// dashList adds an item to a document that may be missing or empty.
func dashList(item string) func([]byte) ([]byte, error) {
	return func(cur []byte) ([]byte, error) {
		if len(cur) == 0 {
			return dashAdd(item)(nil)
		}
		return dashAdd(item)(cur)
	}
}

func dashPut(t *testing.T, st *Store, batch, item string) {
	t.Helper()
	w := DashboardWrite{User: "alice", Actor: "alice", Source: "ui", Batch: batch}
	if _, err := st.UpdateDashboard(context.Background(), w, dashList(item)); err != nil {
		t.Fatal(err)
	}
}

func dashUndo(t *testing.T, st *Store) DashboardVersion {
	t.Helper()
	v, err := st.UndoDashboard(context.Background(), DashboardWrite{User: "alice", Actor: "alice", Batch: "u"})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestDashboardUndoStack(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	dashPut(t, st, "b1", "a")
	dashPut(t, st, "b2", "b")
	dashPut(t, st, "b3", "c")
	cur, _ := st.CurrentDashboard(ctx, "alice", "")
	u1 := dashUndo(t, st)
	if string(u1.Doc) != `["a","b"]` || u1.Source != "undo" || u1.Undoes == "" || u1.Parent != cur.ID {
		t.Errorf("first undo: %+v", u1)
	}
	if u2 := dashUndo(t, st); string(u2.Doc) != `["a"]` || u2.Parent != u1.ID || u2.Undoes == u1.Undoes {
		t.Errorf("second undo: %+v", u2)
	}
	var n int
	if err := st.Meta.QueryRowContext(ctx, `SELECT count(*) FROM audit WHERE action = ?`, DashboardAuditAction).Scan(&n); err != nil || n != 5 {
		t.Errorf("audit lines: %d %v", n, err)
	}
}

func TestDashboardUndoWholeBatchAndCreation(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	dashPut(t, st, "b1", "a")
	dashPut(t, st, "b2", "b")
	dashPut(t, st, "b2", "c")
	if u := dashUndo(t, st); string(u.Doc) != `["a"]` {
		t.Errorf("batch undo: %s", u.Doc)
	}
	u := dashUndo(t, st) // b1 created the board: back to an empty document
	if len(u.Doc) != 0 {
		t.Errorf("creation undo: %q", u.Doc)
	}
	if _, err := st.UndoDashboard(ctx, DashboardWrite{User: "alice", Actor: "alice"}); !errors.Is(err, ErrNothingToUndo) {
		t.Errorf("empty stack: %v", err)
	}
}

func TestDashboardUndoNothing(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	if _, err := st.UndoDashboard(ctx, DashboardWrite{User: "alice", Actor: "alice"}); !errors.Is(err, ErrNothingToUndo) {
		t.Errorf("no board: %v", err)
	}
	if _, err := st.CurrentDashboard(ctx, "alice", ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("a failed undo wrote: %v", err)
	}
}

func TestDashboardUndoPurgedState(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	dashPut(t, st, "old", "a")
	for i := 0; i < 55; i++ {
		dashPut(t, st, "big", fmt.Sprint(i))
	}
	cur, _ := st.CurrentDashboard(ctx, "alice", "")
	if _, err := st.UndoDashboard(ctx, DashboardWrite{User: "alice", Actor: "alice"}); !errors.Is(err, ErrNothingToUndo) {
		t.Errorf("purged: %v", err)
	}
	if after, _ := st.CurrentDashboard(ctx, "alice", ""); after.ID != cur.ID {
		t.Error("a refused undo wrote a version")
	}
}

func TestDashboardUndoAfterWrite(t *testing.T) {
	st, _ := open(t)
	dashPut(t, st, "b1", "a")
	dashPut(t, st, "b2", "b")
	dashUndo(t, st) // ["a"]
	dashPut(t, st, "b3", "c")
	if u := dashUndo(t, st); string(u.Doc) != `["a"]` {
		t.Errorf("undo of the write after an undo: %s", u.Doc)
	}
	if u := dashUndo(t, st); len(u.Doc) != 0 {
		t.Errorf("then the creation (b2 already undone): %q", u.Doc)
	}
}

func dashPutSrc(t *testing.T, st *Store, source, batch, item string) {
	t.Helper()
	w := DashboardWrite{User: "alice", Actor: "alice", Source: source, Batch: batch}
	if _, err := st.UpdateDashboard(context.Background(), w, dashList(item)); err != nil {
		t.Fatal(err)
	}
}

// undoDocs undoes n times and returns the documents written.
func undoDocs(t *testing.T, st *Store, n int) []string {
	t.Helper()
	var out []string
	for i := 0; i < n; i++ {
		out = append(out, string(dashUndo(t, st).Doc))
	}
	return out
}

func wantDocs(t *testing.T, got []string, want ...string) {
	t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("undo documents: %q, want %q", got, want)
	}
}

func TestDashboardUndoInterleavedSources(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	dashPutSrc(t, st, "assistant", "A", "a")
	dashPutSrc(t, st, "ui", "U", "u")
	dashPutSrc(t, st, "assistant", "A", "c")
	wantDocs(t, undoDocs(t, st, 3), `["a","u"]`, `["a"]`, ``)
	if _, err := st.UndoDashboard(ctx, DashboardWrite{User: "alice", Actor: "alice"}); !errors.Is(err, ErrNothingToUndo) {
		t.Errorf("empty stack: %v", err)
	}
}

func TestDashboardUndoThenSameBatchWrite(t *testing.T) {
	st, _ := open(t)
	dashPutSrc(t, st, "assistant", "A", "a")
	dashUndo(t, st)
	dashPutSrc(t, st, "assistant", "A", "c")
	wantDocs(t, undoDocs(t, st, 1), ``)
}

func TestDashboardUndoThreeVersionBatchAtOnce(t *testing.T) {
	st, _ := open(t)
	dashPutSrc(t, st, "ui", "U", "u")
	for _, it := range []string{"a", "b", "c"} {
		dashPutSrc(t, st, "assistant", "A", it)
	}
	wantDocs(t, undoDocs(t, st, 2), `["u"]`, ``)
}

func TestDashboardUndoAcrossUndos(t *testing.T) {
	st, _ := open(t)
	dashPutSrc(t, st, "assistant", "A", "a")
	dashPutSrc(t, st, "assistant", "B", "b")
	dashUndo(t, st)
	dashPutSrc(t, st, "assistant", "C", "c")
	wantDocs(t, undoDocs(t, st, 2), `["a"]`, ``)
}
