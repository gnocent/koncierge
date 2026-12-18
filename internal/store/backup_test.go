package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/source"
)

// backupEnv is a data directory with a meta.db and two clusters: c1 with two week
// files (W44 and W45) and a marks.db, c2 with one week.
type backupEnv struct {
	*henv
	st    *Store
	c2    *History
	early *source.Topology // in W44, c1
	late  *source.Topology // in W45, c1
}

func newBackupEnv(t *testing.T) *backupEnv {
	t.Helper()
	e := &backupEnv{henv: newHEnv(t)}
	st, err := Open(e.ctx, e.dir, e.clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	e.st = st
	if err := st.CreateUser(e.ctx, User{Name: "alice", Role: "reader", Source: "local", Password: "h"}); err != nil {
		t.Fatal(err)
	}
	e.early = baseTopo(hist0.UnixMilli())
	e.ingest(e.early, CaptureOK)
	e.early = next(e.early, time.Minute)
	e.early.Topic("orders").Partitions[0].Leader = 4
	e.ingest(e.early, CaptureOK)
	monday := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	e.late = next(e.early, 0)
	e.late.At = monday.Add(time.Hour).UnixMilli()
	e.late.Topic("orders").Partitions[1].Leader = 5
	e.ingest(e.late, CaptureOK)
	if err := e.h.PutMarks(e.ctx, []byte("marks")); err != nil {
		t.Fatal(err)
	}
	c2, err := OpenHistory(e.ctx, e.dir, "c2", e.clk, testRetention)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c2.Close() })
	e.c2 = c2
	if _, _, err := c2.Ingest(e.ctx, baseTopo(hist0.UnixMilli()), CaptureOK, time.Millisecond); err != nil {
		t.Fatal(err)
	}
	return e
}

func relPaths(r *BackupReport) []string {
	var out []string
	for _, f := range r.Files {
		out = append(out, f.Path)
	}
	return out
}

// assertCopy reopens a backup the way the server does and reads the states back.
func (e *backupEnv) assertCopy(target string) {
	e.t.Helper()
	st, err := Open(e.ctx, target, clock.NewManual(hist0))
	if err != nil {
		e.t.Fatalf("Open on the copy: %v", err)
	}
	defer st.Close()
	if u, err := st.User(e.ctx, "alice"); err != nil || u.Password != "h" {
		e.t.Fatalf("user in the copy: %+v %v", u, err)
	}
	h, err := OpenHistory(e.ctx, target, "c1", clock.NewManual(hist0), testRetention)
	if err != nil {
		e.t.Fatalf("OpenHistory on the copy: %v", err)
	}
	defer h.Close()
	for _, want := range []*source.Topology{e.early, e.late} {
		got, c, err := h.StateAt(e.ctx, want.At)
		if err != nil || got == nil || c == nil {
			e.t.Fatalf("state at %d in the copy: %v", want.At, err)
		}
		if a, b := canon(got), canon(want); a != b {
			e.t.Fatalf("state at %d differs in the copy: %s", want.At, firstDiff(a, b))
		}
	}
	if len(h.Weeks()) != 2 {
		e.t.Fatalf("weeks in the copy: %+v", h.Weeks())
	}
}

