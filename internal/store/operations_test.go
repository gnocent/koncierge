package store

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
)

func openOps(t *testing.T) *Store {
	t.Helper()
	st, err := Open(context.Background(), t.TempDir(), clock.NewManual(time.UnixMilli(5000)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

// A base of before the step migrates, and an operation lives its life: overlap, start, end (idempotent).
func TestOperationSchemaOnAnOlderBase(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "meta.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db, metaSchema[:len(metaSchema)-1]); err != nil {
		t.Fatal(err)
	}
	db.Close()
	st, err := Open(ctx, dir, clock.NewManual(time.UnixMilli(5000)))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if ops, err := st.Operations(ctx, "c", 0, 0); err != nil || len(ops) != 0 {
		t.Fatalf("%v %v", ops, err)
	}
}

func TestOperationOverlapStartEnd(t *testing.T) {
	ctx := context.Background()
	st := openOps(t)
	o := Operation{Cluster: "c", Kind: OperationRollingRestart, Scope: []byte(`{"brokers":[1,2]}`), Unit: "broker", Parallel: 1, Start: 1000, End: 9000, Author: "alice"}
	id, err := st.AddOperation(ctx, o, []string{"1", "2"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := st.OverlappingOperation(ctx, "c", 8000, 12000); !ok {
		t.Fatal("overlap not seen")
	}
	if _, ok, _ := st.OverlappingOperation(ctx, "c", 9000, 12000); ok {
		t.Fatal("touching windows overlap")
	}
	if _, ok, _ := st.OverlappingOperation(ctx, "other", 1000, 9000); ok {
		t.Fatal("another cluster overlaps")
	}
	got, err := st.Operation(ctx, "c", id)
	if err != nil || !got.Programmed() || string(got.Scope) != `{"brokers":[1,2]}` || got.Before != nil {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := st.Operation(ctx, "other", id); err != ErrNotFound {
		t.Fatalf("another cluster reads it: %v", err)
	}
	if started, err := st.StartOperation(ctx, id, 2000, []byte(`{"x":1}`)); err != nil || !started {
		t.Fatal(started, err)
	}
	if started, _ := st.StartOperation(ctx, id, 3000, []byte(`{"x":2}`)); started {
		t.Fatal("started twice")
	}
	got, _ = st.Operation(ctx, "c", id)
	if !got.Active() || got.Started != 2000 || string(got.Before) != `{"x":1}` {
		t.Fatalf("%+v", got)
	}
	if ended, _ := st.EndOperation(ctx, id, 4000, OperationEndedByCancelled, "bob", nil); ended {
		t.Fatal("an active operation was cancelled")
	}
	if ended, err := st.EndOperation(ctx, id, 4000, OperationEndedByPerson, "bob", []byte(`{"r":1}`)); err != nil || !ended {
		t.Fatal(ended, err)
	}
	if ended, _ := st.EndOperation(ctx, id, 5000, OperationEndedByDeadline, "", []byte(`{"r":2}`)); ended {
		t.Fatal("ended twice")
	}
	got, _ = st.Operation(ctx, "c", id)
	if got.Active() || got.Ended != 4000 || got.EndedBy != OperationEndedByPerson || got.Closer != "bob" || string(got.Report) != `{"r":1}` {
		t.Fatalf("%+v", got)
	}
	// An ended operation frees its window.
	if _, ok, _ := st.OverlappingOperation(ctx, "c", 5000, 8000); ok {
		t.Fatal("an ended operation still holds its window")
	}
	// A cancelled one too.
	id2, _ := st.AddOperation(ctx, Operation{Cluster: "c", Kind: OperationSystemPatches, Unit: "machine", Parallel: 1, Start: 6000, End: 8000, Author: "a", Scope: []byte(`{}`)}, []string{"m1"})
	if ended, _ := st.EndOperation(ctx, id2, 5000, OperationEndedByCancelled, "a", nil); !ended {
		t.Fatal("a programmed operation was not cancelled")
	}
	if _, ok, _ := st.OverlappingOperation(ctx, "c", 6000, 8000); ok {
		t.Fatal("a cancelled operation holds its window")
	}
	ops, err := st.Operations(ctx, "c", 0, 0)
	if err != nil || len(ops) != 2 || ops[0].ID != id {
		t.Fatalf("%+v %v", ops, err)
	}
	if ops, _ := st.Operations(ctx, "c", 20000, 0); len(ops) != 0 {
		t.Fatalf("%+v", ops)
	}
}

func TestOperationUnits(t *testing.T) {
	ctx := context.Background()
	st := openOps(t)
	id, _ := st.AddOperation(ctx, Operation{Cluster: "c", Kind: OperationRollingRestart, Unit: "broker", Parallel: 1, Start: 1, End: 2, Author: "a", Scope: []byte(`{}`)}, []string{"2", "1"})
	us, err := st.OperationUnits(ctx, id)
	if err != nil || len(us) != 2 || us[0].State != UnitPending {
		t.Fatalf("%+v %v", us, err)
	}
	u := us[0]
	u.State, u.Down, u.Restarts, u.Deduced, u.Checks = UnitChecked, 100, 2, true, []byte(`{"isr":"same"}`)
	if err := st.SetUnit(ctx, u); err != nil {
		t.Fatal(err)
	}
	us, _ = st.OperationUnits(ctx, id)
	if us[0].State != UnitChecked || us[0].Restarts != 2 || !us[0].Deduced || string(us[0].Checks) != `{"isr":"same"}` || us[1].State != UnitPending {
		t.Fatalf("%+v", us)
	}
	if err := st.SetUnit(ctx, OperationUnit{Operation: id, Unit: "zz", State: UnitDown}); err != ErrNotFound {
		t.Fatal(err)
	}
	if err := st.SetExpected(ctx, id, []byte(`[{"id":"a"}]`)); err != nil {
		t.Fatal(err)
	}
	o, _ := st.Operation(ctx, "c", id)
	if string(o.Expected) != `[{"id":"a"}]` {
		t.Fatalf("%s", o.Expected)
	}
}

func TestOperationAuditFamily(t *testing.T) {
	if _, fam := ClassifyAudit("operation.declare", nil); fam != FamilyPlatform {
		t.Fatalf("family %q", fam)
	}
}

// Two declarations at once for the same period: one is recorded, the other refused with the overlap, not both.
func TestAddOperationRefusesTwoSimultaneousOverlaps(t *testing.T) {
	ctx := context.Background()
	st := openOps(t)
	o := Operation{Cluster: "c", Kind: OperationRollingRestart, Scope: []byte(`{}`), Unit: "broker", Parallel: 1, Start: 10_000, End: 20_000, Author: "a"}
	errs := make(chan error, 8)
	for range 8 {
		go func() { _, err := st.AddOperation(ctx, o, []string{"1"}); errs <- err }()
	}
	var ok, refused int
	for range 8 {
		var over *OverlapError
		switch err := <-errs; {
		case err == nil:
			ok++
		case errors.As(err, &over):
			refused++
		default:
			t.Fatal(err)
		}
	}
	if ok != 1 || refused != 7 {
		t.Fatalf("recorded %d, refused %d", ok, refused)
	}
	if ops, _ := st.Operations(ctx, "c", 0, 0); len(ops) != 1 {
		t.Fatalf("%d operations", len(ops))
	}
}

// The date of a marking made before it was kept is read back from the audit; without an entry it stays unknown.
func TestOperationMarkingDateOnAnOlderBase(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "meta.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	before := slices.IndexFunc(metaSchema, func(s string) bool { return strings.Contains(s, "operation_unit ADD COLUMN marked_at") })
	if err := Migrate(ctx, db, metaSchema[:before]); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO operation_unit(operation, unit, state) VALUES (7, '1', 'marked'), (7, '2', 'marked'), (7, '3', 'checked')`,
		`INSERT INTO audit(ts, actor, action, target) VALUES (1234, 'a', 'operation.mark', 'c/7/1'), (99, 'a', 'operation.mark', 'c/7/3')`,
		`INSERT INTO operation(id, cluster, kind, scope, unit, parallel, start_ms, end_ms, author, note, created_ms) VALUES (7, 'c', 'rolling_restart', '', 'broker', 1, 1, 2, 'a', '', 1)`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	st, err := Open(ctx, dir, clock.NewManual(time.UnixMilli(5000)))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	us, err := st.OperationUnits(ctx, 7)
	if err != nil || len(us) != 3 || us[0].MarkedAt != 1234 || us[1].MarkedAt != 0 || us[2].MarkedAt != 0 {
		t.Fatalf("%+v %v", us, err)
	}
}
