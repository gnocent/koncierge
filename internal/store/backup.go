package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ErrBackupTargetNotEmpty refuses a target that already holds something.
var ErrBackupTargetNotEmpty = errors.New("backup target is not empty")

// ErrBackupNoSpace refuses a target disk with less room than the database takes.
var ErrBackupNoSpace = errors.New("not enough room on the backup target")

// Seams of the tests: the free space of a disk cannot be made up, and a week deleted
// during the copy has to be deleted at a known moment (after the listing).
var (
	freeSpaceOf = freeSpace
	backupHook  func()
)

// FreeSpace is the room a process without privileges has in the file system holding dir (Linux only: false
// when it cannot be told), for the messages of the commands.
func FreeSpace(dir string) (uint64, bool) { return freeSpace(dir) }

// HumanBytes writes a size as the messages of the commands do (KiB, MiB…).
func HumanBytes(n int64) string { return humanBytes(n) }

// BackupFile is one database copied.
type BackupFile struct {
	Path     string        // in the data directory and in the backup, with slashes: meta.db, clusters/prod-a/2026-W45.db
	Size     int64         // bytes of the copy
	Duration time.Duration // copy and integrity check
}

// BackupReport is what Backup did.
type BackupReport struct {
	Files    []BackupFile
	Skipped  []string      // week files the retention deleted during the copy
	Size     int64         // bytes of the copies
	Duration time.Duration // the whole backup
	Verified int           // copies whose integrity_check answered ok (all of Files)
}

// Backup copies every database of dataDir (meta.db, then for each cluster marks.db
// and each week file) into target, while the server runs and writes: each file is
// copied by VACUUM INTO from a read connection, a consistent snapshot of its own
// that does not stop the writer (the WAL of the original grows until the copy
// ends). Each copy then goes through integrity_check and is synced. The tree of
// target is the one of dataDir, so that a restoration is replacing data_dir by it.
//
// Everything is written into target+".partial", renamed to target at the end; when
// target exists (an empty directory, a mounted volume), it is written into target/.partial
// instead, its content moved up into target and the room measured on target itself. On any
// failure the partial directory is removed and target is empty again. A target that holds something (an empty
// directory is fine), or lies in dataDir, or a disk with less free space than the
// databases and their WALs weigh (measured on Linux only, see freeSpace) is
// refused before any copy. A week file that the retention deletes during the copy is
// left out and named in Skipped. onFile (nil: none) is called as each file is copied and
// verified, before the next one starts: a database of several Gio takes minutes.
func Backup(ctx context.Context, dataDir, target string, onFile func(BackupFile)) (*BackupReport, error) {
	start := time.Now()
	dataDir, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, err
	}
	target, err = filepath.Abs(target)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(dataDir, "meta.db")); err != nil {
		return nil, fmt.Errorf("%s holds no meta.db, is it the data directory? %w", dataDir, err)
	}
	if rel, err := filepath.Rel(dataDir, target); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("backup target %s is inside the data directory %s", target, dataDir)
	}
	if err := checkEmptyTarget(target); err != nil {
		return nil, err
	}
	// A target that exists (an empty directory, often a mounted volume that cannot be removed or
	// renamed, and whose parent may be another disk or not writable) is worked in: the copy is made
	// in a directory inside it and its content is moved up at the end. A target that does not exist
	// is worked beside (target.partial), renamed at the end.
	_, statErr := os.Stat(target)
	inside := statErr == nil
	partial, measured := target+".partial", firstExistingDir(filepath.Dir(target))
	if inside {
		partial, measured = filepath.Join(target, backupWorkDir), target
	}
	if _, err := os.Lstat(partial); err == nil {
		return nil, fmt.Errorf("%w: %s is left by an earlier backup, remove it", ErrBackupTargetNotEmpty, partial)
	}
	sources, need, err := backupSources(dataDir)
	if err != nil {
		return nil, err
	}
	if backupHook != nil {
		backupHook()
	}
	if free, ok := freeSpaceOf(measured); ok && free < uint64(need) {
		return nil, fmt.Errorf("%w: %s free in %s, the databases take %s", ErrBackupNoSpace, humanBytes(int64(free)), measured, humanBytes(need))
	}
	if !inside {
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return nil, err
		}
	}
	if err := os.Mkdir(partial, 0o700); err != nil {
		return nil, err
	}
	done := false
	var moved []string // entries already moved up into an existing target
	defer func() {
		if !done {
			os.RemoveAll(partial)
			for _, p := range moved {
				os.RemoveAll(p)
			}
		}
	}()

	rep := &BackupReport{}
	for _, src := range sources {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		dst := filepath.Join(partial, filepath.FromSlash(src.rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return nil, err
		}
		t0 := time.Now()
		srcPath := filepath.Join(dataDir, filepath.FromSlash(src.rel))
		size, err := copyDatabase(ctx, srcPath, dst)
		if src.week && !exists(srcPath) {
			// Deleted by the retention during the copy, or before it opened: not kept.
			os.Remove(dst)
			rep.Skipped = append(rep.Skipped, src.rel)
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", src.rel, err)
		}
		file := BackupFile{Path: src.rel, Size: size, Duration: time.Since(t0)}
		rep.Files = append(rep.Files, file)
		rep.Size += size
		rep.Verified++
		if onFile != nil {
			onFile(file)
		}
	}
	if inside {
		entries, err := os.ReadDir(partial)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			dst := filepath.Join(target, e.Name())
			if err := os.Rename(filepath.Join(partial, e.Name()), dst); err != nil {
				return nil, err
			}
			moved = append(moved, dst)
		}
		if err := os.Remove(partial); err != nil {
			return nil, err
		}
		syncDir(target)
	} else {
		if err := os.Rename(partial, target); err != nil {
			return nil, err
		}
		syncDir(filepath.Dir(target))
	}
	done = true
	rep.Duration = time.Since(start)
	return rep, nil
}

