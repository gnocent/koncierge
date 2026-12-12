package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"koncierge/internal/store"
)

// check, and the commands that read the clusters, read the configuration as serve starts with it: the
// file (server, auth) and the settings of the database. Nothing is written by them.

// checkOf runs check on a file and gives the exit code and what it wrote, stdout then stderr.
func checkSettings(t *testing.T, args ...string) (int, string) {
	t.Helper()
	var out, errs bytes.Buffer
	code := run(context.Background(), append([]string{"check"}, args...), noEnv, nil, &out, &errs)
	return code, out.String() + errs.String()
}

// bootstrapFile is a file that holds the bootstrap only, as the file of an installation whose sections are in
// the database.
func bootstrapFile(f bootFixture) string {
	return "server:\n  listen: 127.0.0.1:0\n  data_dir: " + f.data + "\n  secrets_dir: " + f.secrets + "\nauth:\n  mode: local\n  super_admins: [root]\n"
}

// sameAsReference compares what check wrote with a reference file, word for word.
func sameAsReference(t *testing.T, name, got string) {
	t.Helper()
	want, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("check changed\n--- got\n%s--- want (testdata/%s)\n%s", got, name, want)
	}
}

const (
	dbClusters = "clusters:\n  - {id: a, sim: small}\n  - {id: b, sim: small}\n"
	dbTeams    = "teams:\n  - {name: payments, topics: ['^payments\\.']}\n"
)

func TestCheckReadsTheClustersOfTheDatabaseAndSaysWhereTheSectionsCome(t *testing.T) {
	ctx := context.Background()
	f := newBootFixture(t, bootstrapFile)
	st := f.store(t)
	if _, err := st.SaveSetting(ctx, store.SettingWrite{YAML: dbTeams + dbClusters, Actor: "root", Source: store.SettingUI}); err != nil {
		t.Fatal(err)
	}
	st.Close()
	code, out := checkSettings(t, "-config", f.file)
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	sameAsReference(t, "check_settings_database.golden", out)
	// One cluster of the database.
	if code, out := checkSettings(t, "-config", f.file, "-cluster", "b"); code != 0 || !strings.Contains(out, "b: simulated") || strings.Contains(out, "a: simulated") {
		t.Errorf("-cluster b: %d\n%s", code, out)
	}
	// Check wrote nothing: no version was added, nothing was confirmed.
	st = f.store(t)
	if cur, err := st.CurrentSetting(ctx); err != nil || cur.ID != 1 || cur.Confirmed {
		t.Errorf("the settings after check: %+v %v", cur, err)
	}
}

// A section that the file keeps and the database has too is the database's: check says the file's is ignored.
func TestCheckSaysWhichSectionsOfTheFileAreIgnored(t *testing.T) {
	ctx := context.Background()
	f := newBootFixture(t, func(f bootFixture) string { return bootstrapFile(f) + "clusters:\n  - {id: stale, sim: small}\n" })
	st := f.store(t)
	if _, err := st.SaveSetting(ctx, store.SettingWrite{YAML: dbClusters, Actor: "root", Source: store.SettingUI}); err != nil {
		t.Fatal(err)
	}
	st.Close()
	code, out := checkSettings(t, "-config", f.file)
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	sameAsReference(t, "check_settings_ignored.golden", out)
}

// A latest version that does not validate falls back to the latest confirmed one, as a start would, and
// check says so; with none confirmed, check fails as the start does.
func TestCheckFallsBackLikeAStart(t *testing.T) {
	ctx := context.Background()
	f := newBootFixture(t, bootstrapFile)
	st := f.store(t)
	if _, err := st.SaveSetting(ctx, store.SettingWrite{YAML: dbClusters, Actor: "root", Source: store.SettingUI}); err != nil {
		t.Fatal(err)
	}
	bad := "clusters:\n  - {id: a, sim: small}\n  - {id: c, bootstrap: ['c:9092'], sasl: {mechanism: PLAIN, username: u, password_file: " + f.secrets + "/gone.pw}}\n"
	if _, err := st.SaveSetting(ctx, store.SettingWrite{YAML: bad, Actor: "root", Source: store.SettingUI, BaseVersion: 1}); err != nil {
		t.Fatal(err)
	}
	st.Close()
	code, out := checkSettings(t, "-config", f.file)
	if code != 1 || !strings.Contains(out, "no earlier version was confirmed") {
		t.Fatalf("none confirmed: exit %d\n%s", code, out)
	}
	st = f.store(t)
	if err := st.ConfirmSetting(ctx, 1); err != nil {
		t.Fatal(err)
	}
	st.Close()
	code, out = checkSettings(t, "-config", f.file)
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	sameAsReference(t, "check_settings_fallback.golden", strings.ReplaceAll(out, f.secrets, "SECRETS"))
}

// user add -cluster names a cluster that only the database has.
func TestUserAddKnowsTheClustersOfTheDatabase(t *testing.T) {
	ctx := context.Background()
	f := newBootFixture(t, bootstrapFile)
	st := f.store(t)
	if _, err := st.SaveSetting(ctx, store.SettingWrite{YAML: dbClusters, Actor: "root", Source: store.SettingUI}); err != nil {
		t.Fatal(err)
	}
	st.Close()
	env := map[string]string{"KONCIERGE_PASSWORD": "a-long-enough-pw"}
	var out, errs bytes.Buffer
	code := run(ctx, []string{"user", "add", "alice", "-role", "reader", "-cluster", "a=operator", "-config", f.file}, func(k string) string { return env[k] }, strings.NewReader(""), &out, &errs)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs.String())
	}
	code = run(ctx, []string{"user", "add", "bob", "-role", "reader", "-cluster", "nope=operator", "-config", f.file}, func(k string) string { return env[k] }, strings.NewReader(""), &out, &errs)
	if code != 1 || !strings.Contains(errs.String(), "nope") {
		t.Errorf("an unknown cluster: %d %s", code, errs.String())
	}
	st = f.store(t)
	if roles, err := st.UserClusterRoles(ctx, "alice"); err != nil || roles["a"] != "operator" {
		t.Errorf("alice: %v %v", roles, err)
	}
}

// user add refuses the names that the audit trail keeps for what Koncierge does by itself.
func TestUserAddRefusesTheNamesOfTheMachine(t *testing.T) {
	ctx := context.Background()
	f := newBootFixture(t, bootstrapFile)
	env := map[string]string{"KONCIERGE_PASSWORD": "a-long-enough-pw"}
	for _, name := range []string{"system", "cli", "platform", "Koncierge"} {
		var out, errs bytes.Buffer
		code := run(ctx, []string{"user", "add", name, "-role", "reader", "-config", f.file}, func(k string) string { return env[k] }, strings.NewReader(""), &out, &errs)
		if code != 1 || !strings.Contains(errs.String(), "audit trail") {
			t.Errorf("%s: exit %d %s", name, code, errs.String())
		}
	}
	st := f.store(t)
	if _, err := st.User(ctx, "system"); err == nil {
		t.Error("an account named system was made")
	}
}
