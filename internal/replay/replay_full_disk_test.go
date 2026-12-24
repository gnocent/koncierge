package replay

import (
	"context"
	"strings"
	"testing"

	"koncierge/internal/store"
)

// A base that reads but refuses to write (a full disk) does not have the same lot produced again and again: one lot goes,
// the job stops and says why, and once the base writes again it goes on without producing anything twice.
func TestAPositionThatCannotBeWrittenStopsTheReplay(t *testing.T) {
	src := &log{records: messages(5000)}
	f := start(t, src, store.ReplayItem{From: 0, Until: 5000, Messages: 5000}, store.ReplaySpec{}, nil)
	ctx := context.Background()
	exec := func(q string) {
		t.Helper()
		if _, err := f.st.Meta.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	for _, table := range []string{"replay_item", "replay_job"} {
		exec("CREATE TRIGGER full_" + table + " BEFORE UPDATE ON " + table + " BEGIN SELECT RAISE(ABORT, 'database or disk is full'); END")
	}
	for range 3 * maxFailures {
		f.step()
	}
	sent := func() (n int) {
		for _, lot := range src.lots() {
			n += lot
		}
		return n
	}
	if sent() != lotMessages {
		t.Fatalf("%d messages produced with a base that does not write, want one lot", sent())
	}
	job, err := f.runner.Active(ctx)
	if err != nil || job == nil || job.State != store.ReplayPaused || !strings.Contains(job.Reason, "disk is full") {
		t.Fatalf("the job does not say it stopped: %+v %v", job, err)
	}
	if err := f.runner.Resume(ctx, "someone", f.job); err == nil {
		t.Fatal("resumed while the base does not write")
	}
	exec("DROP TRIGGER full_replay_item")
	exec("DROP TRIGGER full_replay_job")
	f.step()
	if got := f.state(); got.State != store.ReplayPaused || got.DoneMessages != lotMessages || f.item().Next != lotMessages {
		t.Fatalf("the base writes again: %+v", got)
	}
	if err := f.runner.Resume(ctx, "someone", f.job); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		f.step()
	}
	if got := f.state(); got.State != store.ReplayDone || got.DoneMessages != 5000 || sent() != 5000 {
		t.Fatalf("end: %+v, %d produced", got, sent())
	}
}
