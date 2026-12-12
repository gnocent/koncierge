package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Options.SecretsOf limits the reading of the files to some sections: the others are not opened.
func TestOnlyTheSecretsOfTheAskedSectionsAreRead(t *testing.T) {
	dir := t.TempDir()
	key := filepath.Join(dir, "hash.key")
	if err := os.WriteFile(key, []byte(strings.Repeat("k", 40)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	file := "server: {secrets_dir: " + dir + "}\nauth: {mode: local}\n"
	text := "masking:\n  hash_key_file: " + key + "\n  rules:\n    - {name: r, topics: [t], fields: [key], method: hash}\n" +
		"clusters:\n  - {id: b, bootstrap: ['b:1'], sasl: {mechanism: PLAIN, username: u, password_file: " + filepath.Join(dir, "gone.pw") + "}}\n"
	if _, _, err := Compose(file, text, Options{ReadSecrets: true}); err == nil || !strings.Contains(err.Error(), "gone.pw") {
		t.Fatalf("all the sections: %v", err)
	}
	cfg, _, err := Compose(file, text, Options{ReadSecrets: true, SecretsOf: []string{"masking"}})
	if err != nil || cfg.Masking.HashKey != strings.Repeat("k", 40) || cfg.Clusters[0].SASL.Password != "" {
		t.Fatalf("the masking only: %v %+v", err, cfg.Masking)
	}
	// What is asked is read, and its error is an error.
	if _, _, err := Compose(file, text, Options{ReadSecrets: true, SecretsOf: []string{"clusters"}}); err == nil || !strings.Contains(err.Error(), "gone.pw") {
		t.Errorf("the clusters: %v", err)
	}
	if cfg, _, err := Compose(file, text, Options{ReadSecrets: true, SecretsOf: []string{"teams"}}); err != nil || cfg.Masking.HashKey != "" {
		t.Errorf("the teams: %v", err)
	}
}