func TestBackupCopiesEveryFileAndReopens(t *testing.T) {
	e := newBackupEnv(t)
	target := filepath.Join(t.TempDir(), "save", "2026-11-16")
	var called []string
	rep, err := Backup(e.ctx, e.dir, target, func(f BackupFile) { called = append(called, f.Path) })
	if err != nil {
		t.Fatal(err)
	}
	if got := relPaths(rep); !slices.Equal(called, got) {
		t.Fatalf("onFile saw %v, report %v", called, got)
	}
	want := []string{"meta.db", "clusters/c1/marks.db", "clusters/c1/2026-W44.db", "clusters/c1/2026-W45.db", "clusters/c2/marks.db", "clusters/c2/2026-W44.db"}
	if got := relPaths(rep); !slices.Equal(got, want) {
		t.Fatalf("files %v, want %v", got, want)
	}
	if rep.Verified != len(want) || len(rep.Skipped) != 0 || rep.Size <= 0 || rep.Duration <= 0 {
		t.Fatalf("report %+v", rep)
	}
	for _, f := range rep.Files {
		st, err := os.Stat(filepath.Join(target, filepath.FromSlash(f.Path)))
		if err != nil || st.Size() != f.Size || f.Size <= 0 {
			t.Fatalf("%s: %v size %d, reported %d", f.Path, err, st.Size(), f.Size)
		}
	}
	if _, err := os.Stat(target + ".partial"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("partial left: %v", err)
	}
	// Nothing but the databases: no -wal or -shm of the copies.
	err = filepath.WalkDir(target, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && filepath.Ext(p) != ".db" {
			t.Errorf("extra file %s", p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	e.assertCopy(target)
}

// The server keeps writing (captures, audit) while the copy runs; what was written
// before the copy began is in it, and the copy is a database that opens.
func TestBackupWhileTheServerWrites(t *testing.T) {
	e := newBackupEnv(t)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wrote := make(chan struct{}, 1)
	wg.Add(1)
	go func() {
		defer wg.Done()
		cur := next(e.late, time.Minute)
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			cur = next(cur, 30*time.Second)
			cur.Topic("orders").Partitions[2].Leader = int32(1 + i%6)
			if _, _, err := e.h.Ingest(e.ctx, cur, CaptureOK, time.Millisecond); err != nil {
				t.Errorf("ingest during the backup: %v", err)
				return
			}
			if err := e.st.Audit(e.ctx, "alice", "test", "x", nil); err != nil {
				t.Errorf("audit during the backup: %v", err)
				return
			}
			select {
			case wrote <- struct{}{}:
			default:
			}
		}
	}()
	<-wrote
	var target string
	for i := range 3 {
		target = filepath.Join(t.TempDir(), "save")
		rep, err := Backup(e.ctx, e.dir, target, nil)
		if err != nil {
			t.Fatalf("backup %d: %v", i, err)
		}
		if rep.Verified != len(rep.Files) {
			t.Fatalf("report %+v", rep)
		}
		e.assertCopy(target)
	}
	close(stop)
	wg.Wait()
}

func TestBackupRefusesATargetThatIsNotEmpty(t *testing.T) {
	e := newBackupEnv(t)
	base := t.TempDir()
	full := filepath.Join(base, "full")
	if err := os.Mkdir(full, 0o750); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(full, "keep.txt")
	if err := os.WriteFile(keep, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Backup(e.ctx, e.dir, full, nil); !errors.Is(err, ErrBackupTargetNotEmpty) {
		t.Fatalf("directory with a file: %v", err)
	}
	if b, err := os.ReadFile(keep); err != nil || string(b) != "mine" {
		t.Fatalf("file touched: %q %v", b, err)
	}
	if entries, _ := os.ReadDir(full); len(entries) != 1 {
		t.Fatalf("target changed: %v", entries)
	}
	file := filepath.Join(base, "file")
	os.WriteFile(file, nil, 0o600)
	if _, err := Backup(e.ctx, e.dir, file, nil); !errors.Is(err, ErrBackupTargetNotEmpty) {
		t.Fatalf("a file: %v", err)
	}
	// A partial left by an earlier backup is not overwritten.
	os.Mkdir(filepath.Join(base, "again.partial"), 0o750)
	if _, err := Backup(e.ctx, e.dir, filepath.Join(base, "again"), nil); !errors.Is(err, ErrBackupTargetNotEmpty) {
		t.Fatalf("partial: %v", err)
	}
	// Inside the data directory it would copy into itself.
	if _, err := Backup(e.ctx, e.dir, filepath.Join(e.dir, "save"), nil); err == nil {
		t.Fatal("target in the data directory accepted")
	}
	// Not a data directory: nothing is created either.
	if _, err := Backup(e.ctx, t.TempDir(), filepath.Join(base, "nodata"), nil); err == nil {
		t.Fatal("empty directory accepted as data directory")
	}
	if _, err := os.Stat(filepath.Join(base, "nodata.partial")); err == nil {
		t.Fatal("partial created")
	}
	// An empty directory is a target.
	empty := filepath.Join(base, "empty")
	os.Mkdir(empty, 0o750)
	if _, err := Backup(e.ctx, e.dir, empty, nil); err != nil {
		t.Fatalf("empty directory: %v", err)
	}
	e.assertCopy(empty)
}

func TestBackupRefusesATargetDiskThatIsTooSmall(t *testing.T) {
	e := newBackupEnv(t)
	freeSpaceOf = func(string) (uint64, bool) { return 1 << 10, true }
	t.Cleanup(func() { freeSpaceOf = freeSpace })
	target := filepath.Join(t.TempDir(), "save")
	if _, err := Backup(e.ctx, e.dir, target, nil); !errors.Is(err, ErrBackupNoSpace) {
		t.Fatalf("got %v", err)
	}
	for _, p := range []string{target, target + ".partial"} {
		if _, err := os.Stat(p); err == nil {
			t.Fatalf("%s left", p)
		}
	}
}

func TestFreeSpaceIsMeasuredOnLinux(t *testing.T) {
	n, ok := freeSpace(t.TempDir())
	if runtime.GOOS == "linux" && (!ok || n == 0) {
		t.Fatalf("free space %d %v", n, ok)
	}
}

// A copy that fails leaves neither the partial directory nor the target.
func TestBackupFailureLeavesNothing(t *testing.T) {
	e := newBackupEnv(t)
	e.h.Close()
	e.c2.Close()
	e.st.Close()
	// The second week of c1 is not a database any more.
	bad := filepath.Join(e.dir, "clusters", "c1", "2026-W45.db")
	os.Remove(bad + "-wal")
	os.Remove(bad + "-shm")
	if err := os.WriteFile(bad, []byte("this is not a SQLite file, and long enough to be read as one header or not"), 0o600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "save")
	_, err := Backup(e.ctx, e.dir, target, nil)
	if err == nil || !strings.Contains(err.Error(), "2026-W45.db") {
		t.Fatalf("a corrupt file was copied: %v", err)
	}
	t.Log(err)
	for _, p := range []string{target, target + ".partial"} {
		if _, err := os.Stat(p); err == nil {
			t.Fatalf("%s left", p)
		}
	}
	// A cancelled context stops the same way.
	ctx, cancel := context.WithCancel(e.ctx)
	cancel()
	if _, err := Backup(ctx, e.dir, target, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled: %v", err)
	}
	if _, err := os.Stat(target + ".partial"); err == nil {
		t.Fatal("partial left after a cancel")
	}
}

// A week the retention deletes between the listing and the copy is left out and told.
func TestBackupSkipsAWeekDeletedDuringTheCopy(t *testing.T) {
	e := newBackupEnv(t)
	backupHook = func() {
		if err := e.h.deleteWeek(WeekOf(e.early.At)); err != nil {
			t.Error(err)
		}
	}
	t.Cleanup(func() { backupHook = nil })
	target := filepath.Join(t.TempDir(), "save")
	rep, err := Backup(e.ctx, e.dir, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(rep.Skipped, []string{"clusters/c1/2026-W44.db"}) {
		t.Fatalf("skipped %v", rep.Skipped)
	}
	if slices.Contains(relPaths(rep), "clusters/c1/2026-W44.db") {
		t.Fatalf("files %v", relPaths(rep))
	}
	if _, err := os.Stat(filepath.Join(target, "clusters", "c1", "2026-W44.db")); err == nil {
		t.Fatal("deleted week in the copy")
	}
	if rep.Verified != len(rep.Files) {
		t.Fatalf("report %+v", rep)
	}
}

// With the server stopped (no -shm, no -wal), the copy works too.
func TestBackupOfAStoppedServer(t *testing.T) {
	e := newBackupEnv(t)
	e.h.Close()
	e.c2.Close()
	e.st.Close()
	target := filepath.Join(t.TempDir(), "save")
	if _, err := Backup(e.ctx, e.dir, target, nil); err != nil {
		t.Fatal(err)
	}
	e.assertCopy(target)
}

// measuredDirs replaces the measure of free space by one that records the directories asked.
func measuredDirs(t *testing.T) *[]string {
	t.Helper()
	var asked []string
	freeSpaceOf = func(d string) (uint64, bool) { asked = append(asked, d); return 1 << 40, true }
	t.Cleanup(func() { freeSpaceOf = freeSpace })
	return &asked
}

// A target that exists (a volume mounted on it) is worked in, and the room is the one of the target
// itself, not of its parent.
func TestBackupIntoAnExistingEmptyTarget(t *testing.T) {
	e := newBackupEnv(t)
	asked := measuredDirs(t)
	target := filepath.Join(t.TempDir(), "mnt")
	if err := os.Mkdir(target, 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err := Backup(e.ctx, e.dir, target, nil); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(*asked, []string{target}) {
		t.Fatalf("room measured on %v, want the target %s", *asked, target)
	}
	entries, _ := os.ReadDir(target)
	var names []string
	for _, en := range entries {
		names = append(names, en.Name())
	}
	if !slices.Equal(names, []string{"clusters", "meta.db"}) {
		t.Fatalf("target holds %v", names)
	}
	e.assertCopy(target)
}

// The parent of a mounted volume is often not writable by the process: nothing is created there.
func TestBackupIntoAnExistingTargetWhoseParentIsNotWritable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes anywhere")
	}
	e := newBackupEnv(t)
	parent := t.TempDir()
	target := filepath.Join(parent, "backup")
	if err := os.Mkdir(target, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(parent, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(parent, 0o700) })
	if _, err := Backup(e.ctx, e.dir, target, nil); err != nil {
		t.Fatal(err)
	}
	e.assertCopy(target)
}

// A failure while copying into an existing target leaves it empty, as it was.
func TestBackupFailureIntoAnExistingTargetLeavesItEmpty(t *testing.T) {
	e := newBackupEnv(t)
	e.h.Close()
	e.c2.Close()
	e.st.Close()
	bad := filepath.Join(e.dir, "clusters", "c1", "2026-W45.db")
	os.Remove(bad + "-wal")
	os.Remove(bad + "-shm")
	if err := os.WriteFile(bad, []byte("this is not a SQLite file, and long enough to be read as one header or not"), 0o600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "mnt")
	if err := os.Mkdir(target, 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err := Backup(e.ctx, e.dir, target, nil); err == nil {
		t.Fatal("a corrupt file was copied")
	}
	if entries, err := os.ReadDir(target); err != nil || len(entries) != 0 {
		t.Fatalf("target after the failure: %v %v", entries, err)
	}
	// Too small a volume: refused before anything is made in it.
	freeSpaceOf = func(string) (uint64, bool) { return 1 << 10, true }
	t.Cleanup(func() { freeSpaceOf = freeSpace })
	if _, err := Backup(e.ctx, e.dir, target, nil); !errors.Is(err, ErrBackupNoSpace) {
		t.Fatalf("got %v", err)
	}
	if entries, _ := os.ReadDir(target); len(entries) != 0 {
		t.Fatalf("target after the refusal: %v", entries)
	}
}

// A work directory left in an existing target by a backup that was killed keeps the target refused.
func TestBackupRefusesATargetHoldingOnlyTheWorkDirectory(t *testing.T) {
	e := newBackupEnv(t)
	target := filepath.Join(t.TempDir(), "mnt")
	if err := os.MkdirAll(filepath.Join(target, ".partial"), 0o750); err != nil {
		t.Fatal(err)
	}
	_, err := Backup(e.ctx, e.dir, target, nil)
	if !errors.Is(err, ErrBackupTargetNotEmpty) || !strings.Contains(err.Error(), "remove it") {
		t.Fatalf("got %v", err)
	}
}

// With several levels missing, the room is measured on the first one that exists, and nothing is
// created when the room is short.
func TestBackupMeasuresOnTheFirstExistingDirectory(t *testing.T) {
	e := newBackupEnv(t)
	asked := measuredDirs(t)
	base := t.TempDir()
	target := filepath.Join(base, "a", "b", "save")
	if _, err := Backup(e.ctx, e.dir, target, nil); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(*asked, []string{base}) {
		t.Fatalf("room measured on %v, want %s", *asked, base)
	}
	e.assertCopy(target)
	freeSpaceOf = func(string) (uint64, bool) { return 1 << 10, true }
	short := filepath.Join(base, "x", "y", "save")
	if _, err := Backup(e.ctx, e.dir, short, nil); !errors.Is(err, ErrBackupNoSpace) {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Stat(filepath.Join(base, "x")); err == nil {
		t.Fatal("directories created for a refused backup")
	}
}

func perm(t *testing.T, path string) os.FileMode {
	t.Helper()
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return st.Mode().Perm()
}

// TestPrivateModes: the data directory, the clusters and the backups are 0700, meta.db and the copies 0600, also
// on directories and files that existed wider.
func TestPrivateModes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no unix modes")
	}
	e := newBackupEnv(t)
	check := func(path string, want os.FileMode) {
		t.Helper()
		if got := perm(t, path); got != want {
			t.Errorf("%s: mode %o, want %o", path, got, want)
		}
	}
	check(e.dir, 0o700)
	check(filepath.Join(e.dir, "clusters", "c1"), 0o700)
	check(filepath.Join(e.dir, "meta.db"), 0o600)

	target := filepath.Join(t.TempDir(), "bk")
	if _, err := Backup(e.ctx, e.dir, target, nil); err != nil {
		t.Fatal(err)
	}
	check(target, 0o700)
	check(filepath.Join(target, "meta.db"), 0o600)
	check(filepath.Join(target, "clusters", "c1"), 0o700)
	check(filepath.Join(target, "clusters", "c1", "marks.db"), 0o600)

	// Pre-existing, wider: reopened, tightened.
	e.st.Close()
	e.h.Close()
	meta := filepath.Join(e.dir, "meta.db")
	for _, p := range []string{e.dir, filepath.Join(e.dir, "clusters", "c1")} {
		if err := os.Chmod(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(meta, 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := Open(e.ctx, e.dir, e.clk)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	h, err := OpenHistory(e.ctx, e.dir, "c1", e.clk, testRetention)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	check(e.dir, 0o700)
	check(filepath.Join(e.dir, "clusters", "c1"), 0o700)
	check(meta, 0o600)
	for _, s := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(meta + s); err == nil {
			check(meta+s, 0o600)
		}
	}
}
