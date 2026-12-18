package store

import (
	"context"
	"fmt"
	"testing"
)

func pfExec(t *testing.T, st *Store, q string, args ...any) {
	t.Helper()
	if _, err := st.Meta.ExecContext(context.Background(), q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func pfCount(t *testing.T, st *Store, q string, args ...any) int {
	t.Helper()
	var n int
	if err := st.Meta.QueryRowContext(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func pfMove(t *testing.T, st *Store, id int64, cluster, kind, state string, ended int64) {
	t.Helper()
	pfExec(t, st, `INSERT INTO move_job (id, cluster, kind, target, actor, state, rate, brokers, low_isr, created, updated, ended) VALUES (?,?,?,'t','a',?,1,'[]','[]',1,1,?)`, id, cluster, kind, state, ended)
	pfExec(t, st, `INSERT INTO move_item (job, topic, partition, before, after, bytes, state) VALUES (?,'x',0,'[]','[]',1,'done')`, id)
	pfExec(t, st, `INSERT INTO move_sample (job, at_ms, copied, running, receivers, rate) VALUES (?,1,1,1,1,1)`, id)
}

// Moves, replays, operations and Connect changes ended before the limit go with their children; those not
// ended, and those ended after, stay.
func TestPruneFinishedJobsAndTheirChildren(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	pfMove(t, st, 1, "c", "k", MoveCancelled, 100)  // old: goes
	pfMove(t, st, 2, "c", "k", MoveCancelled, 5000) // after the limit: stays
	pfMove(t, st, 3, "c", "k", "running", 0)        // not ended: stays

	pfExec(t, st, `INSERT INTO replay_job (id, cluster, actor, source, target, spec, state, created, updated, ended) VALUES (1,'c','a','s','t','{}','done',1,1,100),(2,'c','a','s','t','{}','running',1,1,0)`)
	pfExec(t, st, `INSERT INTO replay_item (job, partition, from_offset, until_offset, next_offset, messages, bytes) VALUES (1,0,0,1,0,1,1),(2,0,0,1,0,1,1)`)
	pfExec(t, st, `INSERT INTO operation (id, cluster, kind, scope, unit, start_ms, end_ms, ended_ms, author, created_ms) VALUES (1,'c','k','{}','broker',1,2,100,'a',1),(2,'c','k','{}','broker',1,2,0,'a',1)`)
	pfExec(t, st, `INSERT INTO operation_unit (operation, unit, state) VALUES (1,'1','checked'),(2,'1','pending')`)
	pfExec(t, st, `INSERT INTO connect_log (id, cluster, connect, logger, level, before, addresses, author, audit, from_ms, due_ms, state, ended_ms) VALUES (1,'c','x','l','DEBUG','INFO','h','a',1,1,1,'done',100),(2,'c','x','l','DEBUG','INFO','h','a',1,1,1,'running',0)`)

	if n, err := st.PruneFinished(ctx, 1000); err != nil || n != 4 {
		t.Fatalf("PruneFinished = %d, %v; want 4", n, err)
	}
	for table, want := range map[string]int{"move_job": 2, "move_item": 2, "move_sample": 2, "replay_job": 1, "replay_item": 1, "operation": 1, "operation_unit": 1, "connect_log": 1} {
		if got := pfCount(t, st, `SELECT count(*) FROM `+table); got != want {
			t.Errorf("%s: %d rows, want %d", table, got, want)
		}
	}
}

// The last five moves done of each (cluster, kind) stay with their samples, even behind newer cancelled ones.
func TestPruneFinishedKeepsTheLastFiveMovesDone(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	for i := int64(1); i <= 7; i++ {
		pfMove(t, st, i, "c", "k", MoveDone, 100)
	}
	for i := int64(8); i <= 12; i++ { // five cancelled behind them
		pfMove(t, st, i, "c", "k", MoveCancelled, 100)
	}
	pfMove(t, st, 20, "c", "other", MoveDone, 100)
	pfMove(t, st, 21, "d", "k", MoveDone, 100)

	if n, err := st.PruneFinished(ctx, 1000); err != nil || n != 5+2 {
		t.Fatalf("PruneFinished = %d, %v; want 7 (cancelled 8..12 and done 1, 2)", n, err)
	}
	for _, id := range []int64{3, 4, 5, 6, 7, 20, 21} {
		if pfCount(t, st, `SELECT count(*) FROM move_job WHERE id = ?`, id)+pfCount(t, st, `SELECT count(*) FROM move_sample WHERE job = ?`, id) != 2 {
			t.Errorf("move %d should be kept with its sample", id)
		}
	}
	if got := pfCount(t, st, `SELECT count(*) FROM move_sample`); got != 7 {
		t.Errorf("%d samples, want 7", got)
	}
}

// Approvals out of pending/running and silences ended go; the others stay (schema_change lives in marks.db,
// which PruneFinished never opens).
func TestPruneFinishedApprovalsSilencesAndSettings(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	ar := func(id int64, state string, created, expires, decided int64) {
		pfExec(t, st, `INSERT INTO approval_request (id, cluster, kind, target, request, preview, destructive, author, state, created_ms, expires_ms, decided_ms) VALUES (?,'c','k','t','{}','{}',0,'a',?,?,?,?)`, id, state, created, expires, decided)
	}
	ar(1, "executed", 1, 50, 100) // decided old: goes
	ar(2, "expired", 1, 100, 0)   // expired old: goes
	ar(3, "pending", 1, 100, 0)   // pending: stays
	ar(4, "running", 1, 100, 0)   // running: stays
	ar(5, "refused", 1, 50, 5000) // decided after: stays
	pfExec(t, st, `INSERT INTO alert_silence (id, cluster, until, author, created) VALUES (1,'c',100,'a',1),(2,'c',5000,'a',1)`)

	if n, err := st.PruneFinished(ctx, 1000); err != nil {
		t.Fatal(err)
	} else if n != 3 {
		t.Fatalf("PruneFinished = %d, want 3", n)
	}
	if got := pfCount(t, st, `SELECT count(*) FROM approval_request`); got != 3 {
		t.Errorf("%d approvals, want 3", got)
	}
	if got := pfCount(t, st, `SELECT count(*) FROM alert_silence`); got != 1 {
		t.Errorf("%d silences, want 1", got)
	}
}

func TestPruneFinishedKeepsTheSettingsVersionsThatMatter(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	// 120 old versions: 1..120; confirmed: 3, 4, 5 and every 20th; the current one (120) has parent 30.
	for i := 1; i <= 120; i++ {
		confirmed := 0
		if i >= 3 && i <= 5 || i%20 == 0 {
			confirmed = 1
		}
		parent := any(i - 1)
		if i == 120 {
			parent = 30
		}
		pfExec(t, st, `INSERT INTO setting_version (id, ts, actor, source, parent, yaml, sha, confirmed) VALUES (?,100,'a','ui',?,'y',?,?)`, i, parent, fmt.Sprint(i), confirmed)
	}
	if _, err := st.PruneFinished(ctx, 1000); err != nil {
		t.Fatal(err)
	}
	// kept: 71..120 (50 last), the 10 last confirmed (120, 100, 80, 60, 40, 20, 5, 4, 3 = 9), and the parent 30.
	want := map[int]bool{60: true, 40: true, 30: true, 20: true, 5: true, 4: true, 3: true}
	for i := 71; i <= 120; i++ {
		want[i] = true
	}
	rows, err := st.Meta.QueryContext(ctx, `SELECT id FROM setting_version`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[int]bool{}
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		got[id] = true
	}
	for id := range want {
		if !got[id] {
			t.Errorf("version %d purged", id)
		}
	}
	if len(got) != len(want) {
		t.Errorf("%d versions kept, want %d: %v", len(got), len(want), got)
	}
}
