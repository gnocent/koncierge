package main

import (
	"bytes"
	"context"
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"koncierge/internal/clock"
	"koncierge/internal/store"
)

// backupConfig lays a data directory with the meta database and one week file, and
// writes a configuration that points to it.
func backupConfig(t *testing.T) (cfgPath, dataDir string) {
	t.Helper()
	dataDir = filepath.Join(t.TempDir(), "data")
	st, err := store.Open(context.Background(), dataDir, clock.Real{})
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	week := filepath.Join(dataDir, "clusters", "prod-a", "2026-W45.db")
	if err := os.MkdirAll(filepath.Dir(week), 0o750); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", week)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE TABLE t (a INTEGER); INSERT INTO t VALUES (1)"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	return writeConfig(t, "server:\n  data_dir: "+dataDir+"\n"), dataDir
}

func TestBackupCmd(t *testing.T) {
	cfg, _ := backupConfig(t)
	// The folder may come before or after the flags.
	for _, folderFirst := range []bool{false, true} {
		target := filepath.Join(t.TempDir(), "save")
		args := []string{"backup", "-config", cfg, target}
		if folderFirst {
			args = []string{"backup", target, "-config", cfg}
		}
		var out, errOut bytes.Buffer
		if code := run(context.Background(), args, noEnv, nil, &out, &errOut); code != 0 {
			t.Fatalf("%v: code %d, stderr %q", args, code, errOut.String())
		}
		lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
		if len(lines) != 6 {
			t.Fatalf("%d lines: %q", len(lines), out.String())
		}
		if !strings.HasPrefix(lines[0], "ok  meta.db ") || !strings.HasPrefix(lines[1], "ok  clusters/prod-a/2026-W45.db ") {
			t.Errorf("file lines: %q", lines[:2])
		}
		if !strings.HasPrefix(lines[2], "total   2 files, ") || lines[3] != "integrity verified (2 files)" || !strings.Contains(lines[4], "data_dir") {
			t.Errorf("closing lines: %q", lines[2:])
		}
		if _, err := os.Stat(filepath.Join(target, "clusters", "prod-a", "2026-W45.db")); err != nil {
			t.Error(err)
		}
		// The folder now holds something: a second run is refused, and says so.
		errOut.Reset()
		if code := run(context.Background(), args, noEnv, nil, io.Discard, &errOut); code != 1 || !strings.Contains(errOut.String(), "not empty") {
			t.Errorf("second run: code %d, stderr %q", code, errOut.String())
		}
	}
}

func TestBackupCmdFailures(t *testing.T) {
	cfg, dataDir := backupConfig(t)
	var errOut bytes.Buffer
	missing := writeConfig(t, "auth:\n  mode: oidc\n")
	if code := run(context.Background(), []string{"backup", "-config", missing, t.TempDir() + "/x"}, noEnv, nil, io.Discard, &errOut); code != 1 || !strings.Contains(errOut.String(), "invalid configuration") {
		t.Errorf("invalid configuration: code %d, stderr %q", code, errOut.String())
	}
	// A target inside data_dir, and a data_dir that holds no database: exit 1, nothing left.
	errOut.Reset()
	inside := filepath.Join(dataDir, "save")
	if code := run(context.Background(), []string{"backup", "-config", cfg, inside}, noEnv, nil, io.Discard, &errOut); code != 1 || errOut.Len() == 0 {
		t.Errorf("inside data_dir: code %d, stderr %q", code, errOut.String())
	}
	if _, err := os.Stat(inside + ".partial"); !os.IsNotExist(err) {
		t.Errorf("partial left: %v", err)
	}
	empty := writeConfig(t, "server:\n  data_dir: "+t.TempDir()+"\n")
	if code := run(context.Background(), []string{"backup", "-config", empty, t.TempDir() + "/x"}, noEnv, nil, io.Discard, io.Discard); code != 1 {
		t.Errorf("no database: code %d", code)
	}
}
