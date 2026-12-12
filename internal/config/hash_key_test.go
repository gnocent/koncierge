package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const hashRule = "  rules:\n    - {name: pii-email-hash, topics: [a], fields: [value.customer.email], method: hash}\n"

// A hash rule needs masking.hash_key_file; the key is read, without the line break that ends the file,
// and kept for the masking.
func TestHashKeyIsReadFromItsFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "hash.key")
	if err := os.WriteFile(file, []byte("0123456789abcdef0123456789abcdef\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Parse([]byte("masking:\n  hash_key_file: " + file + "\n" + hashRule))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Masking.HashKey != "0123456789abcdef0123456789abcdef" || cfg.Masking.HashKeyFile != file {
		t.Errorf("key %q, file %q", cfg.Masking.HashKey, cfg.Masking.HashKeyFile)
	}
	// No hash rule, no key: nothing is read.
	if cfg, err := Parse([]byte("masking:\n  rules:\n    - {name: r, topics: [a], fields: [key], method: all}\n")); err != nil || cfg.Masking.HashKey != "" {
		t.Errorf("without hash: %q, %v", cfg.Masking.HashKey, err)
	}
	// The key is never written in the YAML.
	if _, err := Parse([]byte("masking:\n  hash_key: 0123456789abcdef0123456789abcdef\n" + hashRule)); err == nil {
		t.Error("hash_key in the YAML accepted")
	}
}

// A hash rule without a usable key refuses the configuration, with the rule and what to add.
func TestHashRuleWithoutAUsableKeyIsRefused(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	for name, tc := range map[string]struct {
		src  string
		want []string
	}{
		"no key file": {"masking:\n" + hashRule,
			[]string{"masking.rules[0] (pii-email-hash, value.customer.email)", "masking.hash_key_file", "add masking.hash_key_file"}},
		"empty file": {"masking:\n  hash_key_file: " + write("empty.key", "\n") + "\n" + hashRule,
			[]string{"masking.hash_key_file", "empty.key", "0 bytes", "32"}},
		"short key": {"masking:\n  hash_key_file: " + write("short.key", "0123456789abcde\n") + "\n" + hashRule,
			[]string{"masking.hash_key_file", "short.key", "15 bytes", "32"}},
		"missing file": {"masking:\n  hash_key_file: " + filepath.Join(dir, "absent.key") + "\n" + hashRule,
			[]string{"masking.hash_key_file", "absent.key"}},
	} {
		_, err := Parse([]byte(tc.src))
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		for _, w := range tc.want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: %q lacks %q", name, err, w)
			}
		}
	}
}
