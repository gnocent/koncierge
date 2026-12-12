package config

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// A whole configuration as it is written today: bootstrap first, comments, the directory under auth
// with its own margin, the rest after.
func fullFile(secrets string) string {
	return `# Koncierge
server:
  listen: 127.0.0.1:8123
  data_dir: ` + secrets + `/data
  secrets_dir: ` + secrets + `

# Who gets in.
auth:
  mode: ldap
  session: {idle: 12h, max: 168h}
  super_admins: [alice]
  # The directory of the company.
  ldap:
      url: ldaps://ldap.example:636
      bind_dn: cn=koncierge,dc=example,dc=org
      bind_password_file: ` + secrets + `/ldap.pw
      user_base_dn: ou=people,dc=example,dc=org
      operator_groups:
        - "cn=ops,ou=groups,dc=example,dc=org"

# Alerts.
alerts:
  mail: {addr: 'smtp:25', from: k@x, to: [ops@x]}
teams:
  - name: payments   # the first one
    topics: ['^payments\.']

clusters:
  - id: a
    sim: small
  - id: b
    bootstrap: [b:9092]
    sasl: {mechanism: PLAIN, username: u, password_file: ` + secrets + `/b.pw}
`
}

// secretsFolder makes the folder of secrets of a test with the files that fullFile names.
func secretsFolder(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"ldap.pw", "b.pw"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("s3cret-"+f+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "data"), 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

// The keys are shared: the file keeps server and auth (without its directory), the database takes
// the sections and the directory, as written, and the two together are the file that was.
func TestSettingsKeysAreSharedBetweenFileAndDatabase(t *testing.T) {
	dir := secretsFolder(t)
	file := fullFile(dir)
	ex, err := ExtractSettings(file)
	if err != nil {
		t.Fatal(err)
	}
	text, names := ex.Text, ex.Sections
	if len(ex.HeldBack) != 0 {
		t.Errorf("held back: %+v", ex.HeldBack)
	}
	if want := []string{"auth.ldap", "alerts", "teams", "clusters"}; !reflect.DeepEqual(names, want) {
		t.Errorf("sections taken: %v, want %v", names, want)
	}
	for _, in := range []string{"url: ldaps://ldap.example:636", "# The directory of the company.", "name: payments   # the first one", "# Alerts.", "id: b"} {
		if !strings.Contains(text, in) {
			t.Errorf("%q is not in the text taken (as written)", in)
		}
	}
	for _, out := range []string{"listen:", "secrets_dir", "mode: ldap", "super_admins", "# Who gets in.", "# Koncierge"} {
		if strings.Contains(text, out) {
			t.Errorf("%q is a key of the file and is in the database text:\n%s", out, text)
		}
	}
	// A section of the file is a document on its own.
	parts, err := SplitSettings(text)
	if err != nil || len(parts) != 4 {
		t.Fatalf("split: %+v %v", parts, err)
	}
	for _, p := range parts {
		if _, err := SplitSettings(p.Text); err != nil || !strings.HasSuffix(p.Text, "\n") {
			t.Errorf("section %s alone: %v", p.Key, err)
		}
	}
	// The whole is the configuration of the file, whatever the margin of the directory was.
	want, err := Parse([]byte(file))
	if err != nil {
		t.Fatal(err)
	}
	got, merged, err := Compose(file, text, Options{ReadSecrets: true, CheckFiles: true})
	if err != nil {
		t.Fatalf("compose: %v\n%s", err, merged.Text)
	}
	if !reflect.DeepEqual(want, got) {
		t.Errorf("merged configuration differs:\nfile   %+v\nmerged %+v\n%s", want, got, merged.Text)
	}
	if got.Auth.LDAP.BindPassword != "s3cret-ldap.pw" || got.Clusters[1].SASL.Password != "s3cret-b.pw" {
		t.Errorf("secrets not read: %q %q", got.Auth.LDAP.BindPassword, got.Clusters[1].SASL.Password)
	}
	// The text of the sections is not touched by the merge, and holds no secret.
	for _, s := range []string{"s3cret-ldap.pw", "s3cret-b.pw"} {
		if strings.Contains(text, s) || strings.Contains(merged.Text, s) {
			t.Errorf("a secret read from its file is in a text: %s", s)
		}
	}
	// The spans tell where each part of the merged document came from.
	for _, sp := range merged.Spans {
		if sp.Start < 1 || sp.End < sp.Start {
			t.Errorf("span %+v", sp)
		}
	}
	if len(merged.Spans) != 6 || merged.Spans[0].Key != "server" || merged.Spans[1].Key != "auth" {
		t.Errorf("spans: %+v", merged.Spans)
	}
}

// What the file says of a section that the database holds is not read: the database is the
// authority.
func TestTheFileSectionsAreIgnoredWhenTheDatabaseHasThem(t *testing.T) {
	dir := secretsFolder(t)
	file := fullFile(dir)
	settings := "teams:\n  - name: ops\n    groups: ['^ops-']\nclusters:\n  - id: only\n    sim: small\n"
	cfg, _, err := Compose(file, settings, Options{CheckFiles: true})
	// The directory of the file is not in the settings: mode ldap has none, and the check says so.
	if err == nil || !strings.Contains(err.Error(), "auth.ldap") {
		t.Fatalf("mode ldap without a directory: %v", err)
	}
	local := strings.Replace(file, "mode: ldap", "mode: local", 1)
	cfg, merged, err := Compose(local, settings, Options{CheckFiles: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Clusters) != 1 || cfg.Clusters[0].ID != "only" || len(cfg.Teams) != 1 || cfg.Teams[0].Name != "ops" {
		t.Errorf("the file's sections were read: %d clusters, teams %+v", len(cfg.Clusters), cfg.Teams)
	}
	if cfg.Auth.LDAP.URL != "" {
		t.Errorf("the file's directory was read: %+v", cfg.Auth.LDAP)
	}
	// Merge tells which sections of the file are in that case.
	if want := []string{"auth.ldap", "alerts", "teams", "clusters"}; !reflect.DeepEqual(merged.Ignored, want) || len(merged.KeptInFile) != 0 {
		t.Errorf("sections of the file that the database ignores: %v, kept: %v", merged.Ignored, merged.KeptInFile)
	}
}

func TestTheDirectoryOfTheSettingsIsPlacedInAuth(t *testing.T) {
	ldap := "auth:\n  ldap:\n    url: ldaps://l:636\n    bind_dn: cn=b\n    bind_password_file: /s/x\n    user_base_dn: dc=x\n    operator_groups: [\"cn=o\"]\n"
	for name, file := range map[string]string{
		"auth with keys, margin of 4":   "auth:\n    mode: ldap\n    session: {idle: 1h, max: 2h}\n",
		"auth with keys, no session":    "auth:\n  mode: ldap\n",
		"auth empty":                    "auth:\n# nothing\nserver:\n  listen: 127.0.0.1:1\n",
		"no auth at all":                "server:\n  listen: 127.0.0.1:1\n",
		"auth with the old directory":   "auth:\n  mode: ldap\n  ldap: {url: ldap://old, bind_dn: x, bind_password: y, user_base_dn: z}\n",
		"auth, directory in the middle": "auth:\n  session: {idle: 1h, max: 2h}\n  ldap:\n    url: ldap://old\n    bind_dn: x\n  mode: ldap\n",
	} {
		m, err := Merge(file, ldap)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		var got struct {
			Auth struct {
				Mode string         `yaml:"mode"`
				LDAP map[string]any `yaml:"ldap"`
			} `yaml:"auth"`
		}
		if err := yaml.Unmarshal([]byte(m.Text), &got); err != nil {
			t.Errorf("%s: the merged text is not valid: %v\n%s", name, err, m.Text)
			continue
		}
		if got.Auth.LDAP["url"] != "ldaps://l:636" {
			t.Errorf("%s: directory %v\n%s", name, got.Auth.LDAP, m.Text)
		}
		if strings.Contains(m.Text, "ldap://old") {
			t.Errorf("%s: the directory of the file was kept:\n%s", name, m.Text)
		}
	}
	// A flow auth cannot receive it.
	if _, err := Merge("auth: {mode: ldap}\n", ldap); err == nil || !strings.Contains(err.Error(), "block") {
		t.Errorf("flow auth: %v", err)
	}
	if _, err := Merge("auth: {mode: ldap}\n", "teams: []\n"); err != nil {
		t.Errorf("flow auth without a directory in the settings: %v", err)
	}
}

func TestTheSettingsHoldNothingOfTheFile(t *testing.T) {
	for name, c := range map[string]struct{ src, want string }{
		"server":         {"server:\n  listen: 127.0.0.1:1\n", "server is in the configuration file"},
		"auth mode":      {"auth:\n  mode: local\n", "only ldap"},
		"auth with both": {"auth:\n  mode: local\n  ldap: {url: x}\n", "only ldap"},
		"auth flow":      {"auth: {ldap: {url: x}}\n", "block"},
		"unknown":        {"nothing: 1\n", `"nothing" is not a section`},
		"twice":          {"teams: []\nteams: []\n", "twice"},
		"two documents":  {"teams: []\n---\nclusters: []\n", "more than one"},
		"a list":         {"- a\n", "mapping"},
		"flow document":  {"{teams: []}\n", "block"},
		"anchor":         {"teams: &t []\n", "anchors and aliases"},
		"alias":          {"clusters:\n  - &c {id: a, sim: small}\n  - *c\n", "anchors and aliases"},
		"alias in ldap":  {"auth:\n  ldap:\n    url: &u x\n    ca: *u\n", "anchors and aliases"},
		"invalid yaml":   {"teams: [\n", "yaml"},
		"not text":       {"teams: \xff\n", "UTF-8"},
		"over one MiB":   {"teams:\n  - name: " + strings.Repeat("x", MaxSettingsBytes) + "\n", "at most"},
	} {
		if _, err := SplitSettings(c.src); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want one with %q", name, err, c.want)
		}
	}
	if parts, err := SplitSettings(""); err != nil || len(parts) != 0 {
		t.Errorf("empty settings: %v %v", parts, err)
	}
	if parts, err := SplitSettings("# only a comment\n"); err != nil || len(parts) != 0 {
		t.Errorf("comment only: %v %v", parts, err)
	}
	// A bomb of aliases is not even parsed into values: it is refused as soon as it has an alias.
	bomb := "clusters:\n  - &a [x, x, x, x, x, x, x, x, x]\n"
	for i := 0; i < 8; i++ {
		bomb += "  - &" + string(rune('b'+i)) + " [*a, *a, *a, *a, *a, *a, *a, *a, *a]\n"
	}
	if _, err := SplitSettings(bomb); err == nil || !strings.Contains(err.Error(), "anchors and aliases") {
		t.Errorf("alias bomb: %v", err)
	}
	// The file keeps its own anchors, in its bootstrap part.
	if _, err := Merge("server: &s {listen: 127.0.0.1:1}\nauth: {mode: none}\n", "teams: []\n"); err != nil {
		t.Errorf("anchor in the bootstrap sections of the file: %v", err)
	}
	// And a file of the old kind cannot be taken when its sections have them.
	if _, err := ExtractSettings("clusters:\n  - &c {id: a, sim: small}\n  - *c\n"); err == nil {
		t.Error("anchors in the sections of the file were taken")
	}
	if _, err := ExtractSettings("typo: 1\n"); err == nil || !strings.Contains(err.Error(), "typo") {
		t.Errorf("unknown key in the file: %v", err)
	}
}

func TestReplaceSection(t *testing.T) {
	base := "# teams\nteams:\n  - {name: a, topics: ['^a']}\n\nclusters:\n  - {id: a, sim: small}\n"
	got, err := ReplaceSection(base, "teams", "teams:\n  - {name: b, topics: ['^b']}\n")
	if err != nil {
		t.Fatal(err)
	}
	if want := "teams:\n  - {name: b, topics: ['^b']}\nclusters:\n  - {id: a, sim: small}\n"; got != want {
		t.Errorf("replace:\n%q\nwant\n%q", got, want)
	}
	got, err = ReplaceSection(base, "export", "export:\n  interval: 1m\n")
	if err != nil || !strings.HasSuffix(got, "export:\n  interval: 1m\n") || !strings.HasPrefix(got, base) {
		t.Errorf("add: %q %v", got, err)
	}
	got, err = ReplaceSection(base, "teams", "")
	if err != nil || strings.Contains(got, "teams") || !strings.Contains(got, "clusters:") {
		t.Errorf("remove: %q %v", got, err)
	}
	got, err = ReplaceSection("", "auth.ldap", "auth:\n  ldap:\n    url: x\n")
	if err != nil || got != "auth:\n  ldap:\n    url: x\n" {
		t.Errorf("directory: %q %v", got, err)
	}
	for name, c := range map[string]struct{ key, text string }{
		"other key":    {"teams", "clusters: []\n"},
		"two sections": {"teams", "teams: []\nclusters: []\n"},
		"bootstrap":    {"server", "server: {}\n"},
		"unknown":      {"nothing", "nothing: 1\n"},
		"mode as ldap": {"auth.ldap", "auth:\n  mode: local\n"},
		"invalid":      {"teams", "teams: [\n"},
	} {
		if _, err := ReplaceSection(base, c.key, c.text); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// What a save is checked with is the whole document: a rule that names a cluster that the
// settings do not have is refused, with the analysis of the file.
func TestTheMergedDocumentIsValidatedAsAWhole(t *testing.T) {
	file := "auth:\n  mode: local\n"
	if err := Validate(file, "clusters:\n  - {id: a, sim: small}\nalerts:\n  rules:\n    - {name: r, metric: broker.network_idle, op: '<', value: 1, clusters: [zz]}\n", ""); err == nil {
		t.Error("a rule naming an unknown cluster was accepted")
	} else if !strings.Contains(err.Error(), "zz") {
		t.Errorf("the error does not name the cluster: %v", err)
	}
	if err := Validate(file, "clusters:\n  - {id: a, sim: small}\n  - {id: a, sim: small}\n", ""); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Errorf("duplicate cluster: %v", err)
	}
	if err := Validate(file, "clusters:\n  - {id: a, simm: small}\n", ""); err == nil {
		t.Error("an unknown field was accepted")
	}
	if err := Validate(file, "clusters:\n  - {id: a, sim: small}\n", ""); err != nil {
		t.Errorf("valid settings: %v", err)
	}
	// The directory is checked with auth.mode, which is in the file.
	if err := Validate("auth:\n  mode: ldap\n", "", ""); err == nil {
		t.Error("mode ldap without a directory was accepted")
	}
	// The files of secrets are not opened.
	dir := secretsFolder(t)
	missing := "clusters:\n  - {id: b, bootstrap: ['b:1'], sasl: {mechanism: PLAIN, username: u, password_file: " + dir + "/nope.pw}}\n"
	withDir := "server:\n  secrets_dir: " + dir + "\n"
	if err := Validate(withDir, missing, ""); err != nil {
		t.Errorf("a file that is not there, checked without reading: %v", err)
	}
	if _, _, err := Compose(withDir, missing, Options{ReadSecrets: true, CheckFiles: true}); err == nil || !strings.Contains(err.Error(), "nope.pw") {
		t.Errorf("a file that is not there, read: %v", err)
	}
}

// A file of a section of the database is refused out of server.secrets_dir, whatever the way there
// is to say it, and a secret written in a section is refused too.
func TestSettingsFilesStayInTheSecretsFolder(t *testing.T) {
	dir := secretsFolder(t)
	outside, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "passwd"), []byte("root"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Links: one to a file, one to a folder, one that leads nowhere, one that stays inside.
	for name, target := range map[string]string{"file-link": filepath.Join(outside, "passwd"), "dir-link": outside, "dangling": filepath.Join(outside, "gone"), "inside": filepath.Join(dir, "b.pw")} {
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	file := "server:\n  secrets_dir: " + dir + "\n"
	cluster := func(path string) string {
		return "clusters:\n  - {id: b, bootstrap: ['b:1'], sasl: {mechanism: PLAIN, username: u, password_file: '" + path + "'}}\n"
	}
	for name, path := range map[string]string{
		"elsewhere":           "/etc/passwd",
		"parent":              dir + "/../" + filepath.Base(outside) + "/passwd",
		"dotdot out and back": dir + "/data/../../" + filepath.Base(outside) + "/passwd",
		"the folder itself":   dir,
		"a sibling by prefix": dir + "-other/x",
		"link to a file":      dir + "/file-link",
		"through a link":      dir + "/dir-link/passwd",
		"through a link, new": dir + "/dir-link/new.pw",
		"dangling link":       dir + "/dangling",
		"relative":            "b.pw",
		"relative dotdot":     "../b.pw",
	} {
		err := Validate(file, cluster(path), "")
		if err == nil || !strings.Contains(err.Error(), "password_file") {
			t.Errorf("%s: %q accepted or wrong error: %v", name, path, err)
		}
	}
	for name, path := range map[string]string{
		"in the folder":      dir + "/b.pw",
		"not yet there":      dir + "/new/deeper.pw",
		"dotdot inside":      dir + "/data/../b.pw",
		"unclean":            dir + "//./b.pw",
		"link that stays in": dir + "/inside",
	} {
		if err := Validate(file, cluster(path), ""); err != nil {
			t.Errorf("%s: %q refused: %v", name, path, err)
		}
	}
	// The other places of a file: the directory, the export, the assistant, the masking key, the
	// header files, the certificates of a cluster.
	for name, section := range map[string]string{
		"ldap bind":      "auth:\n  ldap:\n    url: ldaps://l:636\n    bind_dn: cn=b\n    bind_password_file: /etc/passwd\n    user_base_dn: dc=x\n    operator_groups: [x]\n",
		"ldap ca":        "auth:\n  ldap:\n    url: ldaps://l:636\n    ca_file: /etc/passwd\n    bind_dn: cn=b\n    bind_password_file: " + dir + "/b.pw\n    user_base_dn: dc=x\n    operator_groups: [x]\n",
		"assistant":      "assistant: {url: 'https://a/v1', model: m, api_key_file: /etc/passwd}\n",
		"export otlp":    "export:\n  otlp:\n    url: https://c:4318\n    header_files: {Authorization: /etc/passwd}\n",
		"export ca":      "export:\n  otlp: {url: 'https://c:4318', ca_file: /etc/passwd}\n",
		"export elastic": "export:\n  elastic: {urls: ['https://e:9200'], api_key_file: /etc/passwd}\n",
		"masking key":    "masking:\n  hash_key_file: /etc/passwd\n",
		"mail":           "alerts:\n  mail: {addr: 'smtp:25', from: k@x, to: [a@x], username: u, password_file: /etc/passwd}\n",
		"cluster tls":    "clusters:\n  - {id: b, bootstrap: ['b:1'], tls: {enabled: true, cert_file: " + dir + "/b.pw, key_file: /etc/passwd}}\n",
		"controller":     "clusters:\n  - {id: b, bootstrap: ['b:1'], controller: {addresses: ['c:1'], sasl: {mechanism: PLAIN, username: u, password_file: /etc/passwd}}}\n",
	} {
		if err := Validate(file, section, ""); err == nil || !strings.Contains(err.Error(), "/etc/passwd") {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Without a folder declared no file is accepted, and the file of the bootstrap stays free.
	if err := Validate("", cluster(dir+"/b.pw"), ""); err == nil || !strings.Contains(err.Error(), "secrets_dir is not set") {
		t.Errorf("no secrets_dir: %v", err)
	}
	free := "server:\n  tls: {cert_file: /anywhere/s.crt, key_file: /anywhere/s.key}\n"
	if err := Validate(free, "teams: []\n", ""); err != nil {
		t.Errorf("the certificate of the server, in the file: %v", err)
	}
	// The migration of a file brings the paths as they were written.
	if _, _, err := Compose("", cluster("/etc/passwd"), Options{}); err != nil {
		t.Errorf("without the check of the folder: %v", err)
	}
	// A secret written in a section is not kept either, in any case.
	for name, section := range map[string]string{
		"cluster password": "clusters:\n  - {id: b, bootstrap: ['b:1'], sasl: {mechanism: PLAIN, username: u, password: hunter2}}\n",
		"api key":          "assistant: {url: 'https://a/v1', model: m, api_key: hunter2}\n",
		"ldap":             "auth:\n  ldap:\n    url: ldaps://l:636\n    bind_dn: cn=b\n    bind_password: hunter2\n    user_base_dn: dc=x\n    operator_groups: [x]\n",
		"elastic":          "export:\n  elastic: {urls: ['https://e:9200'], username: u, password: hunter2}\n",
		"connect token":    "clusters:\n  - {id: b, bootstrap: ['b:1'], connect: [{name: c, urls: ['https://c'], token: hunter2}]}\n",
	} {
		for _, o := range []Options{{}, {CheckFiles: true}} {
			_, _, err := Compose(file, section, o)
			if err == nil || !strings.Contains(err.Error(), "a secret cannot be written") || strings.Contains(err.Error(), "hunter2") {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
}

func TestDataDirIsReadFromTheFile(t *testing.T) {
	if d, err := DataDir("server:\n  data_dir: /var/k\nclusters: [{id: a, sim: small}]\n"); err != nil || d != "/var/k" {
		t.Errorf("data_dir: %q %v", d, err)
	}
	if d, err := DataDir("auth: {mode: none}\n"); err != nil || d != "data" {
		t.Errorf("default: %q %v", d, err)
	}
	if _, err := DataDir("server: [\n"); err == nil {
		t.Error("broken file")
	}
}

// A section that writes a secret inline cannot go to the database: it stays in the file, and the
// others are taken.
func TestASectionWithAnInlineSecretStaysInTheFile(t *testing.T) {
	file := `server: {secrets_dir: ` + t.TempDir() + `}
auth: {mode: local}
alerts:
  mail: {addr: 'smtp:25', from: k@x, to: [ops@x], username: u, password: hunter2}
teams:
  - {name: payments, topics: ['^p']}
clusters:
  - {id: a, sim: small}
`
	ex, err := ExtractSettings(file)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(ex.Sections, []string{"teams", "clusters"}) || len(ex.HeldBack) != 1 || ex.HeldBack[0].Section != "alerts" ||
		!reflect.DeepEqual(ex.HeldBack[0].Fields, []string{"alerts.mail.password"}) {
		t.Fatalf("extraction: %+v", ex)
	}
	if strings.Contains(ex.Text, "hunter2") || strings.Contains(ex.Text, "alerts") {
		t.Errorf("the section with a secret is in the text taken:\n%s", ex.Text)
	}
	if !reflect.DeepEqual(ex.Ignored, []string{"server", "auth"}) {
		t.Errorf("ignored keys: %v", ex.Ignored)
	}
	cfg, m, err := Compose(file, ex.Text, Options{ReadSecrets: true})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Alerts.Mail.Password != "hunter2" || len(cfg.Teams) != 1 || len(cfg.Clusters) != 1 {
		t.Errorf("configuration: %+v", cfg.Alerts.Mail)
	}
	if !reflect.DeepEqual(m.KeptInFile, []string{"alerts"}) || !reflect.DeepEqual(m.Ignored, []string{"teams", "clusters"}) {
		t.Errorf("kept %v, ignored %v", m.KeptInFile, m.Ignored)
	}
	// Saved in the database, the same section is an error, which is not about the file's.
	if _, _, err := Compose(file, ex.Text+"alerts:\n  mail: {addr: 'smtp:25', from: k@x, to: [a@x], username: u, password: hunter2}\n", Options{}); err == nil ||
		!strings.Contains(err.Error(), "alerts.mail.password: a secret cannot be written") || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("saving a secret: %v", err)
	}
	// When the database has the section, the file's is ignored, secret or not.
	_, m, err = Compose(file, "alerts:\n  mail: {addr: 'smtp:25', from: k@x, to: [b@x]}\n", Options{})
	if err != nil || len(m.KeptInFile) != 0 || m.Ignored[0] != "alerts" || strings.Contains(m.Text, "hunter2") {
		t.Errorf("database wins: %+v %v", m, err)
	}
	// Without any version, a file that keeps all its sections is the configuration as it is.
	whole, _, err := Compose(file, "", Options{ReadSecrets: true})
	if err != nil || len(whole.Teams) != 0 || whole.Alerts.Mail.Password != "hunter2" {
		t.Errorf("held back only: %v", err)
	}
}

// The fields of the headers are secrets too, and so is the directory's password.
func TestInlineSecretsAreFoundByTheShapeOfTheConfiguration(t *testing.T) {
	for section, want := range map[string]string{
		"export:\n  otlp: {url: 'http://c:4318', headers: {X-Key: v}}\n":                                                   "export.otlp.headers",
		"export:\n  elastic: {urls: ['http://e'], api_key: k}\n":                                                           "export.elastic.api_key",
		"assistant: {url: 'http://a', model: m, models: [{name: n, url: 'http://m', api_key: k}]}\n":                       "assistant.models[0].api_key",
		"clusters:\n  - {id: a, bootstrap: ['a:1'], tls: {enabled: true, keystore_password: p, keystore_file: /k}}\n":      "clusters[0].tls.keystore_password",
		"clusters:\n  - {id: a, bootstrap: ['a:1'], schema_registry: {urls: ['http://s'], token: t}}\n":                    "clusters[0].schema_registry.token",
		"clusters:\n  - {id: a, bootstrap: ['a:1'], connect: [{name: c, urls: ['http://c'], password: p, username: u}]}\n": "clusters[0].connect[0].password",
		"auth:\n  ldap: {url: 'ldap://l', bind_dn: x, bind_password: p, user_base_dn: y, operator_groups: [z]}\n":          "auth.ldap.bind_password",
	} {
		got := inlineSecrets(sectionKey(section), section)
		if len(got) != 1 || got[0] != want {
			t.Errorf("%s: found %v, want %s", section, got, want)
		}
	}
	if got := inlineSecrets("clusters", "clusters:\n  - {id: a, bootstrap: ['a:1'], sasl: {mechanism: PLAIN, username: u, password_file: /s/p}}\n"); len(got) != 0 {
		t.Errorf("a file is not a secret: %v", got)
	}
}

func sectionKey(text string) string {
	k, _, _ := strings.Cut(text, ":")
	if k == "auth" {
		return "auth.ldap"
	}
	return k
}

// The classification of the fields is by shape: this fails when a field is added that looks like a
// secret or a file and that nothing treats as one, so that the rule is decided for it.
func TestEveryFieldThatLooksLikeASecretOrAFileIsTreatedAsOne(t *testing.T) {
	looks := regexp.MustCompile(`(?i)pass|secret|token|key|cred|header|cert|file|path|dir|store|bearer`)
	// What is not a secret or a file, whatever its name says.
	known := map[string]string{
		"certificates":    "the alerts on the expiry of the certificates",
		"logdir_interval": "a period",
		"path":            "the HTTP path where an agent serves",
		"secret_settings": "names of the settings of a connector to hide",
	}
	var files, secrets []string
	seen := map[reflect.Type]bool{}
	var walk func(typ reflect.Type, at string)
	walk = func(typ reflect.Type, at string) {
		for typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice || typ.Kind() == reflect.Map {
			typ = typ.Elem()
		}
		if typ.Kind() != reflect.Struct || seen[typ] {
			return
		}
		seen[typ] = true
		tags := structTags(typ)
		for i := 0; i < typ.NumField(); i++ {
			f := typ.Field(i)
			name, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
			switch classify(f, tags) {
			case fileField, filesField:
				files = append(files, at+"."+name)
			case secretField:
				secrets = append(secrets, at+"."+name)
			default:
				if name != "" && name != "-" && looks.MatchString(name) && known[name] == "" {
					t.Errorf("%s.%s (%s) looks like a secret or a file and is not treated as one: add its _file twin, or say in this test why it is neither", at, name, f.Type)
				}
				walk(f.Type, at+"."+name)
			}
		}
	}
	for _, s := range (&Config{}).sectionValues() {
		walk(s.v.Type(), s.key)
	}
	for _, want := range []string{"clusters.sasl.password_file", "clusters.tls.keystore_file", "export.otlp.header_files", "auth.ldap.ca_file", "masking.hash_key_file"} {
		found := false
		for _, f := range files {
			found = found || strings.HasSuffix(f, strings.TrimPrefix(want, "clusters."))
		}
		if !found {
			t.Errorf("%s is not a file field (found %v)", want, files)
		}
	}
	for _, want := range []string{"auth.ldap.bind_password", "export.otlp.headers", "export.elastic.api_key", "clusters.sasl.password"} {
		found := false
		for _, f := range secrets {
			found = found || strings.HasSuffix(f, strings.TrimPrefix(want, "clusters."))
		}
		if !found {
			t.Errorf("%s is not a secret field (found %v)", want, secrets)
		}
	}
}

// A pair (key, path) of the version before is accepted as it is; a new one, a changed one, one
// moved to another key must be under server.secrets_dir.
func TestFilesOfThePreviousVersionAreAcceptedAsTheyAre(t *testing.T) {
	dir := secretsFolder(t)
	cluster := func(id, path string) string {
		return "  - {id: " + id + ", bootstrap: ['" + id + ":1'], sasl: {mechanism: PLAIN, username: u, password_file: '" + path + "'}}\n"
	}
	prev := "clusters:\n" + cluster("a", "/etc/old-a.pw") + cluster("b", "/etc/old-b.pw")
	fileWith := "server:\n  secrets_dir: " + dir + "\n"
	for name, c := range map[string]struct {
		file, cur string
		ok        bool
	}{
		"unchanged":                    {fileWith, prev, true},
		"unchanged without folder":     {"", prev, true},
		"another cluster added before": {fileWith, "clusters:\n" + cluster("z", dir+"/b.pw") + cluster("a", "/etc/old-a.pw") + cluster("b", "/etc/old-b.pw"), true},
		"changed":                      {fileWith, "clusters:\n" + cluster("a", "/etc/passwd") + cluster("b", "/etc/old-b.pw"), false},
		"changed, under the folder":    {fileWith, "clusters:\n" + cluster("a", dir+"/b.pw") + cluster("b", "/etc/old-b.pw"), true},
		"moved to another cluster":     {fileWith, "clusters:\n" + cluster("a", "/etc/old-b.pw") + cluster("b", "/etc/old-b.pw"), false},
		"new cluster, old path":        {fileWith, prev + cluster("c", "/etc/old-a.pw"), false},
		"renamed cluster":              {fileWith, "clusters:\n" + cluster("a2", "/etc/old-a.pw") + cluster("b", "/etc/old-b.pw"), false},
		"new, no folder":               {"", prev + cluster("c", dir+"/b.pw"), false},
	} {
		err := Validate(c.file, c.cur, prev)
		if (err == nil) != c.ok {
			t.Errorf("%s: %v, want ok=%v", name, err, c.ok)
		}
	}
	// Without a previous version everything is new.
	if err := Validate(fileWith, prev, ""); err == nil {
		t.Error("a first version outside the folder was accepted")
	}
	// A folder, a device and the like are not files of secrets.
	if err := Validate(fileWith, "clusters:\n"+cluster("a", dir+"/data"), ""); err == nil || !strings.Contains(err.Error(), "regular file") {
		t.Errorf("a folder as a file: %v", err)
	}
}

// An error comes with its place in the text of the section that holds it.
func TestErrorsAreLocatedInTheTextOfTheirSection(t *testing.T) {
	local := "# comment\nserver:\n  listen: 127.0.0.1:1\nauth:\n  mode: local\n  session: {idle: 12h, max: 168h}\n"
	ldapFile := strings.Replace(local, "mode: local", "mode: ldap", 1)
	clusters := "clusters:\n  - {id: a, sim: small}\n  - id: b\n"
	for name, c := range map[string]struct {
		file, settings, section string
		line                    int
		fromFile                bool
	}{
		"in a cluster":           {local, "# first\n" + clusters, "clusters", 4, false},
		"a key the types lack":   {local, "clusters:\n  - {id: a, sim: small}\n  - {id: b,\n    simm: x}\n", "clusters", 4, false},
		"a field of the section": {local, "teams:\n  - topics: ['^a']\n", "teams", 2, false},
		"in the directory":       {ldapFile, "# the directory\nauth:\n  # url\n  ldap:\n    url: ldaps://l:636\n    user_base_dn: dc=x\n    operator_groups: [x]\n", "auth.ldap", 4, false},
		"in the file":            {"server:\n  secrets_dir: relative\n", "teams: []\n", "server", 2, true},
	} {
		_, _, err := Compose(c.file, c.settings, Options{})
		var loc *Located
		if !errors.As(err, &loc) {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if loc.Section != c.section || loc.Line != c.line || loc.FromFile != c.fromFile {
			t.Errorf("%s: %q at %s line %d (file %v), want %s line %d (file %v)", name, loc.Msg, loc.Section, loc.Line, loc.FromFile, c.section, c.line, c.fromFile)
		}
	}
	// The error is the one of the analysis, as it was.
	_, _, err := Compose(local, clusters, Options{})
	if err == nil || !strings.HasPrefix(err.Error(), "clusters[1]") {
		t.Errorf("message: %v", err)
	}
}

func TestChangedSections(t *testing.T) {
	a := "teams:\n  - {name: a, topics: ['^a']}\nclusters:\n  - {id: a, sim: small}\n"
	b := "clusters:\n  - {id: a, sim: small}\nmasking: {}\nteams:\n  - {name: a, topics: ['^b']}\n"
	got, err := ChangedSections(a, b)
	if err != nil || !reflect.DeepEqual(got, []string{"teams", "masking"}) {
		t.Errorf("changed: %v %v", got, err)
	}
	if got, _ := ChangedSections(a, a); len(got) != 0 {
		t.Errorf("same: %v", got)
	}
}
