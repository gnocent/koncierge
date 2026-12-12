package config

import (
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// A field that is added to the configuration carries its decision for the bundle, or this test fails: the bundle leaves the building, and a
// field that nobody decided about must not be left to the default. A decision that names a field that is gone is an old one, to remove.
func TestEveryFieldOfTheConfigurationHasADecisionForTheBundle(t *testing.T) {
	fields := ExportableFields()
	if len(fields) < 150 {
		t.Fatalf("only %d fields walked: the walk does not read the configuration", len(fields))
	}
	var missing, gone []string
	for _, f := range fields {
		if _, ok := decisionOf[f]; !ok {
			missing = append(missing, f)
		}
	}
	for p := range decisionOf {
		if !slices.Contains(fields, p) {
			gone = append(gone, p)
		}
	}
	sort.Strings(missing)
	sort.Strings(gone)
	if len(missing) > 0 {
		t.Errorf("fields with no decision for the diagnostic bundle (add them to exportDecisions in exportable.go: Plain, Secret, Person, File, URL, Count or Omit):\n  %s", strings.Join(missing, "\n  "))
	}
	if len(gone) > 0 {
		t.Errorf("decisions about fields that no longer exist:\n  %s", strings.Join(gone, "\n  "))
	}
	seen := map[string]Decision{}
	for d, paths := range exportDecisions {
		for _, p := range paths {
			if other, ok := seen[p]; ok {
				t.Errorf("%s is decided twice (%d and %d)", p, other, d)
			}
			seen[p] = d
		}
	}
}

func TestTheBundleSaysSecretsDefinedOrAbsent(t *testing.T) {
	cfg := Config{Clusters: []Cluster{{
		ID: "prod", Name: "Production", Bootstrap: []string{"b1:9093", "b2:9093"},
		SASL:    SASL{Mechanism: "PLAIN", Username: "alice", Password: "hunter2"},
		TLS:     TLS{Enabled: true, KeyFile: "/secrets/par1.key"},
		Connect: []Connect{{Name: "main", URLs: []string{"https://user:pw@connect.example:8083/connectors?token=SECRET#frag"}}},
	}}}
	cfg.Assistant.APIKey = ""
	cfg.Alerts.Webhook.URL = "https://hooks.example/services/T000/B000/XXXX"
	cfg.Alerts.Mail.To = []string{"a@x.example", "b@x.example", "c@x.example"}
	cfg.Auth.SuperAdmins = []string{"root", "boss"}
	out, err := yaml.Marshal(ForBundle(cfg))
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	for _, want := range []string{
		"password: ‹défini›", "username: ‹défini›", "api_key: ‹absent›", "key_file: /secrets/par1.key", "id: prod", "name: Production", "b1:9093",
		"https://connect.example:8083", "https://hooks.example", "3 (non listés)", "2 (non listés)", "mechanism: PLAIN",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is not in:\n%s", want, text)
		}
	}
	for _, leak := range []string{"hunter2", "alice", "SECRET", "XXXX", "T000", "pw@", "frag", "/connectors", "a@x.example", "root", "boss"} {
		if strings.Contains(text, leak) {
			t.Errorf("%q leaks into:\n%s", leak, text)
		}
	}
}

// The test by markers: a marker is put in every field that is not said plainly (a secret, a person, an address, a list of people, what is
// omitted) of a configuration filled by reflection, and none comes out. A field of the kinds that may be said as they are is not marked.
func TestNoMarkerOfASecretFieldComesOut(t *testing.T) {
	cfg := Config{}
	var marks []string
	var fill func(v reflect.Value, path string, depth int)
	fill = func(v reflect.Value, path string, depth int) {
		switch v.Kind() {
		case reflect.Ptr:
			v.Set(reflect.New(v.Type().Elem()))
			fill(v.Elem(), path, depth)
		case reflect.Struct:
			if depth > 8 {
				return
			}
			for i := 0; i < v.NumField(); i++ {
				name := yamlName(v.Type().Field(i))
				if name == "" || !v.Field(i).CanSet() {
					continue
				}
				fill(v.Field(i), join(path, name), depth+1)
			}
		case reflect.Slice:
			v.Set(reflect.MakeSlice(v.Type(), 1, 1))
			fill(v.Index(0), path, depth)
		case reflect.Map:
			v.Set(reflect.MakeMap(v.Type()))
			k, e := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
			fill(k, path, depth)
			fill(e, path, depth)
			v.SetMapIndex(k, e)
		case reflect.String:
			d := decisionOf[path]
			if d == Plain || d == File {
				v.SetString("plain-value")
				return
			}
			m := fmt.Sprintf("MARKER%03d", len(marks))
			if d == URL {
				m = fmt.Sprintf("https://MARKER%03d.example/path-MARKER%03d?q=MARKER%03d", len(marks), len(marks), len(marks))
				marks = append(marks, fmt.Sprintf("path-MARKER%03d", len(marks)), fmt.Sprintf("q=MARKER%03d", len(marks)))
			} else {
				marks = append(marks, m)
			}
			v.SetString(m)
		}
	}
	fill(reflect.ValueOf(&cfg).Elem(), "", 0)
	if len(marks) < 40 {
		t.Fatalf("only %d markers put: the fill does not reach the fields", len(marks))
	}
	out, err := yaml.Marshal(ForBundle(cfg))
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	for _, m := range marks {
		if strings.Contains(text, m) {
			t.Errorf("the marker %s comes out of the bundle", m)
		}
	}
	// And the bundle is not empty: the plain fields are there.
	if !strings.Contains(text, "plain-value") {
		t.Errorf("nothing said of the plain fields:\n%s", text)
	}
}

