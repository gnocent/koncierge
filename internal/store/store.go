package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sync"

	"koncierge/internal/clock"
)

// Store is the meta database of the data directory.
type Store struct {
	clock clock.Clock
	dir   string
	// freeOf measures the room of the data directory (a seam of the tests).
	freeOf func(dir string) (uint64, bool)
	// Meta is the writing pool of meta.db (one connection); reads go
	// through the reading pool.
	Meta *sql.DB
	rdb  *sql.DB
	// secrets are the server secrets already read (see Secret).
	secrets sync.Map
	// jobBrokers are the brokers of the jobs of moves already read (see ThrottledBrokers).
	jobBrokersMu sync.Mutex
	jobBrokers   map[jobKey][]int32
}

// ErrNotFound is returned for an unknown account, session or audit entry.
var ErrNotFound = errors.New("not found")

// ErrExists is returned by CreateUser for a name already taken.
var ErrExists = errors.New("already exists")

// Open opens (or creates) the data directory and its meta.db.
func Open(ctx context.Context, dir string, clk clock.Clock) (*Store, error) {
	if err := privateDir(dir); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "meta.db")
	// Overwriting what is deleted, so that the secret of a request for approval does not stay in
	// a free page of the file once it is erased: meta.db is small, unlike the history.
	w, err := OpenDB(path, true, "secure_delete(ON)")
	if err != nil {
		return nil, err
	}
	if err := EnsureIncremental(ctx, w, path, FreeSpace); err != nil {
		w.Close()
		return nil, fmt.Errorf("meta.db: %w", err)
	}
	if err := Migrate(ctx, w, metaSchema); err != nil {
		w.Close()
		return nil, fmt.Errorf("meta.db: %w", err)
	}
	// The date from which the sent alerts are all counted, by the clock of the store: written once, at the first opening.
	if _, err := w.ExecContext(ctx, `INSERT OR IGNORE INTO alert_sent_since(one, since_ms) VALUES (1, ?)`, clk.Now().UnixMilli()); err != nil {
		w.Close()
		return nil, fmt.Errorf("meta.db: %w", err)
	}
	r, err := OpenDB(path, false)
	if err != nil {
		w.Close()
		return nil, err
	}
	tightenMeta(path)
	// The sessions are read for each request: at least one connection of each pool stays open.
	KeepOpen(w)
	KeepOpen(r)
	return &Store{clock: clk, dir: dir, freeOf: FreeSpace, Meta: w, rdb: r}, nil
}

// DiskFull says whether err is a refusal for want of room: IsDiskFull, or an I/O error of SQLite while the
// data directory has less than LowRoom left (the error of a file that cannot be created or extended is not
// always the one of a full disk).
func (s *Store) DiskFull(err error) bool {
	if IsDiskFull(err) {
		return true
	}
	if s == nil || s.freeOf == nil {
		return false
	}
	if code, ok := sqliteCode(err); ok && code&0xff == sqliteIOErr {
		free, ok := s.freeOf(s.dir)
		return ok && free < LowRoom
	}
	return false
}

// ReclaimPages gives back to the file system the pages freed by the purges of meta.db (see ReclaimPages).
func (s *Store) ReclaimPages(ctx context.Context) error { return ReclaimPages(ctx, s.Meta) }

// Close closes the database.
func (s *Store) Close() error {
	return errors.Join(s.rdb.Close(), s.Meta.Close())
}

func nullStr(v string) any {
	if v == "" {
		return nil
	}
	return v
}