// backupWorkDir is the directory, inside an existing target, where the copy is made.
const backupWorkDir = ".partial"

// firstExistingDir is dir, or its nearest ancestor that exists: where the room is measured for a
// target whose parents are yet to be created.
func firstExistingDir(dir string) string {
	for {
		if _, err := os.Stat(dir); err == nil {
			return dir
		}
		up := filepath.Dir(dir)
		if up == dir {
			return dir
		}
		dir = up
	}
}

type backupSource struct {
	rel  string // slash-separated, from the data directory
	week bool
}

// backupSources lists the databases to copy, in the order they are copied, and the
// bytes they and their WALs take.
func backupSources(dataDir string) ([]backupSource, int64, error) {
	out := []backupSource{{rel: "meta.db"}}
	clusters, err := os.ReadDir(filepath.Join(dataDir, "clusters"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, 0, err
	}
	for _, c := range clusters {
		if !c.IsDir() {
			continue
		}
		entries, err := os.ReadDir(filepath.Join(dataDir, "clusters", c.Name()))
		if err != nil {
			return nil, 0, err
		}
		var weeks []string
		marks := false
		for _, e := range entries {
			switch {
			case e.Name() == "marks.db":
				marks = true
			case weekFile.MatchString(e.Name()):
				weeks = append(weeks, e.Name())
			}
		}
		sort.Strings(weeks) // YYYY-Www: the oldest first
		if marks {
			out = append(out, backupSource{rel: "clusters/" + c.Name() + "/marks.db"})
		}
		for _, w := range weeks {
			out = append(out, backupSource{rel: "clusters/" + c.Name() + "/" + w, week: true})
		}
	}
	var need int64
	for _, s := range out {
		p := filepath.Join(dataDir, filepath.FromSlash(s.rel))
		for _, f := range []string{p, p + "-wal"} {
			if st, err := os.Stat(f); err == nil {
				need += st.Size()
			}
		}
	}
	return out, need, nil
}

// checkEmptyTarget accepts a target that does not exist or is an empty directory.
func checkEmptyTarget(target string) error {
	st, err := os.Stat(target)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !st.IsDir() {
		return fmt.Errorf("%w: %s is a file", ErrBackupTargetNotEmpty, target)
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		return err
	}
	if len(entries) == 1 && entries[0].Name() == backupWorkDir {
		return fmt.Errorf("%w: %s is left by an earlier backup, remove it", ErrBackupTargetNotEmpty, filepath.Join(target, backupWorkDir))
	}
	if len(entries) > 0 {
		return fmt.Errorf("%w: %s holds %d entries", ErrBackupTargetNotEmpty, target, len(entries))
	}
	return nil
}

// copyDatabase copies src into dst by VACUUM INTO from a read-only connection,
// checks the copy and syncs it. It returns the size of the copy.
func copyDatabase(ctx context.Context, src, dst string) (int64, error) {
	// mode=ro: the source is not created when the retention has just deleted it.
	db, err := openOnly("file:"+(&url.URL{Path: src}).EscapedPath()+"?mode=ro&_pragma=busy_timeout(10000)", 1)
	if err != nil {
		return 0, err
	}
	_, err = db.ExecContext(ctx, "VACUUM INTO ?", dst)
	db.Close()
	if err != nil {
		return 0, fmt.Errorf("copy: %w", err)
	}
	if err := checkIntegrity(ctx, dst); err != nil {
		return 0, err
	}
	f, err := os.OpenFile(dst, os.O_RDWR, 0)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	tighten(dst, 0o600)
	if err := f.Sync(); err != nil {
		return 0, err
	}
	st, err := f.Stat()
	if err != nil {
		return 0, err
	}
	return st.Size(), nil
}

// checkIntegrity runs PRAGMA integrity_check on a copy, through a connection of its
// own that leaves no -wal or -shm behind.
func checkIntegrity(ctx context.Context, path string) error {
	db, err := openOnly("file:"+(&url.URL{Path: path}).EscapedPath()+"?_pragma=journal_mode(DELETE)", 1)
	if err != nil {
		return fmt.Errorf("integrity_check: %w", err)
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, "PRAGMA integrity_check")
	if err != nil {
		return fmt.Errorf("integrity_check: %w", err)
	}
	defer rows.Close()
	var msgs []string
	for rows.Next() {
		var m string
		if err := rows.Scan(&m); err != nil {
			return fmt.Errorf("integrity_check: %w", err)
		}
		if m != "ok" && len(msgs) < 5 {
			msgs = append(msgs, m)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("integrity_check: %w", err)
	}
	if len(msgs) > 0 {
		return fmt.Errorf("integrity_check of the copy: %s", strings.Join(msgs, "; "))
	}
	return nil
}

func openOnly(dsn string, conns int) (*sql.DB, error) {
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(conns)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// syncDir makes the rename durable; best effort, not every system syncs a directory.
func syncDir(dir string) {
	if f, err := os.Open(dir); err == nil {
		f.Sync()
		f.Close()
	}
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}