func TestReduceURL(t *testing.T) {
	cases := map[string]string{
		"https://user:pw@h.example:8443/a/b?c=d#e": "https://h.example:8443",
		"http://10.0.0.1:8081":                     "http://10.0.0.1:8081",
		"b1.example:9093":                          "b1.example:9093",
		"user:pw@b1.example:9093/x":                "b1.example:9093",
		"https://%zz":                              "https://‹illisible›",
		"":                                         "",
	}
	for in, want := range cases {
		if got := ReduceURL(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// plainSecretNames are the fields whose name says password, secret, token or key and that may still be said plainly, each for a reason.
var plainSecretNames = map[string]string{
	"clusters.connect.secret_settings": "the names of the connector settings that are secret, not their values",
	"server.secrets_dir":               "the path of a folder, not a secret",
}

var secretNameRe = regexp.MustCompile(`(?i)password|secret|token|key`)

// A field whose name says a secret is never said as it is: the table of decisions is held to the names, so a secret that is classed Plain by
// mistake (auth.ldap.bind_password was) fails here, whatever the markers test is told.
func TestNoFieldNamedLikeASecretIsPlain(t *testing.T) {
	for _, f := range ExportableFields() {
		name := f[strings.LastIndex(f, ".")+1:]
		if !secretNameRe.MatchString(name) || strings.HasSuffix(name, "_file") {
			continue
		}
		if _, ok := plainSecretNames[f]; ok {
			continue
		}
		if decisionOf[f] == Plain {
			t.Errorf("%s is named like a secret and is classed Plain: classify it Secret, or justify it in plainSecretNames", f)
		}
	}
	for f := range plainSecretNames {
		if decisionOf[f] != Plain {
			t.Errorf("plainSecretNames lists %s, which is not Plain: remove the exception", f)
		}
	}
}

// A marker in every string field named like a secret, whatever its decision (except a path of a file, which is kept): none comes out.
func TestNoMarkerInAFieldNamedLikeASecretComesOut(t *testing.T) {
	cfg := Config{}
	var marks []string
	var fill func(v reflect.Value, path string, depth int)
	fill = func(v reflect.Value, path string, depth int) {
		switch v.Kind() {
		case reflect.Ptr:
			v.Set(reflect.New(v.Type().Elem()))
			fill(v.Elem(), path, depth)
		case reflect.Struct:
			if depth > 8 {
				return
			}
			for i := 0; i < v.NumField(); i++ {
				name := yamlName(v.Type().Field(i))
				if name == "" || !v.Field(i).CanSet() {
					continue
				}
				fill(v.Field(i), join(path, name), depth+1)
			}
		case reflect.Slice:
			v.Set(reflect.MakeSlice(v.Type(), 1, 1))
			fill(v.Index(0), path, depth)
		case reflect.Map:
			v.Set(reflect.MakeMap(v.Type()))
			k, e := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
			fill(k, path, depth)
			fill(e, path, depth)
			v.SetMapIndex(k, e)
		case reflect.String:
			name := path[strings.LastIndex(path, ".")+1:]
			if _, ok := plainSecretNames[path]; ok || !secretNameRe.MatchString(name) || strings.HasSuffix(name, "_file") {
				return
			}
			m := fmt.Sprintf("SEEDED%03d", len(marks))
			marks = append(marks, m)
			v.SetString(m)
		}
	}
	fill(reflect.ValueOf(&cfg).Elem(), "", 0)
	if len(marks) < 10 {
		t.Fatalf("only %d markers put: the fill does not reach the fields", len(marks))
	}
	out, err := yaml.Marshal(ForBundle(cfg))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range marks {
		if strings.Contains(string(out), m) {
			t.Errorf("the seeded value %s comes out of the bundle", m)
		}
	}
}

// The three internal topics of a Connect cluster are read from the configuration, said only when all three are, and exported plainly (names, not secrets).
func TestConnectInternalTopicsAreReadAndExported(t *testing.T) {
	cfg, err := Parse([]byte(connectCluster + "      - {name: a, urls: ['http://c:8083'], internal_topics: {config: a-c, offsets: a-o, status: a-s}}\n      - {name: b, urls: ['http://d:8083']}\n"))
	if err != nil {
		t.Fatal(err)
	}
	cn := cfg.Clusters[0].Connect
	if !cn[0].InternalTopics.Declared() || cn[0].InternalTopics.Offsets != "a-o" {
		t.Errorf("a: %+v", cn[0].InternalTopics)
	}
	if cn[1].InternalTopics.Declared() || (ConnectInternalTopics{Config: "b-c"}).Declared() {
		t.Errorf("b names no topic, and one topic alone is not a declaration")
	}
	fields := strings.Join(ExportableFields(), " ")
	for _, f := range []string{"config", "offsets", "status"} {
		if !strings.Contains(fields, "clusters.connect.internal_topics."+f) {
			t.Errorf("internal_topics.%s is not exported", f)
		}
	}
}
