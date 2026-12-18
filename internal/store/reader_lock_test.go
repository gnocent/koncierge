package store

import (
	"context"
	"database/sql/driver"
	"errors"
	"path/filepath"
	"testing"
)

// A reading connection that opens must not take the lock of writing: a transaction of the writing connection that
// has read and then writes would be refused at once ("database is locked"), without the wait of busy_timeout.
func TestAReaderThatOpensDoesNotRefuseAWriteInProgress(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "x.db")
	w, err := OpenDB(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if _, err := w.Exec("CREATE TABLE t(id INTEGER PRIMARY KEY, v TEXT)"); err != nil {
		t.Fatal(err)
	}
	r, err := OpenDB(path, false)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	for i := 0; i < 20; i++ {
		tx, err := w.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		var n int
		if err := tx.QueryRow("SELECT count(*) FROM t").Scan(&n); err != nil {
			t.Fatal(err)
		}
		// A connection of the reading pool opens between the read and the write.
		c, err := r.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := c.PingContext(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec("INSERT INTO t(v) VALUES ('x')"); err != nil {
			t.Fatalf("write %d after a reader opened: %v", i, err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		// Closed, not given back: the next turn opens a new connection.
		if err := c.Raw(func(any) error { return driver.ErrBadConn }); !errors.Is(err, driver.ErrBadConn) {
			t.Fatal(err)
		}
		c.Close()
	}
}
