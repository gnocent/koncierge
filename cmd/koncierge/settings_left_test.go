package main

import (
	"context"
	"strings"
	"testing"

	"koncierge/internal/store"
)

// A section that the file kept for a secret, and that the administrator then cleaned (the password moved
// to a file under secrets_dir), is neither kept any more nor in the database: it used to vanish at the next
// start, with an advice that the section was ignored in favour of the database's, which had none (train 2
// 27-X1, point D). A normal start imports it: a new version, source migration, actor system, audited, said
// in the journal.
func TestBootImportsASectionThatTheFileKeptAndNoSecretKeepsAnyMore(t *testing.T) {
	ctx := context.Background()
	f := newBootFixture(t, func(f bootFixture) string {
		return "server:\n  data_dir: " + f.data + "\n  secrets_dir: " + f.secrets + "\nauth: {mode: local}\n" +
			"teams:\n  - {name: payments, topics: ['^p']}\n" +
			"clusters:\n  - {id: a, sim: small}\n  # password: old-hunter2\n"
	})
	cfg, started, _, err := load(t, f, false)
	if err != nil || len(cfg.Clusters) != 1 || len(cfg.Teams) != 1 {
		t.Fatalf("the first start: %v %+v", err, cfg)
	}
	st := f.store(t)
	started(ctx, st)
	if v, _ := st.CurrentSetting(ctx); v.ID != 1 || strings.Contains(v.YAML, "clusters") {
		t.Fatalf("version 1: %+v", v)
	}
	st.Close()

	// The administrator removes the password from the comment.
	f.write(t, "server:\n  data_dir: "+f.data+"\n  secrets_dir: "+f.secrets+"\nauth: {mode: local}\n"+
		"teams:\n  - {name: payments-old-in-the-file, topics: ['^p']}\n"+
		"clusters:\n  - {id: a, sim: small}\n")
	cfg, started, logs, err := load(t, f, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Clusters) != 1 || cfg.Clusters[0].ID != "a" {
		t.Errorf("the clusters of the file vanished: %+v", cfg.Clusters)
	}
	// A section that both have stays the database's.
	if len(cfg.Teams) != 1 || cfg.Teams[0].Name != "payments" {
		t.Errorf("the teams of the file took the place of the database's: %+v", cfg.Teams)
	}
	if cfg.Settings.Applied != 2 || started == nil {
		t.Errorf("applied %d", cfg.Settings.Applied)
	}
	for _, in := range []string{"imported into the database", "clusters", "version=2"} {
		if !strings.Contains(logs, in) {
			t.Errorf("%q is not in the logs:\n%s", in, logs)
		}
	}
	st = f.store(t)
	started(ctx, st)
	v, _ := st.CurrentSetting(ctx)
	if v.ID != 2 || v.Source != store.SettingMigration || v.Actor != store.SettingsSystem || v.Parent != 1 || !v.Confirmed ||
		!strings.Contains(v.YAML, "clusters") || !strings.Contains(v.YAML, "{name: payments, ") {
		t.Errorf("version 2: %+v", v)
	}
	audits, _ := st.Audits(ctx, 5, 0)
	if len(audits) == 0 || audits[0].Action != "settings.migrate" || audits[0].Actor != store.SettingsSystem || !strings.Contains(string(audits[0].Details), `"clusters"`) {
		t.Errorf("audit: %+v", audits)
	}
	st.Close()

	// Once is enough: the next start finds the section in the database, and writes nothing.
	if _, _, _, err := load(t, f, false); err != nil {
		t.Fatal(err)
	}
	if list, _ := f.store(t).SettingVersions(ctx, 10, 0); len(list) != 2 {
		t.Errorf("versions after a third start: %d", len(list))
	}
}

// A section that the administrator removed from the database on purpose is not brought back from a file that
// still has it: a version of the database held it once, so it is the database's.
func TestBootDoesNotBringBackASectionThatTheDatabaseDropped(t *testing.T) {
	ctx := context.Background()
	f := newBootFixture(t, func(f bootFixture) string {
		return "server:\n  data_dir: " + f.data + "\n  secrets_dir: " + f.secrets + "\nauth: {mode: local}\n" +
			"teams:\n  - {name: payments, topics: ['^p']}\nclusters:\n  - {id: a, sim: small}\n"
	})
	f.saved(t,
		savedVersion{"teams:\n  - {name: payments, topics: ['^p']}\nclusters:\n  - {id: a, sim: small}\n", true},
		savedVersion{"teams:\n  - {name: payments, topics: ['^p']}\n", true}) // clusters dropped on purpose
	cfg, _, _, err := load(t, f, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Clusters) != 0 || cfg.Settings.Applied != 2 {
		t.Errorf("a dropped section came back: %+v, applied %d", cfg.Clusters, cfg.Settings.Applied)
	}
	if list, _ := f.store(t).SettingVersions(ctx, 10, 0); len(list) != 2 {
		t.Errorf("a version was written: %d", len(list))
	}
}
