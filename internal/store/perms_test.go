package store

import (
	"os"
	"path/filepath"
	"testing"
)

// Tightening only takes bits away: a directory in 0000 or a file in 0400 keeps its mode, a 0755 one loses the
// bits of the group and of the others.
func TestTightenNeverAddsAPermission(t *testing.T) {
	dir := t.TempDir()
	closed := filepath.Join(dir, "closed")
	if err := os.Mkdir(closed, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(closed, 0o700) })
	wide := filepath.Join(dir, "wide")
	if err := os.Mkdir(wide, 0o755); err != nil {
		t.Fatal(err)
	}
	only := filepath.Join(dir, "only.db")
	if err := os.WriteFile(only, nil, 0o400); err != nil {
		t.Fatal(err)
	}
	tighten(closed, 0o700)
	tighten(wide, 0o700)
	tighten(only, 0o600)
	for path, want := range map[string]os.FileMode{closed: 0, wide: 0o700, only: 0o400} {
		st, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := st.Mode().Perm(); got != want {
			t.Errorf("%s: mode %v, want %v", filepath.Base(path), got, want)
		}
	}
}
