package api

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/store"
)

// Every step of the check refuses a file out of the folder of the secrets, with the answer of the security
// step, and opens nothing.
func TestClusterCheckRefusesFilesOutOfTheFolderAtEveryStep(t *testing.T) {
	e := newSettingsEnv(t)
	cfg := &config.Config{}
	cfg.Server.SecretsDir = e.secrets
	e.srv.SetBootstrap(cfg, false)
	const path = "/api/v1/clusters/check"
	for name, cluster := range map[string]string{
		"rights, the password file of sasl": `{"id":"x","bootstrap":["127.0.0.1:1"],"sasl":{"mechanism":"PLAIN","username":"u","password_file":"/etc/hostname"}}`,
		"rights, a keystore password file":  `{"id":"x","bootstrap":["127.0.0.1:1"],"tls":{"enabled":true,"keystore_file":"` + e.secrets + `/k.p12","keystore_password_file":"/etc/hostname"}}`,
		"metrics, the password file":        `{"id":"x","bootstrap":["127.0.0.1:1"],"metrics":{"source":"prometheus","port":9,"username":"u","password_file":"/etc/hostname"}}`,
		"metrics, the tls of the agents":    `{"id":"x","bootstrap":["127.0.0.1:1"],"metrics":{"source":"prometheus","port":9,"tls":{"ca_file":"/etc/hostname"}}}`,
	} {
		step := strings.SplitN(name, ",", 2)[0]
		rec := e.root("POST", path, `{"step":"`+step+`","cluster":`+cluster+`}`)
		var res struct {
			Files []struct {
				State       string
				Path        string
				ExpectedDir string `json:"expected_dir"`
			}
			Connection any
		}
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &res) != nil || len(res.Files) != 1 || res.Files[0].State != "outside_secrets_dir" ||
			res.Files[0].Path != "/etc/hostname" || res.Files[0].ExpectedDir != e.secrets || res.Connection != nil {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
}

// A secret written in the definition, and a file out of the folder, are refused by the trial of the add as by the write.
func TestClustersAddRefusesInlineSecretsAndFilesOutOfTheFolder(t *testing.T) {
	e := newSettingsEnv(t)
	cfg := &config.Config{}
	cfg.Server.SecretsDir = e.secrets
	e.srv.SetBootstrap(cfg, false)
	e.srv.SetRestart(func() {})
	e.version("root", store.SettingUI, clustersV1, "")
	before, _ := e.st.SettingVersions(context.Background(), 100, 0)
	for name, c := range map[string]struct{ cluster, code string }{
		"sasl password":       {`{"name":"n","bootstrap":["k:1"],"sasl":{"mechanism":"PLAIN","username":"u","password":"hunter2"}}`, "secret_inline"},
		"registry password":   {`{"name":"n","bootstrap":["k:1"],"schema_registry":{"urls":["http://r:8081"],"password":"hunter2"}}`, "secret_inline"},
		"keystore password":   {`{"name":"n","bootstrap":["k:1"],"tls":{"enabled":true,"keystore_password":"hunter2"}}`, "secret_inline"},
		"file out the folder": {`{"name":"n","bootstrap":["k:1"],"metrics":{"source":"prometheus","port":9,"password_file":"/etc/hostname"}}`, "outside_secrets_dir"},
	} {
		for _, dry := range []string{`,"dry_run":true`, ``} {
			rec := e.root("POST", "/api/v1/clusters", `{"cluster":`+c.cluster+dry+`}`)
			var p struct{ Code string }
			if rec.Code != 422 || json.Unmarshal(rec.Body.Bytes(), &p) != nil || p.Code != c.code || strings.Contains(rec.Body.String(), "hunter2") {
				t.Errorf("%s%s: %d %s", name, dry, rec.Code, rec.Body)
			}
		}
	}
	if after, _ := e.st.SettingVersions(context.Background(), 100, 0); len(after) != len(before) {
		t.Errorf("a version was written: %d, %d before", len(after), len(before))
	}
}

// The id drawn from a long name stays within the 63 characters of the configuration, suffix included, and the add goes through.
func TestClustersAddLongName(t *testing.T) {
	name := strings.Repeat("abcdefgh-", 8) // 72 characters
	if len(name) != 72 {
		t.Fatal(len(name))
	}
	id := clusterID(name, nil)
	if len(id) > 63 || strings.HasSuffix(id, "-") || !strings.HasPrefix(id, "abcdefgh-abcdefgh") {
		t.Errorf("id %q (%d)", id, len(id))
	}
	if id2 := clusterID(name, []string{id}); len(id2) > 63 || !strings.HasSuffix(id2, "-2") || strings.Contains(id2, "--") || id2 == id {
		t.Errorf("id %q (%d)", id2, len(id2))
	}
	if got := clusterID(strings.Repeat("a", 80), []string{strings.Repeat("a", 63)}); len(got) != 63 || !strings.HasSuffix(got, "-2") {
		t.Errorf("a cut that meets a taken id: %q", got)
	}

	e := newSettingsEnv(t)
	cfg := &config.Config{}
	cfg.Server.SecretsDir = e.secrets
	e.srv.SetBootstrap(cfg, false)
	e.srv.SetRestart(func() {})
	e.version("root", store.SettingUI, clustersV1, "")
	rec := e.root("POST", "/api/v1/clusters", `{"cluster":{"name":"`+name+`","sim":"small"}}`)
	if rec.Code != 202 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

// A move that runs stops the real write too: 409, nothing written, no restart.
func TestClustersAddRealWriteWithAMoveRunning(t *testing.T) {
	e := newSettingsEnv(t)
	cfg := &config.Config{}
	cfg.Server.SecretsDir = e.secrets
	e.srv.SetBootstrap(cfg, false)
	restarts := 0
	e.srv.SetRestart(func() { restarts++ })
	e.version("root", store.SettingUI, clustersV1, "")
	before, _ := e.st.SettingVersions(context.Background(), 100, 0)
	if id, err := e.st.CreateMoveJob(context.Background(), store.MoveJob{Cluster: "a", Kind: "placement.move", Target: "x", Actor: "root", Rate: 1}, nil); err != nil || id == 0 {
		t.Fatal(err)
	}
	rec := e.root("POST", "/api/v1/clusters", `{"cluster":{"name":"Other","sim":"small"}}`)
	var p struct{ Code string }
	if rec.Code != 409 || json.Unmarshal(rec.Body.Bytes(), &p) != nil || p.Code != "operation_running" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if after, _ := e.st.SettingVersions(context.Background(), 100, 0); len(after) != len(before) || restarts != 0 {
		t.Errorf("%d versions (%d before), %d restarts", len(after), len(before), restarts)
	}
}

// The guard of a write runs under the lock, just before the save: a problem writes nothing and answers 409.
func TestAWriteGuardStopsTheSave(t *testing.T) {
	e := newSettingsEnv(t)
	cfg := &config.Config{}
	cfg.Server.SecretsDir = e.secrets
	e.srv.SetBootstrap(cfg, false)
	e.version("root", store.SettingUI, clustersV1, "")
	before, _ := e.st.SettingVersions(context.Background(), 100, 0)
	r := httptest.NewRequest("POST", "/", nil)
	w := httptest.NewRecorder()
	ran := false
	e.srv.commit(w, r, write{source: store.SettingUI, text: clustersV1 + "  - id: b\n    sim: small\n", base: before[0].ID, comment: "x",
		guard: func() *settingsProblem { ran = true; p := busyProblem("a"); return &p }})
	after, _ := e.st.SettingVersions(context.Background(), 100, 0)
	if !ran || w.Code != 409 || !strings.Contains(w.Body.String(), "operation_running") || len(after) != len(before) {
		t.Fatalf("ran %v, %d %s, %d versions (%d before)", ran, w.Code, w.Body, len(after), len(before))
	}
}
