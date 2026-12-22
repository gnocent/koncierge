package api

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/store"
)

func TestClustersAddDryRun(t *testing.T) {
	e := newSettingsEnv(t)
	cfg := &config.Config{}
	cfg.Server.SecretsDir = e.secrets
	e.srv.SetBootstrap(cfg, false)
	const path = "/api/v1/clusters"
	type answer struct {
		ID            string `json:"id"`
		NeedsPassword bool   `json:"needs_password"`
		Code          string `json:"code"`
	}
	call := func(body string) (int, answer) {
		rec := e.root("POST", path, body)
		var a answer
		_ = json.Unmarshal(rec.Body.Bytes(), &a)
		return rec.Code, a
	}
	versions := func() int {
		l, err := e.st.SettingVersions(context.Background(), 100, 0)
		if err != nil {
			t.Fatal(err)
		}
		return len(l)
	}
	e.version("root", store.SettingUI, clustersV1, "")
	before := versions()

	t.Run("id drawn from the name and made unique", func(t *testing.T) {
		code, a := call(`{"dry_run":true,"cluster":{"name":"Prod Paris!","bootstrap":["k:9092"]}}`)
		if code != 200 || a.ID != "prod-paris" || a.NeedsPassword {
			t.Fatalf("%d %+v", code, a)
		}
		if code, a = call(`{"dry_run":true,"cluster":{"name":"A","bootstrap":["k:9092"]}}`); code != 200 || a.ID != "a-2" {
			t.Fatalf("%d %+v", code, a)
		}
	})
	t.Run("a new secret file needs the password", func(t *testing.T) {
		body := `{"dry_run":true,"cluster":{"name":"s","bootstrap":["k:9092"],"sasl":{"mechanism":"PLAIN","username":"u","password_file":"` + e.secrets + `/b.pw"}}}`
		if code, a := call(body); code != 200 || !a.NeedsPassword {
			t.Fatalf("%d %+v", code, a)
		}
	})
	t.Run("without dry_run", func(t *testing.T) {
		if code, _ := call(`{"cluster":{"name":"s"}}`); code != 422 { // a real write now: the cluster is checked
			t.Fatalf("%d", code)
		}
	})
	t.Run("an operation running", func(t *testing.T) {
		id, err := e.st.CreateMoveJob(context.Background(), store.MoveJob{Cluster: "a", Kind: "placement.move", Target: "x", Actor: "root", Rate: 1}, nil)
		if err != nil || id == 0 {
			t.Fatal(err)
		}
		if code, a := call(`{"dry_run":true,"cluster":{"name":"n"}}`); code != 409 || a.Code != "operation_running" {
			t.Fatalf("%d %+v", code, a)
		}
	})
	t.Run("not a super administrator", func(t *testing.T) {
		op, csrf, _ := e.login("op", testPassword)
		if rec := e.as(op, csrf, "POST", path, `{"dry_run":true,"cluster":{"name":"n"}}`); rec.Code != 404 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	})
	t.Run("nothing written", func(t *testing.T) {
		if n := versions(); n != before {
			t.Fatalf("%d versions, %d before", n, before)
		}
	})
	t.Run("from_yaml", func(t *testing.T) {
		e.srv.SetSettingsBase(e.file, 0, true)
		if code, a := call(`{"dry_run":true,"cluster":{"name":"n"}}`); code != 409 || a.Code != "from_yaml" {
			t.Fatalf("%d %+v", code, a)
		}
	})
}

