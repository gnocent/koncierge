package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// The headers of the webhook, global and of a team, are read from their files; the value is neither in the
// settings nor in the bundle; a section of the base that names them is accepted; a pair (header, file) that is
// new is a weakening that asks for the password.
func TestWebhookHeaderFilesAreReadAndNeverExported(t *testing.T) {
	dir := t.TempDir()
	tok := filepath.Join(dir, "itsm-token")
	if err := os.WriteFile(tok, []byte("SEEDED-HEADER-VALUE\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	file := "server: {secrets_dir: " + dir + "}\nauth: {mode: local}\n"
	text := "clusters:\n  - {id: a, sim: small}\n" +
		"alerts:\n  webhook: {url: 'https://itsm.local/h', header_files: {Authorization: " + tok + "}}\n" +
		"teams:\n  - {name: t, topics: ['^a'], webhook: {url: 'https://t.local/h', header_files: {X-Token: " + tok + "}}}\n"
	cfg, _, err := Compose(file, text, Options{ReadSecrets: true})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Alerts.Webhook.Headers["Authorization"] != "SEEDED-HEADER-VALUE" || cfg.Teams[0].Webhook.Headers["X-Token"] != "SEEDED-HEADER-VALUE" {
		t.Errorf("%+v %+v", cfg.Alerts.Webhook.Headers, cfg.Teams[0].Webhook.Headers)
	}
	// Only the asked sections are read.
	cfg, _, err = Compose(file, text, Options{ReadSecrets: true, SecretsOf: []string{"masking"}})
	if err != nil || len(cfg.Alerts.Webhook.Headers) != 0 || len(cfg.Teams[0].Webhook.Headers) != 0 {
		t.Errorf("masking only: %v %+v", err, cfg.Alerts.Webhook)
	}
	// A section of the base is accepted without the files being opened.
	if _, _, err := Compose(file, text, Options{}); err != nil {
		t.Errorf("without reading: %v", err)
	}
	out, err := yaml.Marshal(ForBundle(*cfg))
	if err != nil || strings.Contains(string(out), "SEEDED-HEADER-VALUE") {
		t.Errorf("the value comes out of the bundle: %v", err)
	}
	cfg, _, _ = Compose(file, text, Options{ReadSecrets: true})
	if out, _ := yaml.Marshal(ForBundle(*cfg)); strings.Contains(string(out), "SEEDED-HEADER-VALUE") {
		t.Error("the value comes out of the bundle")
	}
}

func TestWebhookHeaderFilesAreChecked(t *testing.T) {
	doc := func(w string) string {
		return "clusters:\n  - id: a\n    sim: small\nalerts:\n  webhook: " + w + "\n"
	}
	real := filepath.Join(t.TempDir(), "t")
	if err := os.WriteFile(real, []byte("v\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Parse([]byte(doc("{url: 'https://h/x', header_files: {Authorization: " + real + "}}"))); err != nil {
		t.Fatal(err)
	}
	for name, w := range map[string]string{
		"no url":      "{header_files: {Authorization: /s/t}}",
		"bad name":    "{url: 'https://h/x', header_files: {'A B': /s/t}}",
		"no file":     "{url: 'https://h/x', header_files: {Authorization: ''}}",
		"set by us":   "{url: 'https://h/x', header_files: {Content-Type: /s/t}}",
		"host header": "{url: 'https://h/x', header_files: {host: /s/t}}",
	} {
		if _, err := Parse([]byte(doc(w))); err == nil || !strings.Contains(err.Error(), "alerts.webhook.header_files") {
			t.Errorf("%s: %v", name, err)
		}
	}
	_, err := Parse([]byte("clusters:\n  - id: a\n    sim: small\nteams:\n  - {name: t, topics: ['^a'], webhook: {header_files: {A: /s/t}}}\n"))
	if err == nil || !strings.Contains(err.Error(), "teams[0].webhook.header_files") {
		t.Errorf("a team: %v", err)
	}
}

func TestANewHeaderFileIsAWeakeningThatAsksForThePassword(t *testing.T) {
	prev := "alerts:\n  webhook: {url: 'https://h/x'}\n"
	next := "alerts:\n  webhook: {url: 'https://h/x', header_files: {Authorization: /s/other-secret}}\n"
	got, err := Weakenings(prev, next)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, w := range got {
		found = found || w.Kind == WeakSecretFileNew
	}
	if !found {
		t.Errorf("%+v", got)
	}
}
