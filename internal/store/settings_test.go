package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestSettingVersionsAreSavedWithTheirAudit(t *testing.T) {
	ctx := context.Background()
	st, clk := open(t)
	if _, err := st.CurrentSetting(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatalf("current of nothing: %v", err)
	}
	v1, err := st.SaveSetting(ctx, SettingWrite{YAML: "teams:\n  - name: a\n", Actor: "system", Source: SettingMigration, Comment: "first", Sections: []string{"teams"}})
	if err != nil {
		t.Fatal(err)
	}
	clk.Advance(1000)
	v2, err := st.SaveSetting(ctx, SettingWrite{YAML: "teams: []\n", Actor: "alice", Source: SettingUI, BaseVersion: v1.ID})
	if err != nil {
		t.Fatal(err)
	}
	if v1.ID != 1 || v2.ID != 2 || v2.Parent != 1 || v1.Parent != 0 || v1.SHA == v2.SHA || len(v1.SHA) != 64 {
		t.Errorf("versions: %+v %+v", v1, v2)
	}
	cur, err := st.CurrentSetting(ctx)
	if err != nil || cur.ID != 2 || cur.YAML != "teams: []\n" || cur.Actor != "alice" || cur.Confirmed {
		t.Errorf("current: %+v %v", cur, err)
	}
	// A rollback copies an old version into a new one, and says which.
	v3, err := st.SaveSetting(ctx, SettingWrite{YAML: v1.YAML, Actor: "alice", Source: SettingRollback, BaseVersion: v2.ID, Parent: v1.ID})
	if err != nil || v3.ID != 3 || v3.Parent != 1 {
		t.Fatalf("rollback: %+v %v", v3, err)
	}
	got, err := st.Setting(ctx, 1)
	if err != nil || got.YAML != v1.YAML || got.Comment != "first" || got.Bytes != len(v1.YAML) {
		t.Errorf("version 1: %+v %v", got, err)
	}
	if _, err := st.Setting(ctx, 9); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown version: %v", err)
	}
	list, err := st.SettingVersions(ctx, 10, 0)
	if err != nil || len(list) != 3 || list[0].ID != 3 || list[2].ID != 1 || list[0].YAML != "" || list[0].Bytes != len(v1.YAML) {
		t.Errorf("list: %+v %v", list, err)
	}
	if page, _ := st.SettingVersions(ctx, 1, 3); len(page) != 1 || page[0].ID != 2 {
		t.Errorf("page before 3: %+v", page)
	}

	// One audit line per version, with the action of its source, and no text in it.
	entries, err := st.Audits(ctx, 10, 0)
	if err != nil || len(entries) != 3 {
		t.Fatalf("audit: %+v %v", entries, err)
	}
	want := map[string]string{"settings.migrate": "system", "settings.save": "alice", "settings.rollback": "alice"}
	for _, e := range entries {
		if want[e.Action] != e.Actor || e.Target != SettingsAuditTarget {
			t.Errorf("audit entry %+v", e)
		}
		delete(want, e.Action)
		if strings.Contains(string(e.Details), "name: a") || strings.Contains(string(e.Details), "first") {
			t.Errorf("the text or the comment is in the audit: %s", e.Details)
		}
	}
	if len(want) != 0 {
		t.Errorf("missing audit actions: %v", want)
	}
	var d map[string]any
	if err := json.Unmarshal(entries[2].Details, &d); err != nil || d["version"] != float64(1) || d["sha"] != v1.SHA || len(d) != 3 {
		t.Errorf("details of the first line: %s %v", entries[2].Details, err)
	}
}

