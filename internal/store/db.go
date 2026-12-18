// Package store persists the meta database (meta.db in the data
// directory): accounts, sessions and the audit trail. The
// per-cluster history databases live elsewhere; OpenDB and Migrate are
// exported so that they open their files the same way.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"modernc.org/sqlite" // pure Go SQLite driver (CGO_ENABLED=0)
)

// Connections of one database. SQLite has a single writer: the writing pool
// holds one connection, so that writers queue in Go instead of failing on a
// busy database. In WAL mode readers do not wait for the writer nor the
// writer for them, so reads get their own pool. Each connection has its own
// page cache, freed when the connection closes: idle connections are closed.
const (
	writerCacheKiB = 16 << 10 // 16 MiB
	readerCacheKiB = 4 << 10  // 4 MiB per read connection
	readConns      = 4        // simultaneous reads of one database
	walLimit       = 64 << 20 // bytes the WAL keeps on disk after a checkpoint
)

// connIdle is how long a connection may stay unused before it is closed. A
// trial of the tests shortens it (KONCIERGE_TEST_CONN_IDLE, a duration); nothing
// else reads that variable.
var connIdle = func() time.Duration {
	if d, err := time.ParseDuration(os.Getenv("KONCIERGE_TEST_CONN_IDLE")); err == nil && d > 0 {
		return d
	}
	return 10 * time.Minute
}()

// ErrNewerSchema refuses a database written by a later version of Koncierge.
var ErrNewerSchema = errors.New("database written by a newer version")

// sqliteFull is SQLITE_FULL, "database or disk is full".
const sqliteFull = 13

// IsDiskFull says whether err is a write refused for want of room: SQLite's
// SQLITE_FULL (whatever its extended code) or the system's ENOSPC.
func IsDiskFull(err error) bool {
	var se *sqlite.Error
	if errors.As(err, &se) && se.Code()&0xff == sqliteFull {
		return true
	}
	return errors.Is(err, syscall.ENOSPC)
}

// sqliteIOErr is SQLITE_IOERR: an error of the file system under SQLite. Opening a
// database in WAL mode on a full disk gives one (4874, SQLITE_IOERR_SHMSIZE: the
// -shm file cannot be extended).
const sqliteIOErr = 10

// LowRoom is the room of a data directory under which an I/O error of SQLite is taken for a full disk.
const LowRoom = 1 << 20

// sqliteCode is the result code of SQLite carried by err (an interface, which the tests satisfy without a database).
func sqliteCode(err error) (int, bool) {
	var c interface{ Code() int }
	if errors.As(err, &c) {
		return c.Code(), true
	}
	return 0, false
}

// KeepOpen keeps the connections of db open whatever the time they are unused. Opening a database in WAL
// mode creates its -wal and -shm files, which a full disk refuses (a trial of the full disk: "disk I/O error
// (4874)"): the database of the sessions must not need to be opened again while the disk is full.
func KeepOpen(db *sql.DB) { db.SetConnMaxIdleTime(0) }

// OpenDB opens a SQLite database in WAL mode: the writing pool (one
// connection) when writer is set, else the reading pool of the same file. pragmas are more
// settings for each connection, as "secure_delete(ON)".
func OpenDB(path string, writer bool, pragmas ...string) (*sql.DB, error) {
	cache := readerCacheKiB
	if writer {
		cache = writerCacheKiB
	}
	q := url.Values{}
	for _, p := range []string{
		"auto_vacuum(INCREMENTAL)", // first: it counts only before the first table (a new file); see EnsureIncremental for the others
		"journal_mode(WAL)",
		"synchronous(NORMAL)", // durable at checkpoints; a crash loses at most the last transactions
		"busy_timeout(10000)",
		"foreign_keys(OFF)",
		"temp_store(MEMORY)",
		fmt.Sprintf("cache_size(-%d)", cache), // page cache of each connection, in KiB
		fmt.Sprintf("journal_size_limit(%d)", walLimit),
	} {
		if !writer && strings.HasPrefix(p, "auto_vacuum(") {
			// The writing connection alone sets the mode. The pragma takes the lock of writing: set by a reading
			// connection that opens, it refused at once ("database is locked") a transaction of the writer that had
			// read and was about to write, without the wait of busy_timeout.
			continue
		}
		q.Add("_pragma", p)
	}
	for _, p := range pragmas {
		q.Add("_pragma", p)
	}
	// Escaped: a # would end the file name, and every database would share one file.
	dsn := "file:" + (&url.URL{Path: path}).EscapedPath() + "?" + q.Encode()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if writer {
		db.SetMaxOpenConns(1)
	} else {
		db.SetMaxOpenConns(readConns)
	}
	db.SetConnMaxIdleTime(connIdle)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	return db, nil
}

// rewriteMu serializes the rewrites of EnsureIncremental.
var rewriteMu sync.Mutex

// reclaimPages is how many free pages a purge gives back to the file system at once.
const reclaimPages = 1000

// ReclaimPages gives back to the file system up to reclaimPages free pages of the database db (the writing pool),
// after a purge. It does nothing for a database that is not in incremental auto-vacuum mode.
func ReclaimPages(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, fmt.Sprintf("PRAGMA incremental_vacuum(%d)", reclaimPages))
	return err
}

// EnsureIncremental brings a database created before the incremental auto-vacuum mode into it: the mode is set by
// the pragmas of OpenDB, but a file that already has tables takes it only by a VACUUM, once, outside any
// transaction (so before Migrate). The rewrite needs a temporary file and the WAL: it is done only when the
// room left, measured by free on the directory of path, is more than twice the size of the database. Otherwise
// it is logged and the next start tries again. A new database, or one already converted, costs one pragma.
func EnsureIncremental(ctx context.Context, db *sql.DB, path string, free func(dir string) (uint64, bool)) error {
	var mode int
	if err := db.QueryRowContext(ctx, "PRAGMA auto_vacuum").Scan(&mode); err != nil {
		return err
	}
	if mode == 2 {
		return nil
	}
	rewriteMu.Lock() // the databases of the clusters go one after the other: one temporary file at a time
	defer rewriteMu.Unlock()
	var pages, size int64
	if err := db.QueryRowContext(ctx, "PRAGMA page_count").Scan(&pages); err != nil {
		return err
	}
	if err := db.QueryRowContext(ctx, "PRAGMA page_size").Scan(&size); err != nil {
		return err
	}
	dbSize := pages * size
	room, ok := free(filepath.Dir(path))
	if !ok || int64(room) <= 2*dbSize {
		slog.Warn("not enough room to rewrite the database for incremental auto-vacuum, left to the next start",
			"path", path, "size", dbSize, "free", room, "measured", ok)
		return nil
	}
	slog.Info("rewriting the database for incremental auto-vacuum", "path", path, "size", dbSize)
	start := time.Now()
	if err := vacuum(ctx, db); err != nil {
		return fmt.Errorf("auto-vacuum of %s: %w", path, err)
	}
	slog.Info("database rewritten for incremental auto-vacuum", "path", path, "took", time.Since(start).String())
	return nil
}

// Migrate applies the numbered schema steps not yet applied (PRAGMA
// user_version holds the number of applied steps). Steps are append-only:
// never edit a released step, add a new one.
func Migrate(ctx context.Context, db *sql.DB, steps []string) error {
	var v int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return err
	}
	if v > len(steps) {
		return fmt.Errorf("%w: schema step %d, this version stops at %d", ErrNewerSchema, v, len(steps))
	}
	for i := v; i < len(steps); i++ {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, steps[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", i+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}
