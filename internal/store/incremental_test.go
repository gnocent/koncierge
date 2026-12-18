package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

func autoVacuumOf(t *testing.T, db *sql.DB) int {
	t.Helper()
	var m int
	if err := db.QueryRow("PRAGMA auto_vacuum").Scan(&m); err != nil {
		t.Fatal(err)
	}
	return m
}

func freePagesOf(t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRow("PRAGMA freelist_count").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// fill creates a table and gives it some weight.
func fill(t *testing.T, db *sql.DB) {
	t.Helper()
	if _, err := db.Exec("CREATE TABLE t(id INTEGER PRIMARY KEY, v BLOB)"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 200; i++ {
		if _, err := db.Exec("INSERT INTO t(v) VALUES (zeroblob(8000))"); err != nil {
			t.Fatal(err)
		}
	}
}

func roomOf(free uint64, ok bool) func(string) (uint64, bool) {
	return func(string) (uint64, bool) { return free, ok }
}

func TestANewDatabaseIsIncremental(t *testing.T) {
	db, err := OpenDB(filepath.Join(t.TempDir(), "new.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	fill(t, db)
	if m := autoVacuumOf(t, db); m != 2 {
		t.Fatalf("auto_vacuum = %d, want 2 (INCREMENTAL)", m)
	}
}

func TestADatabaseCreatedAtZeroIsRewrittenAtItsReopening(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	old, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	fill(t, old)
	if m := autoVacuumOf(t, old); m != 0 {
		t.Fatalf("the old database is at %d, want 0", m)
	}
	old.Close()
	db, err := OpenDB(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if m := autoVacuumOf(t, db); m != 0 {
		t.Fatalf("before the rewrite: %d, want 0", m)
	}
	if err := EnsureIncremental(context.Background(), db, path, roomOf(1<<40, true)); err != nil {
		t.Fatal(err)
	}
	if m := autoVacuumOf(t, db); m != 2 {
		t.Fatalf("after the rewrite: %d, want 2", m)
	}
}

func TestNoRoomNoRewrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	old, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	fill(t, old)
	old.Close()
	db, err := OpenDB(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var pages, size int64
	db.QueryRow("PRAGMA page_count").Scan(&pages)
	db.QueryRow("PRAGMA page_size").Scan(&size)
	for name, free := range map[string]func(string) (uint64, bool){
		"twice the size exactly": roomOf(uint64(2*pages*size), true),
		"not measurable":         roomOf(1<<40, false),
	} {
		if err := EnsureIncremental(context.Background(), db, path, free); err != nil {
			t.Fatal(err)
		}
		if m := autoVacuumOf(t, db); m != 0 {
			t.Fatalf("%s: auto_vacuum = %d, the database must stay at 0", name, m)
		}
	}
}

func TestPurgedPagesAreGivenBack(t *testing.T) {
	db, err := OpenDB(filepath.Join(t.TempDir(), "new.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	fill(t, db)
	if _, err := db.Exec("DELETE FROM t"); err != nil {
		t.Fatal(err)
	}
	before := freePagesOf(t, db)
	if before == 0 {
		t.Fatal("no free page after the purge")
	}
	if err := ReclaimPages(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	if after := freePagesOf(t, db); after >= before {
		t.Fatalf("free pages: %d before, %d after ReclaimPages", before, after)
	}
}
