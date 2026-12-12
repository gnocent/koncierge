package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// An entry begun gives its number, is completed in place (one entry, never two), and completing one
// that is gone says so.
func TestAuditBeginThenFinishIsOneEntry(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	id, err := st.AuditBegin(ctx, "alice", "action.started.message.produce", "prod/orders", map[string]any{"state": "started"})
	if err != nil || id == 0 {
		t.Fatalf("begin: %d %v", id, err)
	}
	if other, _ := st.AuditBegin(ctx, "bob", "x", "", nil); other == id {
		t.Fatal("two entries with one number")
	}
	if err := st.AuditFinish(ctx, id, "action.message.produce", map[string]any{"state": "done"}); err != nil {
		t.Fatal(err)
	}
	got, err := st.AuditByID(ctx, id)
	if err != nil || got.Action != "action.message.produce" || got.Actor != "alice" || got.Target != "prod/orders" || !strings.Contains(string(got.Details), `"done"`) {
		t.Errorf("entry: %+v %v", got, err)
	}
	if all, _ := st.Audits(ctx, 10, 0); len(all) != 2 {
		t.Errorf("entries: %d", len(all))
	}
	if err := st.AuditFinish(ctx, 9999, "a", nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("finish of an entry that is gone: %v", err)
	}
}

// The end of an entry is merged into its beginning: the keys of the end win, those it lacks are kept, a key written null goes,
// details that are not an object replace all of them, and none at the end keep the beginning as it is.
func TestAuditFinishMergesTheDetails(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	begin := func() int64 {
		id, err := st.AuditBegin(ctx, "alice", "action.started.x", "c/t", map[string]any{"platform": "agent", "token": "ci", "state": "started", "gone": 1})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	finish := func(id int64, d any) string {
		t.Helper()
		if err := st.AuditFinish(ctx, id, "action.x", d); err != nil {
			t.Fatal(err)
		}
		got, _ := st.AuditByID(ctx, id)
		var v any
		if err := json.Unmarshal(got.Details, &v); err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(v) // the keys in order: the comparison is on the content
		return string(b)
	}
	if got := finish(begin(), map[string]any{"state": "done", "gone": nil, "result": map[string]any{"n": 2}}); got != `{"platform":"agent","result":{"n":2},"state":"done","token":"ci"}` {
		t.Errorf("merged: %s", got)
	}
	if got := finish(begin(), nil); got != `{"gone":1,"platform":"agent","state":"started","token":"ci"}` {
		t.Errorf("no details at the end: %s", got)
	}
	if got := finish(begin(), "boom"); got != `"boom"` {
		t.Errorf("details that are not an object: %s", got)
	}
	// An entry begun without details takes the end as it is.
	id, _ := st.AuditBegin(ctx, "alice", "action.started.x", "c/t", nil)
	if got := finish(id, map[string]any{"state": "done"}); got != `{"state":"done"}` {
		t.Errorf("begun without details: %s", got)
	}
}
