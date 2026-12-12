package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// preMigrationFile is a configuration file of before the migration that went stale: its sections are
// behind what the database holds (no masking rule, a team that was dropped since), and its clusters
// carry a password in a comment that nobody removed, which is why they were left in the file.
func preMigrationFile(f bootFixture, listen string) string {
	return "server:\n  listen: " + listen + "\n  data_dir: " + f.data + "\n  secrets_dir: " + f.secrets + "\nauth: {mode: none}\n" +
		"teams:\n  - {name: from-the-file, topics: ['^f']}\n" +
		"alerts:\n  min_duration: 7m\n" +
		"clusters:\n  - {id: a, sim: small}\n  # password: old-secret-of-a-comment\n"
}

// maskingNotLoaded is a version of the database that owns the masking and does not hold at the start (the
// file of the hash key is gone).
func (f bootFixture) maskingNotLoaded() string {
	return "teams:\n  - {name: from-the-database, topics: ['^d']}\n" +
		"masking:\n  hash_key_file: " + filepath.Join(f.secrets, "gone.key") + "\n  rules:\n    - {name: card, topics: ['*'], fields: [value], method: hash}\n"
}

// The repair mode takes the bootstrap and the sections that the file keeps for a secret, and nothing that
// the database owns, however much the file still says of it: the masking of the database is not loaded,
// the messages are closed, and the file's own teams, alerts and rules do not come back in its place.
func TestBootDegradedNeverTakesASectionTheDatabaseOwns(t *testing.T) {
	f := newBootFixture(t, func(f bootFixture) string { return preMigrationFile(f, "127.0.0.1:0") })
	f.saved(t, savedVersion{f.maskingNotLoaded(), true})

	cfg, started, logs, err := load(t, f, false)
	if err != nil || started != nil {
		t.Fatalf("the start: %v", err)
	}
	if fb := cfg.Settings.Fallback; fb == nil || !fb.Degraded {
		t.Fatalf("the start is not degraded: %+v", fb)
	}
	if len(cfg.Teams) != 0 {
		t.Errorf("the teams of the file came back over those of the database: %+v", cfg.Teams)
	}
	if cfg.Alerts.MinDuration == 7*time.Minute {
		t.Errorf("the alerts of the file are in force: %v", cfg.Alerts.MinDuration)
	}
	if len(cfg.Clusters) != 1 || cfg.Clusters[0].ID != "a" {
		t.Errorf("the clusters that the file keeps for a secret are in force: %+v", cfg.Clusters)
	}
	if !cfg.Settings.MaskingClosed {
		t.Error("the masking is the database's and is not loaded: the messages must be closed")
	}
	for _, in := range []string{"MASKING NOT LOADED", "section of the configuration file ignored", "section=teams"} {
		if !strings.Contains(logs, in) {
			t.Errorf("%q is not in the logs:\n%s", in, logs)
		}
	}
	if strings.Contains(logs, "old-secret-of-a-comment") {
		t.Errorf("a secret is in the logs:\n%s", logs)
	}
}

// -settings-from-yaml over a database that holds a version is the same start: the file is the text of
// before the migration. Over an installation that was never migrated it keeps its first meaning (the
// tests TestBootSettingsFromYAML...).
func TestBootSettingsFromYAMLOverADatabaseDoesNotTakeWhatTheDatabaseOwns(t *testing.T) {
	f := newBootFixture(t, func(f bootFixture) string { return preMigrationFile(f, "127.0.0.1:0") })
	f.saved(t, savedVersion{"teams:\n  - {name: from-the-database, topics: ['^d']}\nmasking:\n  rules:\n    - {name: card, topics: ['*'], fields: [value], method: all}\n", true})

	cfg, started, logs, err := load(t, f, true)
	if err != nil || started != nil {
		t.Fatalf("the start: %v", err)
	}
	if len(cfg.Teams) != 0 || len(cfg.Masking.Rules) != 0 {
		t.Errorf("a section that the database owns was taken from the file: %+v %+v", cfg.Teams, cfg.Masking.Rules)
	}
	if len(cfg.Clusters) != 1 || !cfg.Settings.MaskingClosed || !cfg.Settings.FromYAML {
		t.Errorf("clusters %+v, masking closed %v, from yaml %v", cfg.Clusters, cfg.Settings.MaskingClosed, cfg.Settings.FromYAML)
	}
	if !strings.Contains(logs, "MASKING NOT LOADED") {
		t.Errorf("the journal does not say that the masking is not loaded:\n%s", logs)
	}
}

// Through serve, the scenario that matters: the database holds a masking of a field, the file is the text of
// before the migration without that rule, no version holds any more. The restart must not read the field in
// the clear: the reading answers 503 masking_unavailable.
func TestServeDegradedDoesNotReadAMaskedFieldInTheClear(t *testing.T) {
	addr := freeAddr(t)
	f := newBootFixture(t, func(f bootFixture) string { return preMigrationFile(f, addr) })
	f.saved(t, savedVersion{f.maskingNotLoaded(), true})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() {
		done <- run(ctx, []string{"serve", "-config", f.file}, func(string) string { return "" }, nil, io.Discard, io.Discard)
	}()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(15 * time.Second):
			t.Error("serve did not stop")
		}
	}()
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
	get := func(path string) (int, string) {
		resp, err := client.Get("http://" + addr + path)
		if err != nil {
			return 0, err.Error()
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		return resp.StatusCode, string(b)
	}
	path := "/api/v1/clusters/a/topics/clickstream/messages?partition=0&offset=0"
	deadline := time.Now().Add(60 * time.Second)
	for {
		code, body := get(path)
		var p struct{ Code string }
		_ = json.Unmarshal([]byte(body), &p)
		switch {
		case code == http.StatusServiceUnavailable && p.Code == "masking_unavailable":
			// The overview says why, for the screen.
			if code, body := get("/api/v1/settings"); code != http.StatusUnauthorized && code != http.StatusNotFound && code != http.StatusOK {
				t.Errorf("settings: %d %s", code, body)
			}
			return
		case code == http.StatusOK:
			t.Fatalf("the messages are read with no masking rule in force: %s", body)
		case time.Now().After(deadline):
			t.Fatalf("no answer that says why: %d %s", code, body)
		}
		select {
		case c := <-done:
			t.Fatalf("serve ended with code %d", c)
		case <-time.After(50 * time.Millisecond):
		}
	}
}
