package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"koncierge/internal/store"
)

// The version that replaces one that does not read follows the version in force, not the one numbered
// before it (train 2 27-X1, point F). Versions 1 to 3 name a file of a secret that the file of before the
// migration had out of server.secrets_dir; version 4 does not read; the start falls back on 3; a version 5
// is saved over it, its parent being 3. At the next start, the files that 5 inherits from 3 are not new:
// they were compared with version 4, which does not read, and refused.
func TestBootAppliesTheVersionThatReplacedOneThatDoesNotRead(t *testing.T) {
	ctx := context.Background()
	f := newBootFixture(t, func(f bootFixture) string {
		return "server:\n  data_dir: " + f.data + "\n  secrets_dir: " + f.secrets + "\nauth: {mode: local}\n"
	})
	legacy := filepath.Join(f.dir, "legacy.pw") // out of secrets_dir, as a file of before the migration may have
	if err := os.WriteFile(legacy, []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cluster := "clusters:\n  - {id: b, bootstrap: ['b:9092'], sasl: {mechanism: PLAIN, username: u, password_file: " + legacy + "}}\n"
	save := func(yaml, source string, base, parent int64, confirmed bool) store.SettingVersion {
		t.Helper()
		st := f.store(t)
		defer st.Close()
		v, err := st.SaveSetting(ctx, store.SettingWrite{YAML: yaml, Actor: "alice", Source: source, BaseVersion: base, Parent: parent})
		if err != nil {
			t.Fatal(err)
		}
		if confirmed {
			if err := st.ConfirmSetting(ctx, v.ID); err != nil {
				t.Fatal(err)
			}
		}
		return v
	}
	save(cluster, store.SettingMigration, 0, 0, true)
	save(cluster+"teams:\n  - {name: t2, topics: ['^2']}\n", store.SettingUI, 1, 1, true)
	save(cluster+"teams:\n  - {name: t3, topics: ['^3']}\n", store.SettingUI, 2, 2, true)
	save("clusters: [\n  - id: a\n", store.SettingUI, 3, 3, false) // does not read

	cfg, started, _, err := load(t, f, false)
	if err != nil || cfg.Settings.Applied != 3 || cfg.Settings.Fallback == nil || len(cfg.Teams) != 1 || cfg.Teams[0].Name != "t3" {
		t.Fatalf("the fall back on version 3: %v applied %d %+v", err, cfg.Settings.Applied, cfg.Settings.Fallback)
	}
	st := f.store(t)
	started(ctx, st)
	st.Close()

	// What the screen saves over the version in force: a new version, parent 3, over the refused 4.
	v5 := save(cluster+"teams:\n  - {name: t5, topics: ['^5']}\n", store.SettingUI, 4, 3, false)
	if v5.ID != 5 || v5.Parent != 3 {
		t.Fatalf("version 5: %+v", v5)
	}

	cfg, started, logs, err := load(t, f, false)
	if err != nil {
		t.Fatalf("the restart: %v", err)
	}
	if cfg.Settings.Fallback != nil || cfg.Settings.Applied != 5 || len(cfg.Teams) != 1 || cfg.Teams[0].Name != "t5" || started == nil {
		t.Errorf("version 5 is not the one applied: applied %d, fallback %+v, teams %+v\n%s", cfg.Settings.Applied, cfg.Settings.Fallback, cfg.Teams, logs)
	}
	if strings.Contains(logs, "folder of secrets") {
		t.Errorf("a file that version 5 inherits was taken for a new one:\n%s", logs)
	}

	// A parent that does not read gives way to its own parent: 6 follows 5, 7 follows the unreadable 6.
	st = f.store(t)
	started(ctx, st)
	st.Close()
	save("clusters: [\n  - id: z\n", store.SettingUI, 5, 5, false)
	save(cluster+"teams:\n  - {name: t7, topics: ['^7']}\n", store.SettingUI, 6, 6, false)
	cfg, _, _, err = load(t, f, false)
	if err != nil || cfg.Settings.Applied != 7 || cfg.Settings.Fallback != nil {
		t.Errorf("a version whose parent does not read: %v applied %d %+v", err, cfg.Settings.Applied, cfg.Settings.Fallback)
	}
}
