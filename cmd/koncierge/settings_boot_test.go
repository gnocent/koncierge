package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koncierge/internal/clock"
	"koncierge/internal/config"
	"koncierge/internal/store"
)

// bootFixture is a folder with a data directory, a folder of secrets and a configuration file
// as it was written before the settings were in the database.
type bootFixture struct {
	dir, data, secrets, file string
}

const bootSecret = "s3cret-of-the-test-account"

func newBootFixture(t *testing.T, body func(f bootFixture) string) bootFixture {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := bootFixture{dir: dir, data: filepath.Join(dir, "data"), secrets: filepath.Join(dir, "secrets"), file: filepath.Join(dir, "koncierge.yaml")}
	if err := os.Mkdir(f.secrets, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.secrets, "b.pw"), []byte(bootSecret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.write(t, body(f))
	return f
}

func (f bootFixture) write(t *testing.T, body string) {
	t.Helper()
	if err := os.WriteFile(f.file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (f bootFixture) store(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), f.data, clock.Real{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

// fullYAML is a configuration file of before: the bootstrap, then the sections, with a file of a
// secret at a path that is not under secrets_dir (as a file of before may have).
func fullYAML(f bootFixture, extra string) string {
	return "# the file\nserver:\n  listen: 127.0.0.1:0\n  data_dir: " + f.data + "\n  secrets_dir: " + f.secrets + "\nauth:\n  mode: local\n\n" +
		"teams:\n  - {name: payments, topics: ['^payments\\.']}   # kept as written\n" +
		"clusters:\n  - {id: a, sim: small}\n" +
		"  - {id: b, bootstrap: ['b:9092'], sasl: {mechanism: PLAIN, username: u, password_file: " + filepath.Join(f.secrets, "b.pw") + "}}\n" + extra
}

func bootLog() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	return slog.New(slog.NewTextHandler(&buf, nil)), &buf
}

func load(t *testing.T, f bootFixture, fromYAML bool) (*config.Config, func(context.Context, *store.Store), string, error) {
	t.Helper()
	return loadWith(t, f, fromYAML, "")
}

// loadWith is load with KONCIERGE_BOOTSTRAP_PASSWORD in the environment of the start.
func loadWith(t *testing.T, f bootFixture, fromYAML bool, bootstrapPassword string) (*config.Config, func(context.Context, *store.Store), string, error) {
	t.Helper()
	log, buf := bootLog()
	cfg, started, err := loadServeConfig(context.Background(), f.file, fromYAML, bootstrapPassword, log)
	return cfg, started, buf.String(), err
}

// databaseHolds says whether the bytes of the files of the database, the journals included, hold
// the text.
func databaseHolds(t *testing.T, data, text string) bool {
	t.Helper()
	found := false
	filepath.WalkDir(data, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if b, err := os.ReadFile(p); err == nil && bytes.Contains(b, []byte(text)) {
				found = true
			}
		}
		return nil
	})
	return found
}

// A configuration file of before is imported once, as written, and is then ignored.
func TestBootImportsAFullYAMLOnceThenIgnoresIt(t *testing.T) {
	ctx := context.Background()
	f := newBootFixture(t, func(f bootFixture) string { return fullYAML(f, "") })
	want, err := config.Load(f.file)
	if err != nil {
		t.Fatal(err)
	}

	cfg, started, logs, err := load(t, f, false)
	if err != nil {
		t.Fatal(err)
	}
	// Transparent: the same configuration as the file alone gave.
	if len(cfg.Clusters) != 2 || len(cfg.Teams) != 1 || cfg.Clusters[1].SASL.Password != bootSecret || cfg.Server.Listen != want.Server.Listen {
		t.Errorf("configuration: %+v", cfg.Clusters)
	}
	st := f.store(t)
	v, err := st.CurrentSetting(ctx)
	if err != nil || v.ID != 1 || v.Source != store.SettingMigration || v.Actor != "system" || v.Confirmed {
		t.Fatalf("version after the first start: %+v %v", v, err)
	}
	// As written: comments and all, and nothing of the file's keys.
	for _, in := range []string{"{name: payments, topics: ['^payments\\.']}   # kept as written", "id: b"} {
		if !strings.Contains(v.YAML, in) {
			t.Errorf("%q is not in the imported text:\n%s", in, v.YAML)
		}
	}
	for _, out := range []string{"listen", "secrets_dir", "auth", "# the file"} {
		if strings.Contains(v.YAML, out) {
			t.Errorf("%q, a key of the file, is in the imported text", out)
		}
	}
	if audits, _ := st.Audits(ctx, 10, 0); len(audits) != 1 || audits[0].Action != "settings.migrate" || audits[0].Actor != "system" {
		t.Errorf("audit: %+v", audits)
	}
	if !strings.Contains(logs, "imported into the database") {
		t.Errorf("no log of the import: %s", logs)
	}
	// Confirmed once the server has started.
	started(ctx, st)
	if v, _ := st.CurrentSetting(ctx); !v.Confirmed {
		t.Error("version not confirmed after the start")
	}
	if !databaseHolds(t, f.data, "payments") {
		t.Error("the search of the database does not find what it holds")
	}
	if databaseHolds(t, f.data, bootSecret) {
		t.Error("the secret read from its file is in the database")
	}

	// The second start reads the database: what the file says of the sections that the database holds is
	// ignored, loudly. (Changed on purpose, train 2 27-X1: a section that the file has, that no version of the
	// database ever held and that holds no secret, here alerts, is no longer ignored but imported, once.)
	f.write(t, fullYAML(f, "")+"alerts:\n  mail: {addr: 'smtp:25', from: k@x, to: [ops@x]}\n")
	st.Close()
	cfg, _, logs, err = load(t, f, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Clusters) != 2 || cfg.Alerts.Mail.Addr != "smtp:25" {
		t.Errorf("the alerts of the file were not imported: %+v", cfg.Alerts.Mail)
	}
	for _, s := range []string{"teams", "clusters"} {
		if !strings.Contains(logs, "section="+s) || !strings.Contains(logs, "ignored") {
			t.Errorf("no warning for the section %s: %s", s, logs)
		}
	}
	if v, _ := f.store(t).CurrentSetting(ctx); v.ID != 2 || v.Source != store.SettingMigration || !strings.Contains(v.YAML, "smtp:25") {
		t.Errorf("the import of the alerts: %+v", v)
	}
	// A third start finds them in the database: nothing more is written.
	if _, _, _, err := load(t, f, false); err != nil {
		t.Fatal(err)
	}
	if v, _ := f.store(t).CurrentSetting(ctx); v.ID != 2 {
		t.Errorf("a third start wrote a version: %d", v.ID)
	}
}

// A file without a section leaves the database alone: configuration empty as before.
func TestBootWithABootstrapOnlyFileWritesNothing(t *testing.T) {
	f := newBootFixture(t, func(f bootFixture) string {
		return "server:\n  listen: 127.0.0.1:0\n  data_dir: " + f.data + "\nauth:\n  mode: local\n"
	})
	cfg, started, logs, err := load(t, f, false)
	if err != nil || started != nil {
		t.Fatalf("%v %v", err, started != nil)
	}
	if len(cfg.Clusters) != 0 || strings.Contains(logs, "ignored") {
		t.Errorf("configuration %+v, logs %s", cfg.Clusters, logs)
	}
	if _, err := os.Stat(f.data); err == nil {
		t.Error("the data directory was created by a start that had nothing to import")
	}
	// With a database that has versions, the same file gives what the database holds.
	st := f.store(t)
	if _, err := st.SaveSetting(context.Background(), store.SettingWrite{YAML: "clusters:\n  - {id: z, sim: small}\n", Actor: "alice", Source: store.SettingUI}); err != nil {
		t.Fatal(err)
	}
	st.Close()
	cfg, started, _, err = load(t, f, false)
	if err != nil || started == nil || len(cfg.Clusters) != 1 || cfg.Clusters[0].ID != "z" {
		t.Errorf("a version of the database: %v %+v", err, cfg)
	}
}

// A file that fails stops before anything is written.
func TestBootInvalidFileStopsBeforeTheDataDirectoryIsTouched(t *testing.T) {
	f := newBootFixture(t, func(f bootFixture) string {
		return "server:\n  data_dir: " + f.data + "\nauth: {mode: local}\nclusters:\n  - {id: Not Valid, sim: small}\n"
	})
	if _, _, _, err := load(t, f, false); err == nil || !strings.Contains(err.Error(), "invalid configuration") || !strings.Contains(err.Error(), "clusters[0]") {
		t.Errorf("error: %v", err)
	}
	if _, err := os.Stat(f.data); err == nil {
		t.Error("data directory created")
	}
}

// A section that writes a secret inline is not imported: the others are, and no secret is in the
// database.
func TestBootKeepsASectionWithAnInlineSecretInTheFile(t *testing.T) {
	ctx := context.Background()
	f := newBootFixture(t, func(f bootFixture) string {
		return "server:\n  data_dir: " + f.data + "\nauth: {mode: local}\n" +
			"alerts:\n  mail: {addr: 'smtp:25', from: k@x, to: [ops@x], username: u, password: inline-hunter2}\n" +
			"clusters:\n  - {id: a, sim: small}\n"
	})
	cfg, _, logs, err := load(t, f, false)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Alerts.Mail.Password != "inline-hunter2" || len(cfg.Clusters) != 1 {
		t.Errorf("configuration: %+v", cfg.Alerts.Mail)
	}
	if !strings.Contains(logs, "writes a secret inline") || !strings.Contains(logs, "alerts.mail.password") || strings.Contains(logs, "inline-hunter2") {
		t.Errorf("logs: %s", logs)
	}
	st := f.store(t)
	v, err := st.CurrentSetting(ctx)
	if err != nil || strings.Contains(v.YAML, "alerts") || !strings.Contains(v.YAML, "clusters") {
		t.Errorf("version: %+v %v", v, err)
	}
	if databaseHolds(t, f.data, "inline-hunter2") {
		t.Error("the inline secret is in the database")
	}
	// At the next start the section is still the file's, and said to be.
	st.Close()
	cfg, _, logs, err = load(t, f, false)
	if err != nil || cfg.Alerts.Mail.Password != "inline-hunter2" || !strings.Contains(logs, "kept in the configuration file") {
		t.Errorf("second start: %v %s", err, logs)
	}
	// Nothing to import, and a secret inline: the file is the configuration and no version is made.
	only := newBootFixture(t, func(f bootFixture) string {
		return "server:\n  data_dir: " + f.data + "\nauth: {mode: local}\nalerts:\n  mail: {addr: 'smtp:25', from: k@x, to: [ops@x], username: u, password: x}\n"
	})
	if cfg, started, _, err := load(t, only, false); err != nil || started != nil || cfg.Alerts.Mail.Password != "x" {
		t.Errorf("held back only: %v %v", err, started != nil)
	}
	if _, err := os.Stat(only.data); err == nil {
		t.Error("data directory created for nothing")
	}
}

// A version that does not give a valid configuration is not applied: the latest confirmed one is,
// with a loud warning and a line of audit, and a start never loops on it.
func TestBootFallsBackToTheLatestConfirmedVersion(t *testing.T) {
	ctx := context.Background()
	f := newBootFixture(t, func(f bootFixture) string { return fullYAML(f, "") })
	if _, started, _, err := load(t, f, false); err != nil {
		t.Fatal(err)
	} else {
		st := f.store(t)
		started(ctx, st)
		st.Close()
	}
	// Alice saves a version that names a file of a secret, which is then removed.
	gone := filepath.Join(f.secrets, "gone.pw")
	if err := os.WriteFile(gone, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	st := f.store(t)
	v1, _ := st.CurrentSetting(ctx)
	v2 := "clusters:\n  - {id: b, bootstrap: ['b:9092'], sasl: {mechanism: PLAIN, username: u, password_file: " + gone + "}}\nteams: []\n"
	if _, err := st.SaveSetting(ctx, store.SettingWrite{YAML: v2, Actor: "alice", Source: store.SettingUI, BaseVersion: v1.ID}); err != nil {
		t.Fatal(err)
	}
	st.Close()
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}

	cfg, started, logs, err := load(t, f, false)
	if err != nil {
		t.Fatalf("no fall back: %v", err)
	}
	if len(cfg.Clusters) != 2 || len(cfg.Teams) != 1 {
		t.Errorf("the configuration of version 1 was expected: %d clusters, %d teams", len(cfg.Clusters), len(cfg.Teams))
	}
	for _, in := range []string{"SETTINGS FALL BACK", "invalid_version=2", "applied_version=1", "sections_not_applied", "clusters", "teams", "gone.pw"} {
		if !strings.Contains(logs, in) {
			t.Errorf("%q is not in the logs:\n%s", in, logs)
		}
	}
	st = f.store(t)
	audits, _ := st.Audits(ctx, 5, 0)
	if len(audits) == 0 || audits[0].Action != "settings.fallback" || strings.Contains(string(audits[0].Details), "gone.pw") {
		t.Errorf("audit: %+v", audits)
	}
	// Version 2 stays the current one (and unconfirmed), version 1 stays confirmed: a start after
	// the start does the same, and nothing loops.
	started(ctx, st)
	cur, _ := st.CurrentSetting(ctx)
	conf, _ := st.LastConfirmedSetting(ctx)
	if cur.ID != 2 || cur.Confirmed || conf.ID != 1 {
		t.Errorf("current %+v, confirmed %+v", cur, conf)
	}
	st.Close()
	if _, _, _, err := load(t, f, false); err != nil {
		t.Errorf("second start after the fall back: %v", err)
	}

	// Without a confirmed version there is nothing to fall back to: in local mode, where the
	// accounts are not in the settings, the server starts without the sections of the database
	// (see TestBootStartsDegradedWhenNoVersionHolds), instead of refusing to start.
	g := newBootFixture(t, func(f bootFixture) string {
		return "server:\n  data_dir: " + f.data + "\nauth: {mode: local}\n"
	})
	st = g.store(t)
	st.SaveSetting(ctx, store.SettingWrite{YAML: "clusters:\n  - {id: a, simm: small}\n", Actor: "alice", Source: store.SettingUI})
	st.Close()
	if cfg, started, _, err := load(t, g, false); err != nil || started != nil || cfg.Settings.Fallback == nil || !cfg.Settings.Fallback.Degraded {
		t.Errorf("no confirmed version, local mode: %v %v", err, cfg)
	}
}

// saved writes versions of the settings, in order, and confirms those that a start would have.
func (f bootFixture) saved(t *testing.T, versions ...savedVersion) {
	t.Helper()
	ctx := context.Background()
	st := f.store(t)
	defer st.Close()
	var base int64
	for _, v := range versions {
		saved, err := st.SaveSetting(ctx, store.SettingWrite{YAML: v.yaml, Actor: "alice", Source: store.SettingUI, BaseVersion: base})
		if err != nil {
			t.Fatal(err)
		}
		if v.confirmed {
			if err := st.ConfirmSetting(ctx, saved.ID); err != nil {
				t.Fatal(err)
			}
		}
		base = saved.ID
	}
}

type savedVersion struct {
	yaml      string
	confirmed bool
}

// goneCluster is a cluster whose file of a secret is not there.
func (f bootFixture) goneCluster(file string) string {
	return "clusters:\n  - {id: b, bootstrap: ['b:9092'], sasl: {mechanism: PLAIN, username: u, password_file: " + filepath.Join(f.secrets, file) + "}}\n"
}

// The version in force that is itself the latest confirmed one stops holding (a file of a secret
// that is gone, a validation that a new release hardened): the start goes back through the
// confirmed versions, from the newest, to the first that holds, and says which it refused and why.
func TestBootFallsBackThroughTheConfirmedVersionsUntilOneHolds(t *testing.T) {
	ctx := context.Background()
	f := newBootFixture(t, func(f bootFixture) string {
		return "server:\n  data_dir: " + f.data + "\n  secrets_dir: " + f.secrets + "\nauth: {mode: local}\n"
	})
	f.saved(t,
		savedVersion{"clusters:\n  - {id: a, sim: small}\n", true},
		savedVersion{f.goneCluster("gone2.pw"), true},
		savedVersion{f.goneCluster("gone3.pw") + "teams: []\n", true}) // the current one, confirmed

	cfg, started, logs, err := load(t, f, false)
	if err != nil {
		t.Fatalf("no fall back: %v", err)
	}
	if len(cfg.Clusters) != 1 || cfg.Clusters[0].ID != "a" {
		t.Errorf("the configuration of version 1 was expected: %+v", cfg.Clusters)
	}
	fb := cfg.Settings.Fallback
	if fb == nil || fb.Degraded || fb.Applied != 1 || cfg.Settings.Applied != 1 || len(fb.Refused) != 2 || fb.Refused[0].Version != 3 || fb.Refused[1].Version != 2 {
		t.Fatalf("the state of the fall back: %+v", fb)
	}
	if !strings.Contains(fb.Refused[0].Reason, "gone3.pw") || !strings.Contains(fb.Refused[1].Reason, "gone2.pw") || fb.Refused[0].Actor != "alice" || fb.Refused[0].Ts == 0 {
		t.Errorf("the reasons: %+v", fb.Refused)
	}
	for _, in := range []string{"SETTINGS FALL BACK", "invalid_version=3", "applied_version=1", "refused_versions=3,2", "gone3.pw", "gone2.pw"} {
		if !strings.Contains(logs, in) {
			t.Errorf("%q is not in the logs:\n%s", in, logs)
		}
	}
	st := f.store(t)
	audits, _ := st.Audits(ctx, 5, 0)
	if len(audits) == 0 || audits[0].Action != "settings.fallback" || !strings.Contains(string(audits[0].Details), `"refused":[3,2]`) || strings.Contains(string(audits[0].Details), "gone") {
		t.Errorf("audit: %+v", audits)
	}
	started(ctx, st)
	if cur, _ := st.CurrentSetting(ctx); cur.ID != 3 {
		t.Errorf("the current version is %d", cur.ID)
	}
	st.Close()
	// A start with no state of fall back is a start that applied the current version.
	g := newBootFixture(t, func(f bootFixture) string { return fullYAML(f, "") })
	if cfg, _, _, err := load(t, g, false); err != nil || cfg.Settings.Fallback != nil {
		t.Errorf("an ordinary start: %v %+v", err, cfg.Settings.Fallback)
	}
}

// No version holds: in local mode the accounts are in the database of users, not in the settings, so
// the server starts, on the file alone (its bootstrap, and nothing of its other sections: they are the text
// of before the migration, and a section that the database owns is never taken from it), without the
// sections of the database, and says it loudly, with a state that the screen reads. Nothing is
// confirmed, nothing is changed in the versions. (Changed on purpose, train 2 27-X1: the teams of the
// file used to come back here.)
func TestBootStartsDegradedWhenNoVersionHolds(t *testing.T) {
	ctx := context.Background()
	f := newBootFixture(t, func(f bootFixture) string {
		return "server:\n  data_dir: " + f.data + "\n  secrets_dir: " + f.secrets + "\nauth: {mode: local}\nteams:\n  - {name: from-the-file, topics: ['^f']}\n"
	})
	f.saved(t,
		savedVersion{f.goneCluster("gone1.pw"), true},
		savedVersion{f.goneCluster("gone2.pw"), false})

	cfg, started, logs, err := load(t, f, false)
	if err != nil {
		t.Fatalf("the start was refused: %v", err)
	}
	if started != nil {
		t.Error("a degraded start confirms nothing")
	}
	fb := cfg.Settings.Fallback
	if fb == nil || !fb.Degraded || fb.RescueOnly || fb.Applied != 0 || cfg.Settings.Applied != 0 || len(fb.Refused) != 2 || fb.Refused[0].Version != 2 || fb.Refused[1].Version != 1 {
		t.Fatalf("the state: %+v", fb)
	}
	if len(cfg.Clusters) != 0 || len(cfg.Teams) != 0 {
		t.Errorf("the sections of the database or of the file were in force: %d clusters, %+v", len(cfg.Clusters), cfg.Teams)
	}
	for _, in := range []string{"level=ERROR", "SETTINGS NOT APPLIED", "no version", "gone1.pw", "gone2.pw"} {
		if !strings.Contains(logs, in) {
			t.Errorf("%q is not in the logs:\n%s", in, logs)
		}
	}
	st := f.store(t)
	audits, _ := st.Audits(ctx, 5, 0)
	if len(audits) == 0 || audits[0].Action != "settings.fallback" || !strings.Contains(string(audits[0].Details), `"degraded":true`) || strings.Contains(string(audits[0].Details), "gone") {
		t.Errorf("audit: %+v", audits)
	}
	if list, _ := st.SettingVersions(ctx, 10, 0); len(list) != 2 || list[0].Confirmed {
		t.Errorf("the versions were touched: %+v", list)
	}
}

// 27-R3: what the import writes in the repair mode (a version of source import, saved over the version that
// no longer holds) is the version that the next normal start applies, and confirms.
func TestBootAppliesTheVersionThatAnImportWroteInTheRepairMode(t *testing.T) {
	ctx := context.Background()
	f := newBootFixture(t, func(f bootFixture) string {
		return "server:\n  data_dir: " + f.data + "\n  secrets_dir: " + f.secrets + "\nauth: {mode: local}\n"
	})
	f.saved(t, savedVersion{f.goneCluster("gone1.pw"), true})
	cfg, started, _, err := load(t, f, false)
	if err != nil || started != nil || cfg.Settings.Fallback == nil || !cfg.Settings.Fallback.Degraded {
		t.Fatalf("the first start is not degraded: %v %+v", err, cfg)
	}
	// The import of a text that holds, over the version that does not.
	st := f.store(t)
	imported, err := st.SaveSetting(ctx, store.SettingWrite{YAML: "teams:\n  - {name: repaired, topics: ['^r']}\n", Actor: "alice",
		Source: store.SettingImport, BaseVersion: 1, Sections: []string{"teams"}})
	st.Close()
	if err != nil {
		t.Fatal(err)
	}
	cfg, started, _, err = load(t, f, false)
	if err != nil {
		t.Fatalf("the next start: %v", err)
	}
	if cfg.Settings.Fallback != nil || cfg.Settings.Applied != imported.ID || len(cfg.Teams) != 1 || cfg.Teams[0].Name != "repaired" || started == nil {
		t.Errorf("the imported version is not the one that is applied: applied %d, fallback %+v, teams %+v", cfg.Settings.Applied, cfg.Settings.Fallback, cfg.Teams)
	}
}

// directoryFile is a configuration file in directory mode: the bootstrap, and the directory of the
// file when carries is true.
func directoryFile(f bootFixture, carries bool) string {
	out := "server:\n  listen: 127.0.0.1:0\n  data_dir: " + f.data + "\n  secrets_dir: " + f.secrets + "\nauth:\n  mode: ldap\n  super_admins: [alice, admin]\n"
	if carries {
		out += "  ldap:\n    url: ldaps://directory.example:636\n    bind_dn: \"cn=svc,dc=example\"\n    bind_password_file: " + filepath.Join(f.secrets, "b.pw") +
			"\n    user_base_dn: \"ou=people,dc=example\"\n    operator_groups: [\"cn=ops,dc=example\"]\n"
	}
	return out
}

// goneDirectory is a version of the directory whose service account has a file of a secret that is gone.
func (f bootFixture) goneDirectory() string {
	return "auth:\n  ldap:\n    url: ldaps://directory.example:636\n    bind_dn: \"cn=svc,dc=example\"\n    bind_password_file: " + filepath.Join(f.secrets, "gone.pw") +
		"\n    user_base_dn: \"ou=people,dc=example\"\n    operator_groups: [\"cn=ops,dc=example\"]\n"
}

// No version holds, in directory mode, and the file gives no directory: nobody could sign in. The
// start is refused with what to do, unless the rescue account is open (the variable of the
// bootstrap, a valid password, and no person of the directory called admin).
func TestBootInDirectoryModeNeedsAWayInToStartDegraded(t *testing.T) {
	const rescue = "a-long-enough-pw"
	f := newBootFixture(t, func(f bootFixture) string { return directoryFile(f, false) })
	f.saved(t, savedVersion{f.goneDirectory(), true})

	_, _, _, err := load(t, f, false)
	if err == nil {
		t.Fatal("the start was not refused: nobody could sign in")
	}
	for _, in := range []string{"KONCIERGE_BOOTSTRAP_PASSWORD", "rescue account", "auth.ldap", "version 1", "gone.pw"} {
		if !strings.Contains(err.Error(), in) {
			t.Errorf("%q is not in the message: %v", in, err)
		}
	}
	if st := f.store(t); true {
		if audits, _ := st.Audits(context.Background(), 5, 0); len(audits) != 1 { // the one of the save only
			t.Errorf("a refused start wrote an audit line: %+v", audits)
		}
	}

	// The rescue account open: the server starts, with the directory that nobody can use said so.
	cfg, started, logs, err := loadWith(t, f, false, rescue)
	if err != nil || started != nil {
		t.Fatalf("with the rescue account: %v", err)
	}
	if fb := cfg.Settings.Fallback; fb == nil || !fb.Degraded || !fb.RescueOnly || cfg.Auth.Mode != "ldap" {
		t.Errorf("the state: %+v, mode %s", fb, cfg.Auth.Mode)
	}
	if !strings.Contains(logs, "rescue account") {
		t.Errorf("the logs do not say that only the rescue account signs in:\n%s", logs)
	}
	// A password that is not one is refused, as the rescue account itself refuses it.
	if _, _, _, err := loadWith(t, f, false, "short"); err == nil || !strings.Contains(err.Error(), "KONCIERGE_BOOTSTRAP_PASSWORD") {
		t.Errorf("a password too short: %v", err)
	}
	// A person of the directory called admin keeps the rescue closed: the variable is no way in.
	st := f.store(t)
	if err := st.CreateUser(context.Background(), store.User{Name: "admin", Role: "operator", Source: "ldap"}); err != nil {
		t.Fatal(err)
	}
	st.Close()
	if _, _, _, err := loadWith(t, f, false, rescue); err == nil || !strings.Contains(err.Error(), "directory") {
		t.Errorf("the rescue account is closed by a person of the directory: %v", err)
	}
}

// A file that carries the directory is no way in when the database owns auth.ldap (train 2 27-X1; the file
// used to be one): the directory of the file is the text of before the migration, and is never taken over
// the database's. The rescue account is the way in, and the start without it is refused.
func TestBootInDirectoryModeDoesNotTakeTheDirectoryOfTheFileOverTheDatabases(t *testing.T) {
	f := newBootFixture(t, func(f bootFixture) string { return directoryFile(f, true) })
	f.saved(t, savedVersion{f.goneDirectory(), true})
	if _, _, _, err := load(t, f, false); err == nil || !strings.Contains(err.Error(), "rescue account") {
		t.Fatalf("the directory of the file let the start through: %v", err)
	}
	cfg, _, _, err := loadWith(t, f, false, "a-long-enough-pw")
	if err != nil {
		t.Fatalf("the rescue account: %v", err)
	}
	if fb := cfg.Settings.Fallback; fb == nil || !fb.Degraded || !fb.RescueOnly || cfg.Auth.LDAP.URL != "" {
		t.Errorf("the state: %+v, directory %q", fb, cfg.Auth.LDAP.URL)
	}
}

// -settings-from-yaml in directory mode takes a file that carries auth.ldap, and says so; a
// file without it is refused with a sentence that says what is missing.
func TestBootSettingsFromYAMLTakesTheDirectoryOfTheFile(t *testing.T) {
	f := newBootFixture(t, func(f bootFixture) string { return directoryFile(f, true) })
	cfg, started, logs, err := load(t, f, true)
	if err != nil || started != nil || cfg.Auth.LDAP.URL != "ldaps://directory.example:636" || cfg.Auth.LDAP.BindPassword != bootSecret {
		t.Fatalf("a file with auth.ldap: %v %+v", err, cfg.Auth.LDAP)
	}
	if !strings.Contains(logs, "auth.ldap of the file") {
		t.Errorf("the start does not say that the directory is the file's:\n%s", logs)
	}
	f.write(t, directoryFile(f, false))
	if _, _, _, err := load(t, f, true); err == nil || !strings.Contains(err.Error(), "carry auth.ldap") {
		t.Errorf("a file with no directory: %v", err)
	}
}

// -settings-from-yaml over a database that holds a version takes the bootstrap of the file and nothing that the
// database owns (train 2 27-X1; it used to take every section of the file). It writes nothing.
func TestBootSettingsFromYAMLIgnoresTheDatabase(t *testing.T) {
	ctx := context.Background()
	f := newBootFixture(t, func(f bootFixture) string { return fullYAML(f, "") })
	st := f.store(t)
	if _, err := st.SaveSetting(ctx, store.SettingWrite{YAML: "clusters:\n  - {id: z, sim: small}\n", Actor: "alice", Source: store.SettingUI}); err != nil {
		t.Fatal(err)
	}
	st.Close()
	cfg, started, logs, err := load(t, f, true)
	if err != nil || started != nil {
		t.Fatalf("%v", err)
	}
	if len(cfg.Clusters) != 0 || len(cfg.Teams) != 0 {
		t.Errorf("the bootstrap of the file alone was expected: %+v %+v", cfg.Clusters, cfg.Teams)
	}
	if !strings.Contains(logs, "settings-from-yaml") {
		t.Errorf("no warning: %s", logs)
	}
	// Nothing was written: the database has its one version, as it was.
	st = f.store(t)
	if list, _ := st.SettingVersions(ctx, 10, 0); len(list) != 1 {
		t.Errorf("versions: %d", len(list))
	}
	// The file is read as before: an error is the one of the analysis.
	f.write(t, "auth:\n  mode: saml\n")
	if _, _, _, err := load(t, f, true); err == nil || !strings.Contains(err.Error(), "auth.mode") {
		t.Errorf("invalid file: %v", err)
	}
}

// Through serve: the version applied is confirmed once the server listens, with the flag as an
// option of the command line.
func TestServeConfirmsTheVersionItApplied(t *testing.T) {
	addr := freeAddr(t)
	f := newBootFixture(t, func(f bootFixture) string {
		return "server:\n  listen: " + addr + "\n  data_dir: " + f.data + "\nauth:\n  mode: local\nteams:\n  - {name: t, topics: ['^t']}\nclusters:\n  - {id: a, sim: small}\n"
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() {
		done <- run(ctx, []string{"serve", "-config", f.file}, func(k string) string {
			if k == "KONCIERGE_BOOTSTRAP_PASSWORD" {
				return "a-long-enough-pw"
			}
			return ""
		}, nil, io.Discard, io.Discard)
	}()
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	deadline := time.Now().Add(60 * time.Second)
	for {
		resp, err := client.Get(fmt.Sprintf("http://%s/healthz", addr))
		if err == nil {
			resp.Body.Close()
			break
		}
		select {
		case code := <-done:
			t.Fatalf("serve ended with code %d: %v", code, err)
		case <-time.After(20 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			t.Fatal("serve does not answer")
		}
	}
	// The mark is written just after the server listens.
	var confirmed bool
	for i := 0; i < 100 && !confirmed; i++ {
		st, err := store.Open(context.Background(), f.data, clock.Real{})
		if err != nil {
			t.Fatal(err)
		}
		v, err := st.CurrentSetting(context.Background())
		st.Close()
		confirmed = err == nil && v.ID == 1 && v.Confirmed
		if !confirmed {
			time.Sleep(50 * time.Millisecond)
		}
	}
	if !confirmed {
		t.Error("version 1 was not confirmed by a start that went well")
	}
	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("exit code %d", code)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("serve did not stop")
	}
}

// A password that was commented out of the file is not imported either (27-R3): the section stays in
// the file, the journal gives the line, never the value, and the database has none of it.
func TestBootKeepsASectionWithASecretInACommentInTheFile(t *testing.T) {
	ctx := context.Background()
	f := newBootFixture(t, func(f bootFixture) string {
		return "server:\n  data_dir: " + f.data + "\nauth: {mode: local}\n" +
			"teams:\n  - {name: payments, topics: ['^p']}\n" +
			"clusters:\n  - {id: a, sim: small}\n  # password: comment-hunter2\n"
	})
	cfg, _, logs, err := load(t, f, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Clusters) != 1 || len(cfg.Teams) != 1 {
		t.Errorf("configuration: %+v", cfg.Clusters)
	}
	if !strings.Contains(logs, "comment, line 8") || strings.Contains(logs, "comment-hunter2") {
		t.Errorf("logs: %s", logs)
	}
	v, err := f.store(t).CurrentSetting(ctx)
	if err != nil || strings.Contains(v.YAML, "clusters") || !strings.Contains(v.YAML, "teams") {
		t.Errorf("version: %+v %v", v, err)
	}
	if databaseHolds(t, f.data, "comment-hunter2") {
		t.Error("the secret of a comment is in the database")
	}
}
