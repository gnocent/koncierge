package store

import (
	"context"
	"errors"
	"testing"

	"koncierge/internal/clock"
)

// A token is consumed with the entry that precedes the writing, once: the second try writes no entry, and
// the record of the first says how it ended.
func TestAuditBeginOnceConsumesTheTokenWithTheEntry(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	id, err := st.AuditBeginOnce(ctx, "alice", "action.started.message.produce", "prod/orders", map[string]any{"state": "started"}, "tok", "prod")
	if err != nil || id == 0 {
		t.Fatalf("first: %d %v", id, err)
	}
	if _, err := st.AuditBeginOnce(ctx, "alice", "action.started.message.produce", "prod/orders", nil, "tok", "prod"); !errors.Is(err, ErrTokenUsed) {
		t.Fatalf("second: %v", err)
	}
	if all, _ := st.Audits(ctx, 10, 0); len(all) != 1 {
		t.Errorf("the refused second try left %d entries", len(all))
	}
	rec, err := st.ExecTokenOf(ctx, "tok")
	if err != nil || rec.AuditID != id || rec.State != ExecStarted || rec.Actor != "alice" {
		t.Fatalf("record: %+v %v", rec, err)
	}
	if err := st.FinishExecToken(ctx, "tok", ExecDone, `{"result":{}}`); err != nil {
		t.Fatal(err)
	}
	if rec, _ := st.ExecTokenOf(ctx, "tok"); rec.State != ExecDone || rec.Result != `{"result":{}}` {
		t.Errorf("finished: %+v", rec)
	}
	if _, err := st.ExecTokenOf(ctx, "never"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a token never consumed: %v", err)
	}
}

// When the entry cannot be written the token is not consumed (one transaction): the call can be made again.
func TestAuditBeginOnceKeepsTheTokenWhenTheEntryFails(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	if _, err := st.Meta.Exec(`CREATE TRIGGER no_audit BEFORE INSERT ON audit BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AuditBeginOnce(ctx, "alice", "a", "", nil, "tok", "prod"); err == nil {
		t.Fatal("the entry was written")
	}
	if _, err := st.ExecTokenOf(ctx, "tok"); !errors.Is(err, ErrNotFound) {
		t.Errorf("the token was consumed without its entry: %v", err)
	}
}

// A server secret is made once and is the same afterwards, a restart included; two names are two secrets.
func TestServerSecretIsMadeOnceAndKept(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	st, err := Open(ctx, dir, clock.NewManual(t0))
	if err != nil {
		t.Fatal(err)
	}
	a, err := st.Secret(ctx, "a")
	if err != nil || len(a) != 32 {
		t.Fatalf("secret: %x %v", a, err)
	}
	if b, _ := st.Secret(ctx, "b"); string(a) == string(b) {
		t.Error("two names, one secret")
	}
	st.Close()
	again, err := Open(ctx, dir, clock.NewManual(t0))
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if got, _ := again.Secret(ctx, "a"); string(got) != string(a) {
		t.Error("the secret changed with the restart")
	}
}
