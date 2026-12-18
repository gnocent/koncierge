package store

import (
	"log/slog"
	"os"
)

// Directories of the data directory are private (0700) and meta.db with its -wal and -shm files is 0600: the
// databases hold password hashes, sessions and the audit trail. A file system that refuses chmod is logged, not fatal.

// privateDir creates dir (and its parents) in 0700 and tightens it when it already existed wider.
func privateDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tighten(dir, 0o700)
	return nil
}

// tighten takes away from path, when it exists, the permission bits outside mode; it never adds one (a data
// directory left in 0000 stays unusable, as its owner wanted). A failure is logged.
func tighten(path string, mode os.FileMode) {
	st, err := os.Stat(path)
	if err != nil || st.Mode().Perm()&^mode == 0 {
		return
	}
	mode &= st.Mode().Perm()
	if err := os.Chmod(path, mode); err != nil {
		slog.Warn("cannot restrict the permissions of a data file", "path", path, "mode", mode.String(), "err", err)
	}
}

// tightenMeta restricts meta.db and its write-ahead files.
func tightenMeta(path string) {
	for _, suffix := range []string{"", "-wal", "-shm"} {
		tighten(path+suffix, 0o600)
	}
}
