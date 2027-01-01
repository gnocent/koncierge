package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseDefaults(t *testing.T) {
	cfg, err := Parse([]byte("clusters:\n  - id: banc\n    bootstrap: [localhost:29092]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.Listen != "127.0.0.1:8090" || cfg.Server.DataDir != "data" {
		t.Errorf("server defaults: %+v", cfg.Server)
	}
	if cfg.Auth.Mode != "none" || cfg.Auth.Session.Idle != 12*time.Hour || cfg.Auth.Session.Max != 7*24*time.Hour {
		t.Errorf("auth defaults: %+v", cfg.Auth)
	}
	if cfg.Auth.LDAP.UserFilter != "(uid=%s)" || cfg.Auth.LDAP.UserAttribute != "uid" || cfg.Auth.LDAP.GroupMemberAttribute != "member" {
		t.Errorf("ldap defaults: %+v", cfg.Auth.LDAP)
	}
	cl := cfg.Clusters[0]
	if cl.Name != "banc" || cl.ClientID != "koncierge" || !cl.MessagesEnabled() {
		t.Errorf("cluster defaults: %+v", cl)
	}
	if cl.Collect.TopologyInterval != 30*time.Second || cl.Collect.OffsetsInterval != 15*time.Second {
		t.Errorf("collect defaults: %+v", cl.Collect)
	}
	if cl.Retention.Fine != 3*time.Hour || cl.Retention.Coarse != 72*time.Hour || cl.Retention.Aggregates != 360*time.Hour || cl.Retention.Topology != 360*time.Hour {
		t.Errorf("retention defaults: %+v", cl.Retention)
	}
	if g := cl.Actions.Guardrails; g != (Guardrails{MaxPartitions: 1000, MaxReplication: 5, MinThrottle: 10, MaxThrottle: 500}) {
		t.Errorf("guardrails defaults: %+v", g)
	}
}

func TestGuardrails(t *testing.T) {
	src := "clusters:\n  - id: a\n    bootstrap: [a]\n    actions:\n      enabled: true\n      guardrails: {max_partitions: 200, max_replication: 4, min_throttle_mib: 0.5, max_throttle_mib: 80, strict: true}\n"
	cfg, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if g := cfg.Clusters[0].Actions.Guardrails; g != (Guardrails{MaxPartitions: 200, MaxReplication: 4, MinThrottle: 0.5, MaxThrottle: 80, Strict: true}) {
		t.Errorf("guardrails: %+v", g)
	}
	// A bound left out keeps its default, the others stay.
	cfg, err = Parse([]byte("clusters:\n  - id: a\n    bootstrap: [a]\n    actions: {guardrails: {max_throttle_mib: 1000}}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if g := cfg.Clusters[0].Actions.Guardrails; g.MaxThrottle != 1000 || g.MinThrottle != 10 || g.MaxPartitions != 1000 || g.Strict {
		t.Errorf("partial guardrails: %+v", g)
	}
}

func TestParseEmpty(t *testing.T) {
	cfg, err := Parse(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Clusters) != 0 || cfg.Auth.Mode != "none" {
		t.Errorf("empty config: %+v", cfg)
	}
}

func TestParseErrors(t *testing.T) {
	cases := map[string]string{
		"unknown field":              "server:\n  port: 1\n",
		"bad id":                     "clusters:\n  - id: Banc\n    bootstrap: [a]\n",
		"duplicate id":               "clusters:\n  - id: a\n    bootstrap: [a]\n  - id: a\n    bootstrap: [a]\n",
		"no bootstrap":               "clusters:\n  - id: a\n",
		"bad mechanism":              "clusters:\n  - id: a\n    bootstrap: [a]\n    sasl: {mechanism: GSSAPI}\n",
		"sasl no user":               "clusters:\n  - id: a\n    bootstrap: [a]\n    sasl: {mechanism: PLAIN}\n",
		"bad auth mode":              "auth:\n  mode: saml\n",
		"ldap no url":                "auth:\n  mode: ldap\n",
		"ldap no groups":             "auth:\n  mode: ldap\n  ldap: {url: ldap://x, user_base_dn: dc=x}\n",
		"ldap bad attr":              "auth:\n  mode: ldap\n  ldap: {url: ldap://x, user_base_dn: dc=x, user_attribute: 'uid)(x', reader_groups: [cn=r]}\n",
		"bad pattern":                "clusters:\n  - id: a\n    bootstrap: [a]\n    hosts: {pattern: '('}\n",
		"aggregates too long":        "clusters:\n  - id: a\n    bootstrap: [a]\n    retention: {aggregates: 720h}\n",
		"replay without sim":         "clusters:\n  - id: a\n    bootstrap: [a]\n    sim_replay: 15m\n",
		"slow replay":                "clusters:\n  - id: a\n    sim: demo\n    sim_replay: 15m\n    sim_speed: 1\n",
		"fetch delay no sim":         "clusters:\n  - id: a\n    bootstrap: [a]\n    sim_fetch_delay: 100ms\n",
		"fetch delay negative":       "clusters:\n  - id: a\n    sim: small\n    sim_fetch_delay: -1s\n",
		"family regexp":              "clusters:\n  - id: a\n    bootstrap: [a]\n    families: {rules: [{match: '(', name: x}]}\n",
		"family no name":             "clusters:\n  - id: a\n    bootstrap: [a]\n    families: {rules: [{match: 'x'}]}\n",
		"short interval":             "clusters:\n  - id: a\n    bootstrap: [a]\n    collect: {offsets_interval: 10ms}\n",
		"short config":               "clusters:\n  - id: a\n    bootstrap: [a]\n    collect: {config_interval: 10ms}\n",
		"cert without key":           "clusters:\n  - id: a\n    bootstrap: [a]\n    tls: {enabled: true, cert_file: c}\n",
		"guardrail negative":         "clusters:\n  - id: a\n    bootstrap: [a]\n    actions: {guardrails: {max_partitions: -1}}\n",
		"throttle inverted":          "clusters:\n  - id: a\n    bootstrap: [a]\n    actions: {guardrails: {min_throttle_mib: 100, max_throttle_mib: 50}}\n",
		"guardrail unknown":          "clusters:\n  - id: a\n    bootstrap: [a]\n    actions: {guardrails: {max_topics: 3}}\n",
		"assistant bad url":          "assistant:\n  url: openrouter.ai\n  model: m\n",
		"assistant no model":         "assistant:\n  url: https://x/v1\n",
		"assistant no url":           "assistant:\n  model: m\n",
		"transcription no assistant": "assistant:\n  transcription: {url: https://x/v1, model: w}\n",
		"transcription bad url":      "assistant:\n  url: https://x/v1\n  model: m\n  transcription: {url: x/v1, model: w}\n",
		"transcription no model":     "assistant:\n  url: https://x/v1\n  model: m\n  transcription: {url: https://x/v1}\n",
		"transcription no url":       "assistant:\n  url: https://x/v1\n  model: m\n  transcription: {model: w}\n",
		"speech no assistant":        "assistant:\n  speech: {url: https://x/v1, model: t, voice: v}\n",
		"speech bad url":             "assistant:\n  url: https://x/v1\n  model: m\n  speech: {url: x/v1, model: t, voice: v}\n",
		"speech no model":            "assistant:\n  url: https://x/v1\n  model: m\n  speech: {url: https://x/v1, voice: v}\n",
		"speech no voice":            "assistant:\n  url: https://x/v1\n  model: m\n  speech: {url: https://x/v1, model: t}\n",
		"speech no url":              "assistant:\n  url: https://x/v1\n  model: m\n  speech: {voice: v}\n",
		"speech voices bad language": "assistant:\n  url: https://x/v1\n  model: m\n  speech: {url: https://x/v1, model: t, voice: v, voices: {de: w}}\n",
		"speech voices empty":        "assistant:\n  url: https://x/v1\n  model: m\n  speech: {url: https://x/v1, model: t, voice: v, voices: {en: \"\"}}\n",
		"speech voices no url":       "assistant:\n  url: https://x/v1\n  model: m\n  speech: {voices: {en: w}}\n",
		"transcription language":     "assistant:\n  url: https://x/v1\n  model: m\n  transcription: {url: https://x/v1, model: w, language: de}\n",
	}
	for name, src := range cases {
		if _, err := Parse([]byte(src)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestSpeechVoices(t *testing.T) {
	cfg, err := Parse([]byte("assistant:\n  url: https://x/v1\n  model: m\n  speech: {url: https://s/v1, model: t, voice: v, voices: {en: w}}\n"))
	if err != nil || cfg.Assistant.Speech.Voices["en"] != "w" || cfg.Assistant.Speech.Voice != "v" {
		t.Errorf("voices: %v %+v", err, cfg.Assistant.Speech)
	}
}

func TestSecrets(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "pw"), []byte("s3cret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pw := filepath.ToSlash(filepath.Join(dir, "pw"))
	src := "clusters:\n  - id: a\n    bootstrap: [a]\n    sasl: {mechanism: PLAIN, username: u, password_file: " + pw + "}\n"
	cfg, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Clusters[0].SASL.Password != "s3cret" {
		t.Errorf("password = %q", cfg.Clusters[0].SASL.Password)
	}
	both := strings.Replace(src, "password_file: "+pw, "password: x, password_file: "+pw, 1)
	if _, err := Parse([]byte(both)); err == nil {
		t.Error("expected an error when value and file are both set")
	}
}

func TestAssistantDictation(t *testing.T) {
	cfg, err := Parse([]byte("assistant:\n  url: https://x/v1\n  model: m\n  transcription: {url: https://x/v1, model: w, language: fr}\n"))
	if err != nil || !cfg.Assistant.Dictation() {
		t.Fatalf("dictation: %v %+v", err, cfg.Assistant)
	}
	cfg, err = Parse([]byte("assistant:\n  url: https://x/v1\n  model: m\n"))
	if err != nil || cfg.Assistant.Dictation() {
		t.Errorf("dictation must be off without transcription: %v", err)
	}
}

func TestAssistant(t *testing.T) {
	cfg, err := Parse(nil)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Assistant.MCP || cfg.Assistant.Panel() {
		t.Errorf("the assistant must be off by default: %+v", cfg.Assistant)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "key"), []byte("sk-test\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	key := filepath.ToSlash(filepath.Join(dir, "key"))
	cfg, err = Parse([]byte("assistant:\n  mcp: true\n  url: https://x/v1\n  model: m\n  api_key_file: " + key + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	if a := cfg.Assistant; !a.MCP || !a.Panel() || a.APIKey != "sk-test" {
		t.Errorf("assistant: %+v", a)
	}

	// The key of the transcription: present, empty, absent.
	empty := filepath.ToSlash(filepath.Join(dir, "empty"))
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	tr := "assistant:\n  url: https://x/v1\n  model: m\n  transcription: {url: https://s/v1, model: w, api_key_file: "
	cfg, err = Parse([]byte(tr + key + "}\n"))
	if err != nil || cfg.Assistant.Transcription.APIKey != "sk-test" || cfg.Assistant.APIKey != "" {
		t.Errorf("transcription key: %v %+v", err, cfg.Assistant)
	}
	cfg, err = Parse([]byte(tr + empty + "}\n"))
	if err != nil || cfg.Assistant.Transcription.APIKey != "" {
		t.Errorf("empty transcription key: %v %+v", err, cfg.Assistant.Transcription)
	}
	if _, err = Parse([]byte(tr + filepath.ToSlash(filepath.Join(dir, "none")) + "}\n")); err == nil || !strings.Contains(err.Error(), "assistant.transcription.api_key_file") {
		t.Errorf("missing transcription key file: %v", err)
	}

	// The key of the voice of the server, read from its file and never mixed with the others.
	sp := "assistant:\n  url: https://x/v1\n  model: m\n  speech: {url: https://s/v1, model: t, voice: v, api_key_file: "
	cfg, err = Parse([]byte(sp + key + "}\n"))
	if err != nil || !cfg.Assistant.SpeechOn() || cfg.Assistant.Speech.APIKey != "sk-test" || cfg.Assistant.APIKey != "" || cfg.Assistant.Transcription.APIKey != "" {
		t.Errorf("speech key: %v %+v", err, cfg.Assistant)
	}
	if _, err = Parse([]byte(sp + filepath.ToSlash(filepath.Join(dir, "none")) + "}\n")); err == nil || !strings.Contains(err.Error(), "assistant.speech.api_key_file") {
		t.Errorf("missing speech key file: %v", err)
	}

	// Several models: the default first; one on the endpoint of the assistant
	// shares its key, one on its own endpoint never gets it.
	// Each answer within 2 minutes by default, or the timeout of the
	// assistant, or that of the model.
	cfg, err = Parse([]byte("assistant:\n  url: https://gw/v1\n  model: gemma\n  label: Gemma\n  api_key_file: " + key +
		"\n  models:\n    - {name: qwen}\n    - {name: glimmer, label: Glimmer, url: http://vllm:8000/v1, timeout: 5m}\n"))
	if err != nil {
		t.Fatal(err)
	}
	got := cfg.Assistant.Choices()
	if len(got) != 3 || got[0].Name != "gemma" || got[0].Label != "Gemma" || got[1].Label != "qwen" || got[1].URL != "https://gw/v1" || got[1].APIKey != "sk-test" ||
		got[2].URL != "http://vllm:8000/v1" || got[2].APIKey != "" {
		t.Errorf("choices: %+v", got)
	}
	if got[0].Timeout != 2*time.Minute || got[1].Timeout != 2*time.Minute || got[2].Timeout != 5*time.Minute {
		t.Errorf("timeouts: %v %v %v", got[0].Timeout, got[1].Timeout, got[2].Timeout)
	}
	cfg, err = Parse([]byte("assistant:\n  url: https://gw/v1\n  model: gemma\n  timeout: 4m\n  models: [{name: qwen}]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Assistant.Choices(); got[0].Timeout != 4*time.Minute || got[1].Timeout != 4*time.Minute {
		t.Errorf("inherited timeouts: %v %v", got[0].Timeout, got[1].Timeout)
	}
	for name, src := range map[string]string{
		"twice":           "assistant:\n  url: https://gw/v1\n  model: m\n  models: [{name: m}]\n",
		"no name":         "assistant:\n  url: https://gw/v1\n  model: m\n  models: [{label: x}]\n",
		"models no url":   "assistant:\n  models: [{name: x}]\n",
		"no unit":         "assistant:\n  url: https://gw/v1\n  model: m\n  timeout: 300\n",
		"too long":        "assistant:\n  url: https://gw/v1\n  model: m\n  models: [{name: x, timeout: 15m}]\n",
		"model too short": "assistant:\n  url: https://gw/v1\n  model: m\n  models: [{name: x, timeout: 5s}]\n",
	} {
		if _, err := Parse([]byte(src)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

// The comments on alerts: 20 an hour in English by default, 0 turns them off,
// and what is out of range or not a language is refused.
func TestAlertComments(t *testing.T) {
	cfg, err := Parse(nil)
	if err != nil {
		t.Fatal(err)
	}
	if a := cfg.Assistant; a.MaxAlertComments() != 20 || a.Language != "en" {
		t.Errorf("defaults: %d %q", a.MaxAlertComments(), a.Language)
	}
	if (Assistant{}).MaxAlertComments() != 20 {
		t.Error("a configuration built by hand takes the default too")
	}
	for src, want := range map[string]int{"alert_comments: 0": 0, "alert_comments: 7": 7, "alert_comments: 1000": 1000} {
		cfg, err := Parse([]byte("assistant:\n  url: https://gw/v1\n  model: m\n  " + src + "\n  language: fr\n"))
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		if got := cfg.Assistant.MaxAlertComments(); got != want || cfg.Assistant.Language != "fr" {
			t.Errorf("%s: %d %q", src, got, cfg.Assistant.Language)
		}
	}
	for name, src := range map[string]string{
		"negative": "assistant:\n  alert_comments: -1\n",
		"too many": "assistant:\n  alert_comments: 1001\n",
		"language": "assistant:\n  language: de\n",
	} {
		if _, err := Parse([]byte(src)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestSimClusterNeedsNoBootstrap(t *testing.T) {
	cfg, err := Parse([]byte("clusters:\n  - id: demo\n    sim: small\n"))
	if err != nil {
		t.Fatal(err)
	}
	if cl, ok := cfg.Cluster("demo"); !ok || cl.Sim != "small" {
		t.Errorf("sim cluster: %+v", cfg.Clusters)
	}
}

// Settings that every login, or the client to Kafka, would trip over at run
// time are refused at the start.
func TestValidationAtStart(t *testing.T) {
	ldap := "auth:\n  mode: ldap\n  ldap: {url: ldap://x, user_base_dn: dc=x, reader_groups: [cn=r], bind_dn: cn=s, bind_password: p"
	if _, err := Parse([]byte(ldap + "}\n")); err != nil {
		t.Fatalf("valid ldap: %v", err)
	}
	for name, tc := range map[string]struct{ src, want string }{
		"bind_dn without password": {"auth:\n  mode: ldap\n  ldap: {url: ldap://x, user_base_dn: dc=x, reader_groups: [cn=r], bind_dn: cn=s}\n", "bind_password"},
		"password without bind_dn": {"auth:\n  mode: ldap\n  ldap: {url: ldap://x, user_base_dn: dc=x, reader_groups: [cn=r], bind_password_file: pw}\n", "bind_dn"},
		"filter without brackets":  {ldap + ", user_filter: 'uid=%s'}\n", "user_filter"},
		"filter unbalanced":        {ldap + ", user_filter: '(&(uid=%s)'}\n", "user_filter"},
		"bad member attribute":     {ldap + ", group_member_attribute: 'member)(x'}\n", "group_member_attribute"},
		"filter with a substring":  {ldap + ", user_filter: '(uid=%s*)'}\n", "user_filter"},
		"filter inside a wildcard": {ldap + ", user_filter: '(&(uid=*%s)(a=b))'}\n", "user_filter"},
		"idle too short":           {"auth:\n  session: {idle: 10ms}\n", "auth.session"},
		"idle negative":            {"auth:\n  session: {idle: -1h}\n", "auth.session"},
		"max under idle":           {"auth:\n  session: {idle: 2h, max: 1h}\n", "auth.session"},
		"min_duration negative":    {"alerts:\n  min_duration: -1m\n", "min_duration"},
		"ca without tls":           {"clusters:\n  - id: a\n    bootstrap: [a]\n    tls: {ca_file: ca.pem}\n", "enabled: true"},
		"keystore without tls":     {"clusters:\n  - id: a\n    bootstrap: [a]\n    tls: {keystore_file: k.p12}\n", "enabled: true"},
	} {
		if _, err := Parse([]byte(tc.src)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want an error naming %q", name, err, tc.want)
		}
	}
}

func TestStorePasswordFiles(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{"ts": "trust\n", "ks": "keys\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ts, ks := filepath.ToSlash(filepath.Join(dir, "ts")), filepath.ToSlash(filepath.Join(dir, "ks"))
	src := "clusters:\n  - id: a\n    bootstrap: [a]\n    tls: {enabled: true, truststore_file: t.p12, truststore_password_file: " + ts +
		", keystore_file: k.p12, keystore_password_file: " + ks + "}\n"
	cfg, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if tl := cfg.Clusters[0].TLS; tl.TruststorePassword != "trust" || tl.KeystorePassword != "keys" {
		t.Errorf("store passwords: %q %q", tl.TruststorePassword, tl.KeystorePassword)
	}
	for _, both := range []string{
		strings.Replace(src, "truststore_password_file:", "truststore_password: x, truststore_password_file:", 1),
		strings.Replace(src, "keystore_password_file:", "keystore_password: x, keystore_password_file:", 1),
	} {
		if _, err := Parse([]byte(both)); err == nil {
			t.Error("expected an error when value and file are both set")
		}
	}
}

func TestExportOffByDefault(t *testing.T) {
	for _, src := range []string{"", "export:\n", "clusters:\n  - id: a\n    bootstrap: [a]\n"} {
		cfg, err := Parse([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Export != nil {
			t.Errorf("%q: the export must be off without its section: %+v", src, cfg.Export)
		}
	}
}

func TestExportDefaults(t *testing.T) {
	cfg, err := Parse([]byte("export:\n  otlp: {url: 'http://collector:4318/'}\n  elastic: {urls: ['https://es1:9200/', 'http://es2:9200']}\n"))
	if err != nil {
		t.Fatal(err)
	}
	e := cfg.Export
	if e == nil || e.Interval != time.Minute || e.MaxSeries != 500_000 {
		t.Fatalf("export defaults: %+v", e)
	}
	if e.OTLP == nil || e.OTLP.URL != "http://collector:4318" {
		t.Errorf("otlp: %+v", e.OTLP)
	}
	el := e.Elastic
	if el == nil || el.Prefix != "koncierge" || !el.SetupEnabled() || el.BulkMaxDocs != 2000 || el.URLs[0] != "https://es1:9200" || el.URLs[1] != "http://es2:9200" {
		t.Errorf("elastic defaults: %+v", el)
	}
	// A target alone leaves the other one off.
	if cfg, err = Parse([]byte("export:\n  elastic: {urls: ['http://es:9200']}\n")); err != nil || cfg.Export.OTLP != nil {
		t.Errorf("elastic alone: %v %+v", err, cfg.Export)
	}
	// A false must not be taken for a missing value.
	cfg, err = Parse([]byte("export:\n  interval: 15s\n  max_series: 10\n  elastic: {urls: ['http://es:9200'], setup: false, prefix: kc, bulk_max_docs: 10000}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if e, el := cfg.Export, cfg.Export.Elastic; e.Interval != 15*time.Second || e.MaxSeries != 10 || el.SetupEnabled() || el.Prefix != "kc" || el.BulkMaxDocs != 10000 {
		t.Errorf("explicit values: %+v %+v", e, el)
	}
}

func TestExportSecrets(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{"auth": "Bearer abc\n", "pw": "s3cret\n", "key": "k3y\r\n", "empty": "\n", "two": "a\nb\n"}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f := func(name string) string { return filepath.ToSlash(filepath.Join(dir, name)) }
	cfg, err := Parse([]byte("export:\n  otlp:\n    url: https://c:4318\n    headers: {X-Scope-OrgID: kafka}\n    header_files: {Authorization: " + f("auth") + "}\n" +
		"  elastic: {urls: ['https://es:9200'], username: u, password_file: " + f("pw") + "}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if h := cfg.Export.OTLP.Headers; len(h) != 2 || h["Authorization"] != "Bearer abc" || h["X-Scope-OrgID"] != "kafka" {
		t.Errorf("headers: %v", h)
	}
	if el := cfg.Export.Elastic; el.Username != "u" || el.Password != "s3cret" {
		t.Errorf("password: %+v", el)
	}
	cfg, err = Parse([]byte("export:\n  elastic: {urls: ['https://es:9200'], api_key_file: " + f("key") + "}\n"))
	if err != nil || cfg.Export.Elastic.APIKey != "k3y" {
		t.Errorf("api key: %v %+v", err, cfg.Export.Elastic)
	}
	for name, src := range map[string]string{
		"missing header file": "export:\n  otlp: {url: 'http://c:4318', header_files: {Authorization: " + f("nope") + "}}\n",
		"empty header file":   "export:\n  otlp: {url: 'http://c:4318', header_files: {Authorization: " + f("empty") + "}}\n",
		"two lines":           "export:\n  otlp: {url: 'http://c:4318', header_files: {Authorization: " + f("two") + "}}\n",
		"password twice":      "export:\n  elastic: {urls: ['http://es:9200'], username: u, password: x, password_file: " + f("pw") + "}\n",
		"api key twice":       "export:\n  elastic: {urls: ['http://es:9200'], api_key: x, api_key_file: " + f("key") + "}\n",
	} {
		if _, err := Parse([]byte(src)); err == nil {
			t.Errorf("%s: expected an error", name)
		} else if strings.Contains(err.Error(), "s3cret") || strings.Contains(err.Error(), "k3y") {
			t.Errorf("%s: the error tells a secret: %v", name, err)
		}
	}
}

func TestExportErrors(t *testing.T) {
	es := "export:\n  elastic: {urls: ['https://es:9200']"
	for name, tc := range map[string]struct{ src, want string }{
		"empty section":        {"export: {}\n", "otlp or elastic"},
		"interval too short":   {"export:\n  interval: 5s\n  otlp: {url: 'http://c:4318'}\n", "export.interval"},
		"interval negative":    {"export:\n  interval: -1m\n  otlp: {url: 'http://c:4318'}\n", "export.interval"},
		"max_series negative":  {"export:\n  max_series: -1\n  otlp: {url: 'http://c:4318'}\n", "export.max_series"},
		"unknown field":        {"export:\n  otlp: {url: 'http://c:4318', grpc: true}\n", "grpc"},
		"otlp without url":     {"export:\n  otlp: {}\n", "export.otlp.url"},
		"otlp scheme":          {"export:\n  otlp: {url: 'collector:4318'}\n", "export.otlp.url"},
		"otlp grpc":            {"export:\n  otlp: {url: 'grpc://c:4317'}\n", "export.otlp.url"},
		"otlp credentials":     {"export:\n  otlp: {url: 'http://u:p@c:4318'}\n", "no credentials"},
		"otlp ca in clear":     {"export:\n  otlp: {url: 'http://c:4318', ca_file: ca.pem}\n", "ca_file"},
		"header name":          {"export:\n  otlp: {url: 'http://c:4318', headers: {'bad name': x}}\n", "not a header name"},
		"header line break":    {"export:\n  otlp: {url: 'http://c:4318', headers: {X-A: \"a\\r\\nX-B: b\"}}\n", "line break"},
		"header twice":         {"export:\n  otlp: {url: 'http://c:4318', headers: {X-Key: a}, header_files: {x-key: f}}\n", "twice"},
		"header file empty":    {"export:\n  otlp: {url: 'http://c:4318', header_files: {X-Key: ''}}\n", "header_files"},
		"elastic without urls": {"export:\n  elastic: {}\n", "export.elastic.urls"},
		"elastic scheme":       {"export:\n  elastic: {urls: ['es:9200']}\n", "export.elastic.urls[0]"},
		"elastic credentials":  {"export:\n  elastic: {urls: ['https://u:p@es:9200']}\n", "no credentials"},
		"elastic ca in clear":  {"export:\n  elastic: {urls: ['http://es:9200'], ca_file: ca.pem}\n", "ca_file"},
		"user without pw":      {es + ", username: u}\n", "password"},
		"pw without user":      {es + ", password: p}\n", "username"},
		"user and api key":     {es + ", username: u, password: p, api_key: k}\n", "not both"},
		"prefix upper":         {es + ", prefix: Kafka}\n", "prefix"},
		"prefix dash":          {es + ", prefix: -kc}\n", "prefix"},
		"prefix slash":         {es + ", prefix: a/b}\n", "prefix"},
		"bulk negative":        {es + ", bulk_max_docs: -1}\n", "bulk_max_docs"},
		"bulk too big":         {es + ", bulk_max_docs: 10001}\n", "bulk_max_docs"},
	} {
		if _, err := Parse([]byte(tc.src)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want an error naming %q", name, err, tc.want)
		}
	}
}

// A URL that is refused is not repeated in the error: it may hold a password in
// its user or a token in its query, and the error ends up in the logs.
func TestExportErrorsDoNotTellTheURL(t *testing.T) {
	for name, src := range map[string]string{
		"otlp scheme":          "export:\n  otlp: {url: 'ftp://u:pw-leak@c:4318/x?token=tok-leak'}\n",
		"otlp port":            "export:\n  otlp: {url: 'http://c:port/x?token=tok-leak'}\n",
		"otlp no host":         "export:\n  otlp: {url: 'http:///x?token=tok-leak'}\n",
		"otlp credentials":     "export:\n  otlp: {url: 'http://u:pw-leak@c:4318/?token=tok-leak'}\n",
		"elastic scheme":       "export:\n  elastic: {urls: ['https://es:9200', 'ftp://u:pw-leak@es:9200/?token=tok-leak']}\n",
		"elastic credentials":  "export:\n  elastic: {urls: ['https://u:pw-leak@es:9200/?token=tok-leak']}\n",
		"elastic no https":     "export:\n  elastic: {urls: ['http://es:9200/?token=tok-leak'], ca_file: ca.pem}\n",
		"otlp ca without tls":  "export:\n  otlp: {url: 'http://c:4318/?token=tok-leak', ca_file: ca.pem}\n",
		"elastic prefix quote": "export:\n  elastic: {urls: ['https://es:9200/?token=tok-leak'], prefix: Bad}\n",
	} {
		_, err := Parse([]byte(src))
		if err == nil {
			t.Errorf("%s: expected an error", name)
			continue
		}
		for _, leak := range []string{"pw-leak", "tok-leak", "ftp://", "?token"} {
			if strings.Contains(err.Error(), leak) {
				t.Errorf("%s: the error tells %q: %v", name, leak, err)
			}
		}
	}
}

// The same holds for the other URLs of the file: a webhook address is often a secret
// itself (a token in its path), and none is repeated in an error.
func TestURLErrorsDoNotTellTheURL(t *testing.T) {
	const bad = "'ftp://u:pw-leak@h/tok-leak?token=tok-leak'"
	for name, src := range map[string]string{
		"webhook":         "alerts:\n  webhook: {url: " + bad + "}\n",
		"assistant":       "assistant:\n  url: " + bad + "\n  model: m\n",
		"assistant model": "assistant:\n  url: https://x/v1\n  model: m\n  models:\n    - name: n2\n      url: " + bad + "\n",
		"ldap":            "auth:\n  mode: ldap\n  ldap: {url: " + bad + ", user_base_dn: dc=x, reader_groups: [cn=r]}\n",
	} {
		_, err := Parse([]byte(src))
		if err == nil {
			t.Errorf("%s: expected an error", name)
			continue
		}
		if !strings.Contains(err.Error(), "url: expected ") {
			t.Errorf("%s: the error does not say where: %v", name, err)
		}
		for _, leak := range []string{"pw-leak", "tok-leak", "ftp://"} {
			if strings.Contains(err.Error(), leak) {
				t.Errorf("%s: the error tells %q: %v", name, leak, err)
			}
		}
	}
}

// The commented block of the reference file is a valid section, with its files.
func TestExportExampleParses(t *testing.T) {
	b, err := os.ReadFile("../../koncierge.reference.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var block []string
	in := false
	for _, line := range strings.Split(string(b), "\n") {
		switch {
		case line == "# export:":
			in = true
		case in && line == "":
			in = false
		}
		if in {
			block = append(block, strings.TrimPrefix(strings.TrimPrefix(line, "#"), " "))
		}
	}
	if len(block) < 10 {
		t.Fatalf("the export block of the reference is missing: %q", block)
	}
	src := strings.Join(block, "\n")
	dir := t.TempDir()
	for _, name := range []string{"otlp-authorization.txt", "elastic-api-key.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("secret\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		src = strings.ReplaceAll(src, name, filepath.ToSlash(filepath.Join(dir, name)))
	}
	cfg, err := Parse([]byte(src))
	if err != nil {
		t.Fatalf("%v\n%s", err, src)
	}
	e := cfg.Export
	if e == nil || e.OTLP == nil || e.Elastic == nil || e.OTLP.Headers["Authorization"] != "secret" || e.Elastic.APIKey != "secret" || len(e.Elastic.URLs) != 2 {
		t.Errorf("export: %+v", e)
	}
}

// A replay re-produces 100,000 messages at most unless the cluster says otherwise;
// the bound is positive.
func TestReplayGuardrail(t *testing.T) {
	cfg, err := Parse([]byte("clusters:\n  - id: a\n    bootstrap: [a]\n    actions: {enabled: true}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if g := cfg.Clusters[0].Actions.Guardrails; g.ReplayLimit() != 100_000 || g.MaxReplayMessages != 0 {
		t.Errorf("default: %+v", g)
	}
	cfg, err = Parse([]byte("clusters:\n  - id: a\n    bootstrap: [a]\n    actions: {guardrails: {max_replay_messages: 250}}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if g := cfg.Clusters[0].Actions.Guardrails; g.ReplayLimit() != 250 || g.MaxPartitions != 1000 {
		t.Errorf("set: %+v", g)
	}
	if _, err := Parse([]byte("clusters:\n  - id: a\n    bootstrap: [a]\n    actions: {guardrails: {max_replay_messages: -1}}\n")); err == nil || !strings.Contains(err.Error(), "guardrails") {
		t.Errorf("negative: %v", err)
	}
}

// The controllers of a cluster are an optional section, with a TLS and a SASL of their own:
// those of the cluster are not taken for them.
func TestControllerSection(t *testing.T) {
	cfg, err := Parse([]byte("clusters:\n  - id: a\n    bootstrap: [a]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Clusters[0].Controller != nil {
		t.Errorf("a section nobody wrote: %+v", cfg.Clusters[0].Controller)
	}

	cfg, err = Parse([]byte(`clusters:
  - id: a
    client_id: kc
    bootstrap: [k1:9092, k2:9092]
    sasl: {mechanism: SCRAM-SHA-512, username: cluster-user, password: cluster-pw}
    tls: {enabled: true, ca_file: cluster-ca.pem}
    controller:
      addresses: [c1:9093, c2:9093, c3:9093]
`))
	if err != nil {
		t.Fatal(err)
	}
	cl := cfg.Clusters[0]
	if k := cl.Controller; k == nil || len(k.Addresses) != 3 || k.Addresses[2] != "c3:9093" {
		t.Fatalf("section: %+v", k)
	}
	cc := cl.ControllerCluster()
	if len(cc.Bootstrap) != 3 || cc.Bootstrap[0] != "c1:9093" || cc.ClientID != "kc" {
		t.Errorf("connection: %+v", cc)
	}
	if cc.SASL != (SASL{}) || cc.TLS != (TLS{}) {
		t.Errorf("the SASL and the TLS of the cluster are not the controllers': %+v %+v", cc.SASL, cc.TLS)
	}
	if cl.SASL.Username != "cluster-user" || !cl.TLS.Enabled {
		t.Errorf("the cluster keeps its own: %+v %+v", cl.SASL, cl.TLS)
	}

	cfg, err = Parse([]byte(`clusters:
  - id: a
    bootstrap: [k1:9092]
    controller:
      addresses: [c1:9093]
      tls: {enabled: true, ca_file: ctrl-ca.pem}
      sasl: {mechanism: PLAIN, username: koncierge, password: ctrl-pw}
`))
	if err != nil {
		t.Fatal(err)
	}
	cc = cfg.Clusters[0].ControllerCluster()
	if !cc.TLS.Enabled || cc.TLS.CAFile != "ctrl-ca.pem" || cc.SASL.Mechanism != "PLAIN" || cc.SASL.Username != "koncierge" || cc.SASL.Password != "ctrl-pw" {
		t.Errorf("their own: %+v %+v", cc.SASL, cc.TLS)
	}
	if cfg.Clusters[0].SASL != (SASL{}) || cfg.Clusters[0].TLS != (TLS{}) {
		t.Errorf("the cluster takes nothing from the controllers: %+v %+v", cfg.Clusters[0].SASL, cfg.Clusters[0].TLS)
	}
}

func TestControllerNeedsAddressesAndValidConnection(t *testing.T) {
	head := "clusters:\n  - id: a\n    bootstrap: [a]\n    controller:\n"
	for name, tc := range map[string]struct{ src, want string }{
		"no addresses":                         {head + "      sasl: {mechanism: PLAIN, username: u}\n", "controller.addresses"},
		"empty list":                           {head + "      addresses: []\n", "controller.addresses"},
		"blank address":                        {head + "      addresses: ['  ']\n", "controller.addresses"},
		"bad mechanism":                        {head + "      addresses: [c:1]\n      sasl: {mechanism: GSSAPI}\n", "controller.sasl.mechanism"},
		"sasl no user":                         {head + "      addresses: [c:1]\n      sasl: {mechanism: PLAIN}\n", "controller.sasl.username"},
		"ca without tls":                       {head + "      addresses: [c:1]\n      tls: {ca_file: ca.pem}\n", "controller.tls"},
		"cert without key":                     {head + "      addresses: [c:1]\n      tls: {enabled: true, cert_file: c}\n", "controller.tls"},
		"unknown field":                        {head + "      addresses: [c:1]\n      port: 1\n", "port"},
		"tls of the cluster does not stand in": {"clusters:\n  - id: a\n    bootstrap: [a]\n    tls: {enabled: true}\n    controller:\n      addresses: [c:1]\n      tls: {ca_file: ca.pem}\n", "controller.tls"},
	} {
		if _, err := Parse([]byte(tc.src)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want an error naming %q", name, err, tc.want)
		}
	}
}

// The secrets of the controllers are read from their files as those of the cluster are.
func TestControllerSecrets(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{"pw": "ctrl-secret\n", "ts": "trust\n", "ks": "keys\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f := func(name string) string { return filepath.ToSlash(filepath.Join(dir, name)) }
	src := "clusters:\n  - id: a\n    bootstrap: [a]\n    controller:\n      addresses: [c:1]\n" +
		"      sasl: {mechanism: SCRAM-SHA-512, username: u, password_file: " + f("pw") + "}\n" +
		"      tls: {enabled: true, truststore_file: t.p12, truststore_password_file: " + f("ts") + ", keystore_file: k.p12, keystore_password_file: " + f("ks") + "}\n"
	cfg, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	k := cfg.Clusters[0].Controller
	if k.SASL.Password != "ctrl-secret" || k.TLS.TruststorePassword != "trust" || k.TLS.KeystorePassword != "keys" {
		t.Errorf("secrets: %q %q %q", k.SASL.Password, k.TLS.TruststorePassword, k.TLS.KeystorePassword)
	}
	if cc := cfg.Clusters[0].ControllerCluster(); cc.SASL.Password != "ctrl-secret" || cc.TLS.KeystorePassword != "keys" {
		t.Errorf("the connection carries them: %+v %+v", cc.SASL, cc.TLS)
	}
	for _, both := range []string{
		strings.Replace(src, "password_file:", "password: x, password_file:", 1),
		strings.Replace(src, "truststore_password_file:", "truststore_password: x, truststore_password_file:", 1),
		strings.Replace(src, "keystore_password_file:", "keystore_password: x, keystore_password_file:", 1),
		strings.Replace(src, f("pw"), f("absent"), 1),
	} {
		if _, err := Parse([]byte(both)); err == nil {
			t.Error("expected an error when value and file are both set, or the file is missing")
		}
	}
}

// The check of an account in the directory turns the %s of user_filter into a *.
// go-ldap (filter.go, compileFilter) reads that * as a presence, or as a wildcard
// of a substring, only behind a plain "=": behind ~=, >=, <= or an extensible
// match (attr:rule:=) the condition is copied as a literal value, so the check
// would find nobody and every account would lose its sessions. Such a filter is
// refused when the configuration is read.
func TestUserFilterPercentSMustBeTheValueOfAnEquality(t *testing.T) {
	ldap := "auth:\n  mode: ldap\n  ldap: {url: ldap://x, user_base_dn: dc=x, reader_groups: [cn=r], bind_dn: cn=s, bind_password: p, user_filter: '"
	for _, f := range []string{
		"(uid~=%s)", "(uid>=%s)", "(uid<=%s)", "(uid:caseExactMatch:=%s)", "(memberOf:dn:=%s)", "(uid:=%s)",
		"(&(objectclass=person)(uid>=%s))",
	} {
		_, err := Parse([]byte(ldap + f + "'}\n"))
		if err == nil || !strings.Contains(err.Error(), "user_filter") || !strings.Contains(err.Error(), "(attr=%s)") {
			t.Errorf("%s: %v, want a refusal that says to write (attr=%%s)", f, err)
		}
	}
	for f, want := range map[string]string{
		"(uid=%s)":                           "(uid=*)",
		"(&(uid=%s)(objectclass=person))":    "(&(uid=*)(objectclass=person))",
		"(&(objectclass=person)(|(uid=%s)))": "(&(objectclass=person)(|(uid=*)))",
		// A * inside a substring is valid: any mail of the domain.
		"(mail=%s@exemple.org)": "(mail=*@exemple.org)",
	} {
		if _, err := Parse([]byte(ldap + f + "'}\n")); err != nil {
			t.Errorf("%s: %v", f, err)
		}
		if got, err := (LDAP{UserFilter: f}).LookupFilter(); err != nil || got != want {
			t.Errorf("%s: LookupFilter %q %v, want %q", f, got, err, want)
		}
	}
}

func TestMetricsTokenFile(t *testing.T) {
	dir := t.TempDir()
	tok := filepath.ToSlash(filepath.Join(dir, "tok"))
	if err := os.WriteFile(tok, []byte("abc\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Parse([]byte("server:\n  metrics_token_file: " + tok + "\n"))
	if err != nil || cfg.Server.MetricsToken != "abc" {
		t.Fatalf("token: %q, %v", cfg.Server.MetricsToken, err)
	}
	spaced := filepath.ToSlash(filepath.Join(dir, "spaced"))
	if err := os.WriteFile(spaced, []byte("abc \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = Parse([]byte("server:\n  metrics_token_file: " + spaced + "\n"))
	if err != nil || cfg.Server.MetricsToken != "abc" {
		t.Fatalf("token with a trailing space: %q, %v", cfg.Server.MetricsToken, err)
	}
	for name, content := range map[string]string{"empty": "\n", "blank": " \n"} {
		f := filepath.ToSlash(filepath.Join(dir, name))
		if err := os.WriteFile(f, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Parse([]byte("server:\n  metrics_token_file: " + f + "\n")); err == nil {
			t.Errorf("a %s token file must be an error", name)
		}
	}
	if _, err := Parse([]byte("server:\n  metrics_token_file: " + dir + "/missing\n")); err == nil {
		t.Error("an unreadable token file must be an error")
	}
}

func TestOIDCConfig(t *testing.T) {
	ok := "auth:\n  mode: oidc\n  oidc: {issuer: https://idp.example.org/realm, client_id: kc, redirect_url: https://kc.example.org/api/v1/login/oidc/callback, reader_groups: [kafka-readers]"
	cfg, err := Parse([]byte(ok + "}\n"))
	if err != nil {
		t.Fatalf("valid oidc: %v", err)
	}
	o := cfg.Auth.OIDC
	if o.UsernameClaim != "preferred_username" || o.GroupsClaim != "groups" || strings.Join(o.Scopes, " ") != "openid profile email" {
		t.Errorf("oidc defaults: %+v", o)
	}
	for _, loop := range []string{"http://localhost:8090", "http://127.0.0.1:8090", "http://[::1]:8090"} {
		y := "auth:\n  mode: oidc\n  oidc: {issuer: '" + loop + "/r', client_id: kc, redirect_url: '" + loop + "/cb', reader_groups: [g]}\n"
		if _, err := Parse([]byte(y)); err != nil {
			t.Errorf("loopback %s: %v", loop, err)
		}
	}
	bad := map[string]struct{ yaml, want string }{
		"no issuer":        {"auth:\n  mode: oidc\n  oidc: {client_id: kc, redirect_url: https://x/cb, reader_groups: [g]}\n", "issuer"},
		"http issuer":      {"auth:\n  mode: oidc\n  oidc: {issuer: http://idp.example.org, client_id: kc, redirect_url: https://x/cb, reader_groups: [g]}\n", "issuer"},
		"no redirect":      {"auth:\n  mode: oidc\n  oidc: {issuer: https://idp, client_id: kc, reader_groups: [g]}\n", "redirect_url"},
		"http redirect":    {"auth:\n  mode: oidc\n  oidc: {issuer: https://idp, client_id: kc, redirect_url: http://kc.example.org/cb, reader_groups: [g]}\n", "redirect_url"},
		"no client id":     {"auth:\n  mode: oidc\n  oidc: {issuer: https://idp, redirect_url: https://x/cb, reader_groups: [g]}\n", "client_id"},
		"no group":         {"auth:\n  mode: oidc\n  oidc: {issuer: https://idp, client_id: kc, redirect_url: https://x/cb}\n", "operator_groups"},
		"unknown field":    {ok + ", nope: 1}\n", "nope"},
		"group, no access": {"auth:\n  mode: oidc\n  oidc: {issuer: https://idp, client_id: kc, redirect_url: https://x/cb}\nclusters:\n  - id: a\n    bootstrap: [a]\n", "operator_groups"},
	}
	for name, c := range bad {
		if _, err := Parse([]byte(c.yaml)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: want an error about %q, got %v", name, c.want, err)
		}
	}
	// Every cluster with its own groups: no global group needed.
	y := "auth:\n  mode: oidc\n  oidc: {issuer: https://idp, client_id: kc, redirect_url: https://x/cb}\nclusters:\n  - id: a\n    bootstrap: [a]\n    access: {reader_groups: [g]}\n"
	if _, err := Parse([]byte(y)); err != nil {
		t.Errorf("clusters with access: %v", err)
	}
}

func TestOIDCSecretFile(t *testing.T) {
	f := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(f, []byte("s3cret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	y := "auth:\n  mode: oidc\n  oidc: {issuer: https://idp, client_id: kc, redirect_url: https://x/cb, reader_groups: [g], client_secret_file: " + f + "}\n"
	cfg, err := Parse([]byte(y))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Auth.OIDC.ClientSecret != "s3cret" {
		t.Errorf("secret = %q", cfg.Auth.OIDC.ClientSecret)
	}
}

func TestSecretsDirDefault(t *testing.T) {
	t.Run("empty takes the folder of the data folder, created 0700 by the start", func(t *testing.T) {
		data := filepath.Join(t.TempDir(), "d")
		cfg, err := Parse([]byte("server:\n  data_dir: " + data + "\n"))
		if err != nil {
			t.Fatal(err)
		}
		want := filepath.Join(data, "secrets")
		if _, err := os.Stat(want); err == nil {
			t.Fatal("parsing created the folder")
		}
		if err := cfg.EnsureSecretsDir(); err != nil {
			t.Fatal(err)
		}
		fi, serr := os.Stat(want)
		if cfg.Server.SecretsDir != want || serr != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
			t.Fatalf("%q %v %v", cfg.Server.SecretsDir, serr, fi)
		}
	})
	t.Run("a value in the file is kept", func(t *testing.T) {
		own := t.TempDir()
		data := filepath.Join(t.TempDir(), "d")
		cfg, err := Parse([]byte("server:\n  data_dir: " + data + "\n  secrets_dir: " + own + "\n"))
		if err != nil || cfg.Server.SecretsDir != own || cfg.EnsureSecretsDir() != nil {
			t.Fatalf("%q %v", cfg.Server.SecretsDir, err)
		}
		if _, err := os.Stat(filepath.Join(data, "secrets")); err == nil {
			t.Fatal("the default folder was created")
		}
	})
	t.Run("a data folder that cannot be written is a clear error", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root writes anywhere")
		}
		ro := t.TempDir()
		if err := os.Chmod(ro, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(ro, 0o700) })
		cfg, err := Parse([]byte("server:\n  data_dir: " + ro + "\n"))
		if err != nil {
			t.Fatal(err)
		}
		if err := cfg.EnsureSecretsDir(); err == nil || !strings.Contains(err.Error(), "server.secrets_dir") {
			t.Fatalf("%v", err)
		}
	})
	t.Run("a save is checked against the default folder", func(t *testing.T) {
		data := t.TempDir()
		secrets := filepath.Join(data, "secrets")
		if err := os.Mkdir(secrets, 0o700); err != nil {
			t.Fatal(err)
		}
		file := "server:\n  data_dir: " + data + "\n"
		ok := "clusters:\n  - {id: b, bootstrap: ['b:1'], sasl: {mechanism: PLAIN, username: u, password_file: " + secrets + "/b.pw}}\n"
		if err := Validate(file, ok, ""); err != nil {
			t.Fatal(err)
		}
		if err := Validate(file, strings.Replace(ok, secrets, "/etc", 1), ""); err == nil {
			t.Fatal("a file out of the default folder was taken")
		}
	})
}
