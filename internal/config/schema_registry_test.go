package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const registryCluster = "clusters:\n  - id: a\n    bootstrap: [a]\n    schema_registry:\n"

func TestNoSchemaRegistryByDefault(t *testing.T) {
	cfg, err := Parse([]byte("clusters:\n  - id: a\n    bootstrap: [a]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Clusters[0].SchemaRegistry != nil {
		t.Errorf("the registry must be off without its section: %+v", cfg.Clusters[0].SchemaRegistry)
	}
}

func TestSchemaRegistrySettings(t *testing.T) {
	cfg, err := Parse([]byte(registryCluster + "      urls: ['https://r1:8081/', 'http://r2:8081']\n      username: kon\n      password: pw\n      tls: {ca_file: ca.pem, cert_file: c.pem, key_file: k.pem, skip_hostname_verify: true}\n"))
	if err != nil {
		t.Fatal(err)
	}
	sr := cfg.Clusters[0].SchemaRegistry
	if sr == nil || sr.URLs[0] != "https://r1:8081" || sr.URLs[1] != "http://r2:8081" || sr.Username != "kon" || sr.Password != "pw" || !sr.TLS.SkipHostnameVerify || sr.TLS.CAFile != "ca.pem" || sr.Sim {
		t.Errorf("registry: %+v", sr)
	}
	// A token alone, and a simulated registry on a simulated cluster.
	if _, err := Parse([]byte(registryCluster + "      urls: ['http://r:8081']\n      token: abc\n")); err != nil {
		t.Errorf("token: %v", err)
	}
	cfg, err = Parse([]byte("clusters:\n  - id: a\n    sim: small\n    schema_registry: {sim: true}\n"))
	if err != nil || !cfg.Clusters[0].SchemaRegistry.Sim {
		t.Errorf("sim: %v %+v", err, cfg)
	}
}

func TestSchemaRegistrySecretsComeFromFiles(t *testing.T) {
	dir := t.TempDir()
	pw, tok := filepath.ToSlash(filepath.Join(dir, "pw")), filepath.ToSlash(filepath.Join(dir, "token"))
	for file, body := range map[string]string{pw: "s3cret\n", tok: "t0ken\r\n"} {
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := Parse([]byte(registryCluster + "      urls: ['http://r:8081']\n      username: kon\n      password_file: " + pw + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Clusters[0].SchemaRegistry.Password; got != "s3cret" {
		t.Errorf("password %q", got)
	}
	cfg, err = Parse([]byte(registryCluster + "      urls: ['http://r:8081']\n      token_file: " + tok + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Clusters[0].SchemaRegistry.Token; got != "t0ken" {
		t.Errorf("token %q", got)
	}
	// The value and its file are not both given; a file that is not there is told.
	for name, src := range map[string]string{
		"password and file": registryCluster + "      urls: ['http://r:8081']\n      username: kon\n      password: x\n      password_file: " + pw + "\n",
		"token and file":    registryCluster + "      urls: ['http://r:8081']\n      token: x\n      token_file: " + tok + "\n",
		"missing file":      registryCluster + "      urls: ['http://r:8081']\n      token_file: " + filepath.ToSlash(filepath.Join(dir, "nope")) + "\n",
	} {
		if _, err := Parse([]byte(src)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestSchemaRegistryIsValidated(t *testing.T) {
	for name, c := range map[string]struct{ src, want string }{
		"no url":                  {registryCluster + "      username: kon\n", "urls is required"},
		"empty section":           {registryCluster + "      urls: []\n", "urls is required"},
		"not an address":          {registryCluster + "      urls: ['registry:8081']\n", "urls[0]"},
		"credentials in the url":  {registryCluster + "      urls: ['http://kon:pw@r:8081']\n", "no credentials in the URL"},
		"password without user":   {registryCluster + "      urls: ['http://r:8081']\n      password: pw\n", "username is required"},
		"user without password":   {registryCluster + "      urls: ['http://r:8081']\n      username: kon\n", "password (or password_file) is required"},
		"both kinds of secret":    {registryCluster + "      urls: ['http://r:8081']\n      username: kon\n      password: pw\n      token: t\n", "not both"},
		"certificate without key": {registryCluster + "      urls: ['https://r:8081']\n      tls: {cert_file: c.pem}\n", "go together"},
		"tls over http":           {registryCluster + "      urls: ['http://r:8081']\n      tls: {ca_file: ca.pem}\n", "no url is https://"},
		"sim on a real cluster":   {registryCluster + "      sim: true\n", "only a simulated cluster"},
		"sim and urls":            {"clusters:\n  - id: a\n    sim: small\n    schema_registry: {sim: true, urls: ['http://r:8081']}\n", "sim replaces"},
		"sim and secret":          {"clusters:\n  - id: a\n    sim: small\n    schema_registry: {sim: true, token: t}\n", "sim replaces"},
		"unknown field":           {registryCluster + "      urls: ['http://r:8081']\n      timeout: 5s\n", "timeout"},
	} {
		_, err := Parse([]byte(c.src))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
		// A secret that is wrong is not told back.
		if err != nil && (strings.Contains(err.Error(), "pw@") || strings.Contains(err.Error(), "s3cret")) {
			t.Errorf("%s: the error tells a secret: %v", name, err)
		}
	}
}