func TestClustersAddWrites(t *testing.T) {
	e := newSettingsEnv(t)
	cfg := &config.Config{}
	cfg.Server.SecretsDir = e.secrets
	e.srv.SetBootstrap(cfg, false)
	const path = "/api/v1/clusters"
	calls := 0
	e.srv.SetRestart(func() { calls++ })
	e.version("root", store.SettingUI, clustersV1, "")
	latest := func() store.SettingVersion {
		l, err := e.st.SettingVersions(context.Background(), 1, 0)
		if err != nil || len(l) == 0 {
			t.Fatal(err)
		}
		v, err := e.st.Setting(context.Background(), l[0].ID)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	before := latest().ID
	type answer struct {
		ID      string `json:"id"`
		Restart bool   `json:"restart"`
		Code    string `json:"code"`
	}
	call := func(body string) (int, answer) {
		rec := e.root("POST", path, body)
		var a answer
		_ = json.Unmarshal(rec.Body.Bytes(), &a)
		return rec.Code, a
	}
	sasl := `{"cluster":{"name":"Prod","bootstrap":["k:9092"],"sasl":{"mechanism":"PLAIN","username":"u","password_file":"` + e.secrets + `/b.pw"}}`

	var shown struct {
		Weaker json.RawMessage `json:"weaker"`
	}
	_ = json.Unmarshal(e.root("POST", path, sasl+`,"dry_run":true}`).Body.Bytes(), &shown)
	confirm := `,"confirm_weaker":true,"confirmed":` + string(shown.Weaker)
	t.Run("a secret file that is new asks for the password", func(t *testing.T) {
		if code, a := call(sasl + confirm + `}`); code != 422 || a.Code != "current_password_required" {
			t.Fatalf("%d %+v", code, a)
		}
		if latest().ID != before || calls != 0 {
			t.Fatalf("written or restarted: %d %d", latest().ID, calls)
		}
	})
	t.Run("the right password", func(t *testing.T) {
		code, a := call(sasl + confirm + `,"current_password":"` + testPassword + `"}`)
		if code != 202 || a.ID != "prod" || !a.Restart || calls != 1 {
			t.Fatalf("%d %+v %d", code, a, calls)
		}
		if v := latest(); v.ID == before || !strings.Contains(v.YAML, "id: prod") || !strings.Contains(v.YAML, "id: a") {
			t.Fatalf("%+v", v)
		}
	})
	t.Run("without a secret", func(t *testing.T) {
		code, a := call(`{"cluster":{"name":"Plain","sim":"small"}}`)
		if code != 202 || a.ID != "plain" || !a.Restart || calls != 2 {
			t.Fatalf("%d %+v %d", code, a, calls)
		}
		if !strings.Contains(latest().YAML, "id: plain") {
			t.Fatal(latest().YAML)
		}
	})
	t.Run("without a restart hook", func(t *testing.T) {
		e.srv.SetRestart(nil)
		code, a := call(`{"cluster":{"name":"Other","sim":"small"}}`)
		if code != 202 || a.ID != "other" || a.Restart || calls != 2 {
			t.Fatalf("%d %+v %d", code, a, calls)
		}
	})
	t.Run("the editor of the section never restarts", func(t *testing.T) {
		e.srv.SetRestart(func() { calls++ })
		cur := latest()
		body := `{"base_version":` + strconv.FormatInt(cur.ID, 10) + `,"text":"clusters:\n  - id: a\n    sim: small\n"}`
		if rec := e.root("PUT", "/api/v1/settings/sections/clusters", body); rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		if calls != 2 {
			t.Fatalf("restart asked: %d", calls)
		}
	})
}

// The id drawn from a name drops its accents, so that "Démo" gives demo and not d-mo.
func TestTheClusterIDDropsAccents(t *testing.T) {
	for name, want := range map[string]string{"Démo": "demo", "Prod Île-de-France": "prod-ile-de-france", "Prod Paris!": "prod-paris", "ÉÉ": "ee", "---": "cluster"} {
		if got := clusterID(name, nil); got != want {
			t.Errorf("clusterID(%q) = %q, want %q", name, got, want)
		}
	}
	if got := clusterID("Démo", []string{"demo"}); got != "demo-2" {
		t.Errorf("a taken id gets -2, got %q", got)
	}
}

// A move that starts after the guard (its creation does not take the lock of the settings) is not cut by the restart:
// the restart waits for it to end, and goes anyway at the bound.
func TestRestartWaitsForAMove(t *testing.T) {
	restartPoll, restartWait = 10*time.Millisecond, 400*time.Millisecond
	t.Cleanup(func() { restartPoll, restartWait = time.Second, 30*time.Second })
	e := newSettingsEnv(t)
	var n atomic.Int32
	e.srv.SetRestart(func() { n.Add(1) })
	ids := []string{"a"}

	e.srv.restartWhenIdle(ids)
	if n.Load() != 1 {
		t.Fatalf("idle: %d restarts", n.Load())
	}
	id, err := e.st.CreateMoveJob(context.Background(), store.MoveJob{Cluster: "a", Kind: "placement.move", Target: "x", Actor: "root", Rate: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	e.srv.restartWhenIdle(ids)
	time.Sleep(100 * time.Millisecond)
	if n.Load() != 1 {
		t.Fatalf("a move runs: restarted (%d)", n.Load())
	}
	if err := e.st.SetMoveState(context.Background(), id, store.MoveDone, ""); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if n.Load() != 2 {
		t.Fatalf("the move ended: %d restarts", n.Load())
	}
	// Still running at the bound: it goes anyway.
	if _, err := e.st.CreateMoveJob(context.Background(), store.MoveJob{Cluster: "a", Kind: "placement.move", Target: "y", Actor: "root", Rate: 1}, nil); err != nil {
		t.Fatal(err)
	}
	e.srv.restartWhenIdle(ids)
	time.Sleep(700 * time.Millisecond)
	if n.Load() != 3 {
		t.Fatalf("the bound: %d restarts", n.Load())
	}
}
