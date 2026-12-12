package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"koncierge/internal/clock"
)

func TestIsDiskFull(t *testing.T) {
	if !IsDiskFull(fmt.Errorf("write: %w", &os.PathError{Op: "write", Path: "x", Err: syscall.ENOSPC})) {
		t.Error("ENOSPC is a full disk")
	}
	for _, err := range []error{nil, errors.New("boom"), ErrNotFound, fs.ErrPermission} {
		if IsDiskFull(err) {
			t.Errorf("%v is not a full disk", err)
		}
	}
}

// codeError carries a result code of SQLite, as *sqlite.Error does.
type codeError int

func (e codeError) Error() string { return fmt.Sprintf("sqlite error (%d)", int(e)) }
func (e codeError) Code() int     { return int(e) }

// An I/O error of SQLite (opening the -shm file of a WAL database on a full disk gives 4874) is a full disk
// when the data directory has no room left, and only then.
func TestStoreDiskFull(t *testing.T) {
	const ioErrShmSize = 4874
	st := &Store{dir: "/data"}
	room := func(free uint64, ok bool) { st.freeOf = func(string) (uint64, bool) { return free, ok } }
	room(0, true)
	for _, c := range []struct {
		err  error
		want bool
	}{
		{fmt.Errorf("open: %w", codeError(ioErrShmSize)), true},
		{codeError(10), true},  // SQLITE_IOERR itself
		{codeError(11), false}, // a corrupt database is not a full disk
		{codeError(14), false}, // nor a file that cannot be opened
		{errors.New("boom"), false},
	} {
		if got := st.DiskFull(c.err); got != c.want {
			t.Errorf("no room, %v: %v, want %v", c.err, got, c.want)
		}
	}
	room(LowRoom, true)
	if st.DiskFull(codeError(ioErrShmSize)) {
		t.Error("an I/O error with room left is not a full disk")
	}
	room(0, false) // not measurable (not Linux)
	if st.DiskFull(codeError(ioErrShmSize)) {
		t.Error("an I/O error with room unknown is not a full disk")
	}
	var none *Store
	if none.DiskFull(codeError(ioErrShmSize)) || !none.DiskFull(syscall.ENOSPC) {
		t.Error("without a store, only IsDiskFull counts")
	}
}

// The connections of meta.db stay open when nothing uses them, those of the other databases (the weeks, many)
// close after connIdle: opening a database needs room for its -wal and -shm, which a full disk refuses.
func TestMetaKeepsItsConnections(t *testing.T) {
	was := connIdle
	connIdle = 100 * time.Millisecond
	defer func() { connIdle = was }()
	dir := t.TempDir()
	ctx := context.Background()
	st, err := Open(ctx, dir, clock.Real{})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	week, err := OpenDB(filepath.Join(dir, "week.db"), false)
	if err != nil {
		t.Fatal(err)
	}
	defer week.Close()
	if _, err := st.SessionByHash(ctx, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for week.Stats().OpenConnections > 0 && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if n := week.Stats().OpenConnections; n != 0 {
		t.Fatalf("%d connections of an ordinary database still open after the idle time", n)
	}
	if w, r := st.Meta.Stats().OpenConnections, st.rdb.Stats().OpenConnections; w != 1 || r < 1 {
		t.Errorf("meta.db has %d writing and %d reading connections open, want 1 and at least 1", w, r)
	}
}
