package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const connectCluster = "clusters:\n  - id: a\n    bootstrap: [a]\n    connect:\n"

func TestNoConnectByDefault(t *testing.T) {
	cfg, err := Parse([]byte("clusters:\n  - id: a\n    bootstrap: [a]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Clusters[0].Connect) != 0 {
		t.Errorf("Connect must be off without its section: %+v", cfg.Clusters[0].Connect)
	}
}

func TestConnectSettings(t *testing.T) {
	cfg, err := Parse([]byte(connectCluster +
		"      - {name: main, urls: ['https://c1:8083/', 'http://c2:8083'], username: kon, password: pw, tls: {ca_file: ca.pem, skip_hostname_verify: true}}\n" +
		"      - {name: Other-2, urls: ['http://c3:8083'], token: abc}\n"))
	if err != nil {
		t.Fatal(err)
	}
	cs := cfg.Clusters[0].Connect
	if len(cs) != 2 || cs[0].Name != "main" || cs[0].URLs[0] != "https://c1:8083" || cs[0].URLs[1] != "http://c2:8083" || cs[0].Username != "kon" || cs[0].Password != "pw" || !cs[0].TLS.SkipHostnameVerify || cs[0].Sim {
		t.Errorf("first: %+v", cs)
	}
	if cs[1].Name != "Other-2" || cs[1].Token != "abc" {
		t.Errorf("second: %+v", cs[1])
	}
	// A simulated Connect on a simulated cluster, next to a real one.
	cfg, err = Parse([]byte("clusters:\n  - id: a\n    sim: small\n    connect: [{name: x, sim: true}, {name: y, sim: true}]\n"))
	if err != nil || len(cfg.Clusters[0].Connect) != 2 || !cfg.Clusters[0].Connect[0].Sim {
		t.Errorf("sim: %v %+v", err, cfg)
	}
}

func TestConnectSecretsComeFromFiles(t *testing.T) {
	dir := t.TempDir()
	pw, tok := filepath.ToSlash(filepath.Join(dir, "pw")), filepath.ToSlash(filepath.Join(dir, "token"))
	for file, body := range map[string]string{pw: "s3cret\n", tok: "t0ken\r\n"} {
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := Parse([]byte(connectCluster + "      - {name: a, urls: ['http://c:8083'], username: kon, password_file: " + pw + "}\n" +
		"      - {name: b, urls: ['http://c:8083'], token_file: " + tok + "}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Clusters[0].Connect[0].Password; got != "s3cret" {
		t.Errorf("password %q", got)
	}
	if got := cfg.Clusters[0].Connect[1].Token; got != "t0ken" {
		t.Errorf("token %q", got)
	}
	for name, src := range map[string]string{
		"password and file": connectCluster + "      - {name: a, urls: ['http://c:8083'], username: kon, password: x, password_file: " + pw + "}\n",
		"token and file":    connectCluster + "      - {name: a, urls: ['http://c:8083'], token: x, token_file: " + tok + "}\n",
		"missing file":      connectCluster + "      - {name: a, urls: ['http://c:8083'], token_file: " + filepath.ToSlash(filepath.Join(dir, "nope")) + "}\n",
	} {
		if _, err := Parse([]byte(src)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestConnectIsValidated(t *testing.T) {
	for name, c := range map[string]struct{ src, want string }{
		"no name":                 {connectCluster + "      - {urls: ['http://c:8083']}\n", "name is required"},
		"a name for an address":   {connectCluster + "      - {name: 'a b', urls: ['http://c:8083']}\n", "letters, digits and hyphens"},
		"a slash in the name":     {connectCluster + "      - {name: 'a/b', urls: ['http://c:8083']}\n", "letters, digits and hyphens"},
		"the same name twice":     {connectCluster + "      - {name: a, urls: ['http://c:8083']}\n      - {name: a, urls: ['http://d:8083']}\n", "used twice"},
		"no url":                  {connectCluster + "      - {name: a}\n", "urls is required"},
		"not an address":          {connectCluster + "      - {name: a, urls: ['connect:8083']}\n", "urls[0]"},
		"credentials in the url":  {connectCluster + "      - {name: a, urls: ['http://kon:pw@c:8083']}\n", "no credentials in the URL"},
		"password without user":   {connectCluster + "      - {name: a, urls: ['http://c:8083'], password: pw}\n", "username is required"},
		"user without password":   {connectCluster + "      - {name: a, urls: ['http://c:8083'], username: kon}\n", "password (or password_file) is required"},
		"both kinds of secret":    {connectCluster + "      - {name: a, urls: ['http://c:8083'], username: kon, password: pw, token: t}\n", "not both"},
		"certificate without key": {connectCluster + "      - {name: a, urls: ['https://c:8083'], tls: {cert_file: c.pem}}\n", "go together"},
		"tls over http":           {connectCluster + "      - {name: a, urls: ['http://c:8083'], tls: {ca_file: ca.pem}}\n", "no url is https://"},
		"sim on a real cluster":   {connectCluster + "      - {name: a, sim: true}\n", "only a simulated cluster"},
		"sim and urls":            {"clusters:\n  - id: a\n    sim: small\n    connect: [{name: a, sim: true, urls: ['http://c:8083']}]\n", "sim replaces"},
		"sim and secret":          {"clusters:\n  - id: a\n    sim: small\n    connect: [{name: a, sim: true, token: t}]\n", "sim replaces"},
		"an empty secret setting": {connectCluster + "      - {name: a, urls: ['http://c:8083'], secret_settings: ['']}\n", "secret_settings[0]: a setting name cannot be empty"},
		"a space in a setting":    {connectCluster + "      - {name: a, urls: ['http://c:8083'], secret_settings: [a.b, 'x y']}\n", "secret_settings[1]"},
		"a setting twice":         {connectCluster + "      - {name: a, urls: ['http://c:8083'], secret_settings: [source.cluster.foo, SOURCE.cluster.Foo]}\n", "secret_settings[1]"},
		"unknown field":           {connectCluster + "      - {name: a, urls: ['http://c:8083'], timeout: 5s}\n", "timeout"},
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

// secret_settings is a list of names kept as written, on each Connect cluster of a cluster.
func TestSecretSettingsAreRead(t *testing.T) {
	cfg, err := Parse([]byte(connectCluster + "      - {name: a, urls: ['http://c:8083'], secret_settings: [source.cluster.foo, My.Plugin.Key]}\n      - {name: b, urls: ['http://d:8083']}\n"))
	if err != nil {
		t.Fatal(err)
	}
	cn := cfg.Clusters[0].Connect
	if !slices.Equal(cn[0].SecretSettings, []string{"source.cluster.foo", "My.Plugin.Key"}) || len(cn[1].SecretSettings) != 0 {
		t.Errorf("secret_settings: %q, %q", cn[0].SecretSettings, cn[1].SecretSettings)
	}
}

func TestManagedIsRepositoryNoneOrEmpty(t *testing.T) {
	for _, ok := range []string{"", "repository", "none"} {
		if _, err := Parse([]byte(connectCluster + "      - {name: m, urls: ['http://c:8083'], managed: '" + ok + "'}\n")); err != nil {
			t.Errorf("managed %q: %v", ok, err)
		}
	}
	if _, err := Parse([]byte(connectCluster + "      - {name: m, urls: ['http://c:8083'], managed: gitops}\n")); err == nil || !strings.Contains(err.Error(), "managed") {
		t.Errorf("an unknown value must be refused: %v", err)
	}
}

// The internal topics of a Connect cluster are all three or none, valid names, and no topic is claimed twice.
func TestConnectInternalTopicsAreValidated(t *testing.T) {
	const a = connectCluster + "      - {name: a, urls: ['http://c:8083'], internal_topics: %s}\n"
	const b = "      - {name: b, urls: ['http://d:8083'], internal_topics: %s}\n"
	full := "{config: a-cfg, offsets: a-off, status: a-sta}"
	for name, c := range map[string]struct{ src, want string }{
		"two of three":           {strings.Replace(a, "%s", "{config: x, offsets: y}", 1), "all three or none"},
		"one of three":           {strings.Replace(a, "%s", "{status: x}", 1), "all three or none"},
		"a name with a space":    {strings.Replace(a, "%s", "{config: 'a b', offsets: y, status: z}", 1), "not a topic name"},
		"a dot":                  {strings.Replace(a, "%s", "{config: '..', offsets: y, status: z}", 1), "not a topic name"},
		"the same topic twice":   {strings.Replace(a, "%s", "{config: x, offsets: y, status: x}", 1), "already the topic of config"},
		"claimed by two Connect": {strings.Replace(a, "%s", full, 1) + strings.Replace(b, "%s", "{config: b-cfg, offsets: a-off, status: b-sta}", 1), "already declared by the Connect cluster a"},
	} {
		_, err := Parse([]byte(c.src))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
	// Three topics each, or none declared: accepted.
	ok := strings.Replace(a, "%s", full, 1) + strings.Replace(b, "%s", "{config: b-cfg, offsets: b-off, status: b-sta}", 1)
	cfg, err := Parse([]byte(ok))
	if err != nil || !cfg.Clusters[0].Connect[1].InternalTopics.Declared() {
		t.Errorf("two Connect clusters with their own topics: %v", err)
	}
	if _, err := Parse([]byte(connectCluster + "      - {name: a, urls: ['http://c:8083']}\n")); err != nil {
		t.Errorf("none declared: %v", err)
	}
}
