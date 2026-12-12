package store

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"koncierge/internal/clock"
)

// The versions of the settings are in meta.db, next to the
// audit trail, so that a version and its audit line can be written in one transaction.
func TestTheSettingVersionTableIsMigrated(t *testing.T) {
	ctx := context.Background()
	columns := func(st *Store, table string) []string {
		rows, err := st.Meta.Query(`SELECT name FROM pragma_table_info('` + table + `')`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var names []string
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				t.Fatal(err)
			}
			names = append(names, n)
		}
		return names
	}
	want := []string{"id", "ts", "actor", "source", "parent", "yaml", "sha", "comment", "confirmed"}

	// A database of before: an account exists, and the table does not.
	dir := t.TempDir()
	db, err := OpenDB(filepath.Join(dir, "meta.db"), true)
	if err != nil {
		t.Fatal(err)
	}
	step := slices.IndexFunc(metaSchema, func(s string) bool { return strings.Contains(s, "setting_version") })
	if step < 0 {
		t.Fatal("no step creates setting_version")
	}
	if err := Migrate(ctx, db, metaSchema[:step]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO user(name, role, source, created_ms) VALUES ('old', 'operator', 'local', 1)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	st, err := Open(ctx, dir, clock.NewManual(t0))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if got := columns(st, "setting_version"); !slices.Equal(got, want) {
		t.Errorf("setting_version after migration: %v, want %v", got, want)
	}
	if _, err := st.User(ctx, "old"); err != nil {
		t.Errorf("the account of before after the migration: %v", err)
	}

	// A new database has it too.
	fresh, _ := open(t)
	if got := columns(fresh, "setting_version"); !slices.Equal(got, want) {
		t.Errorf("setting_version in a new database: %v, want %v", got, want)
	}
	// Who is a super administrator is said by the configuration alone: nothing of it in the database.
	if slices.Contains(columns(fresh, "user"), "super") {
		t.Errorf("user.super: the super administrators are those of auth.super_admins only")
	}
	// Same database as the audit trail.
	if len(columns(fresh, "audit")) == 0 {
		t.Errorf("audit is not in the database of setting_version")
	}
}
