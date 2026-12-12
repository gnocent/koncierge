package main

import (
	"context"
	"os"
	"strings"
	"testing"

	"koncierge/internal/store"
)

// The configuration keeps the text of the file and the version it was made from, for the routes of
// the settings: the file alone, the first import, a later start, a fall back, and the flag that
// leaves the database aside.
func TestBootKeepsTheFileAndTheAppliedVersionForTheSettingsRoutes(t *testing.T) {
	ctx := context.Background()
	only := newBootFixture(t, func(f bootFixture) string {
		return "server:\n  listen: 127.0.0.1:0\n  data_dir: " + f.data + "\nauth:\n  mode: local\n"
	})
	cfg, _, _, err := load(t, only, false)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(only.file)
	if cfg.Settings.File != string(raw) || cfg.Settings.Applied != 0 || cfg.Settings.FromYAML {
		t.Errorf("a file alone: %+v", cfg.Settings)
	}

	f := newBootFixture(t, func(f bootFixture) string { return fullYAML(f, "") })
	raw, _ = os.ReadFile(f.file)
	cfg, _, _, err = load(t, f, false)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Settings.File != string(raw) || cfg.Settings.Applied != 1 {
		t.Errorf("the first import: applied %d", cfg.Settings.Applied)
	}
	// A later version that is valid is the one in force; a flag leaves the database aside.
	st := f.store(t)
	v, err := st.SaveSetting(ctx, store.SettingWrite{YAML: "clusters:\n  - {id: z, sim: small}\n", Actor: "alice", Source: store.SettingUI, BaseVersion: 1})
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	if cfg, _, _, err = load(t, f, false); err != nil || cfg.Settings.Applied != v.ID {
		t.Errorf("a later version: %v %+v", err, cfg.Settings.Applied)
	}
	if cfg, _, _, err = load(t, f, true); err != nil || cfg.Settings.Applied != 0 || !cfg.Settings.FromYAML || !strings.Contains(cfg.Settings.File, "payments") {
		t.Errorf("-settings-from-yaml: %v %+v", err, cfg.Settings.Applied)
	}
}

// A start that falls back runs the version it fell back to, and says so.
func TestBootKeepsTheVersionItFellBackTo(t *testing.T) {
	ctx := context.Background()
	f := newBootFixture(t, func(f bootFixture) string { return fullYAML(f, "") })
	if _, started, _, err := load(t, f, false); err != nil {
		t.Fatal(err)
	} else {
		st := f.store(t)
		started(ctx, st)
		st.Close()
	}
	st := f.store(t)
	bad := "clusters:\n  - {id: b, bootstrap: ['b:9092'], sasl: {mechanism: PLAIN, username: u, password_file: " + f.secrets + "/gone.pw}}\n"
	if _, err := st.SaveSetting(ctx, store.SettingWrite{YAML: bad, Actor: "alice", Source: store.SettingUI, BaseVersion: 1}); err != nil {
		t.Fatal(err)
	}
	st.Close()
	cfg, _, _, err := load(t, f, false)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Settings.Applied != 1 {
		t.Errorf("applied %d, want the confirmed version 1", cfg.Settings.Applied)
	}
}