func TestSettingVersionConflict(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	v1, err := st.SaveSetting(ctx, SettingWrite{YAML: "a: 1\n", Actor: "alice", Source: SettingUI})
	if err != nil {
		t.Fatal(err)
	}
	// Bob worked from the empty state (0), Alice has saved since.
	_, err = st.SaveSetting(ctx, SettingWrite{YAML: "b: 2\n", Actor: "bob", Source: SettingUI, BaseVersion: 0})
	var c *SettingConflict
	if !errors.Is(err, ErrSettingConflict) || !errors.As(err, &c) || c.Current != v1.ID || c.By != "alice" {
		t.Fatalf("conflict: %v", err)
	}
	// An old version is a conflict too, and what failed left nothing.
	if _, err := st.SaveSetting(ctx, SettingWrite{YAML: "c: 3\n", Actor: "bob", Source: SettingUI, BaseVersion: v1.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveSetting(ctx, SettingWrite{YAML: "d: 4\n", Actor: "alice", Source: SettingUI, BaseVersion: v1.ID}); !errors.Is(err, ErrSettingConflict) {
		t.Fatalf("stale base: %v", err)
	}
	if list, _ := st.SettingVersions(ctx, 10, 0); len(list) != 2 {
		t.Errorf("versions after two conflicts: %d, want 2", len(list))
	}
	if n := auditCount(t, st); n != 2 {
		t.Errorf("audit lines after two conflicts: %d, want 2", n)
	}
	// A conflict is not a failure of another kind.
	if _, err := st.SaveSetting(ctx, SettingWrite{YAML: "x\n", Actor: "bob", Source: "nope", BaseVersion: 2}); err == nil || errors.Is(err, ErrSettingConflict) {
		t.Errorf("unknown source: %v", err)
	}
}

func auditCount(t *testing.T, st *Store) int {
	t.Helper()
	var n int
	if err := st.Meta.QueryRow(`SELECT count(*) FROM audit`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// A write whose audit line fails leaves no version, and the other way round: they share one
// transaction.
func TestSettingVersionAndAuditShareATransaction(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	if _, err := st.Meta.Exec(`CREATE TRIGGER audit_refused BEFORE INSERT ON audit BEGIN SELECT RAISE(ABORT, 'audit refused'); END`); err != nil {
		t.Fatal(err)
	}
	_, err := st.SaveSetting(ctx, SettingWrite{YAML: "a: 1\n", Actor: "alice", Source: SettingUI})
	if err == nil || !strings.Contains(err.Error(), "audit refused") {
		t.Fatalf("save with a failing audit: %v", err)
	}
	if _, err := st.CurrentSetting(ctx); !errors.Is(err, ErrNotFound) {
		t.Errorf("a version was left without its audit: %v", err)
	}
	if _, err := st.Meta.Exec(`DROP TRIGGER audit_refused`); err != nil {
		t.Fatal(err)
	}
	// And a version that cannot be written (here: an id taken) leaves no audit line.
	if _, err := st.Meta.Exec(`CREATE TRIGGER version_refused BEFORE INSERT ON setting_version BEGIN SELECT RAISE(ABORT, 'version refused'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveSetting(ctx, SettingWrite{YAML: "a: 1\n", Actor: "alice", Source: SettingUI}); err == nil {
		t.Fatal("save with a failing insert succeeded")
	}
	if n := auditCount(t, st); n != 0 {
		t.Errorf("%d audit lines left by a version that failed", n)
	}
	// The failures did not poison the next save.
	st.Meta.Exec(`DROP TRIGGER version_refused`)
	if v, err := st.SaveSetting(ctx, SettingWrite{YAML: "a: 1\n", Actor: "alice", Source: SettingUI}); err != nil || v.ID != 1 {
		t.Errorf("save after failures: %+v %v", v, err)
	}
}

func TestSettingVersionIsChecked(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	for name, w := range map[string]SettingWrite{
		"no actor":           {YAML: "a: 1\n", Source: SettingUI},
		"control in comment": {YAML: "a: 1\n", Actor: "a", Source: SettingUI, Comment: "x\x1b[31m"},
		"long comment":       {YAML: "a: 1\n", Actor: "a", Source: SettingUI, Comment: strings.Repeat("é", MaxSettingComment+1)},
		"nul":                {YAML: "a: 1\x00", Actor: "a", Source: SettingUI},
		"unknown parent":     {YAML: "a: 1\n", Actor: "a", Source: SettingRollback, Parent: 7},
	} {
		if _, err := st.SaveSetting(ctx, w); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if n := auditCount(t, st); n != 0 {
		t.Errorf("%d audit lines left by refused versions", n)
	}
}

func TestSettingConfirmation(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	if _, err := st.LastConfirmedSetting(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatalf("confirmed of nothing: %v", err)
	}
	if err := st.ConfirmSetting(ctx, 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("confirm an unknown version: %v", err)
	}
	var base int64
	for i := 0; i < 3; i++ {
		v, err := st.SaveSetting(ctx, SettingWrite{YAML: "a: 1\n", Actor: "a", Source: SettingUI, BaseVersion: base})
		if err != nil {
			t.Fatal(err)
		}
		base = v.ID
	}
	if err := st.ConfirmSetting(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if v, err := st.LastConfirmedSetting(ctx); err != nil || v.ID != 2 || !v.Confirmed {
		t.Errorf("last confirmed: %+v %v", v, err)
	}
	if cur, _ := st.CurrentSetting(ctx); cur.ID != 3 || cur.Confirmed {
		t.Errorf("current: %+v", cur)
	}
}

// What a start falls back to: the confirmed versions older than the one that does not hold, newest first, with their text.
func TestConfirmedSettingsBefore(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	var base int64
	for i := 1; i <= 4; i++ {
		v, err := st.SaveSetting(ctx, SettingWrite{YAML: fmt.Sprintf("a: %d\n", i), Actor: "a", Source: SettingUI, BaseVersion: base})
		if err != nil {
			t.Fatal(err)
		}
		base = v.ID
		if i != 3 { // 3 was never accepted by a start
			if err := st.ConfirmSetting(ctx, v.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	ids := func(before int64) string {
		list, err := st.ConfirmedSettingsBefore(ctx, before)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, v := range list {
			out = append(out, fmt.Sprintf("%d=%s", v.ID, strings.TrimSpace(v.YAML)))
		}
		return strings.Join(out, ",")
	}
	if got := ids(0); got != "4=a: 4,2=a: 2,1=a: 1" {
		t.Errorf("all: %s", got)
	}
	if got := ids(4); got != "2=a: 2,1=a: 1" {
		t.Errorf("before 4: %s", got)
	}
	if got := ids(1); got != "" {
		t.Errorf("before 1: %s", got)
	}
}
