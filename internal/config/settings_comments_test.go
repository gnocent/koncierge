package config

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// A secret that is left in a comment of a section is in the text that the database keeps, its versions,
// its exports and its backups, as surely as one written in a field (27-R3). Such a section stays in the
// file at the migration, and is refused at the save and at the import, with its line, never its value.
func TestASecretInACommentIsFoundLikeASecretInAField(t *testing.T) {
	for name, tc := range map[string]struct {
		text string
		want []int // the lines, from 1
	}{
		"a plain comment":              {"# password: hunter2\nclusters:\n  - {id: a, sim: small}\n", []int{1}},
		"after a field":                {"clusters:\n  - {id: a, sim: small}  # password: hunter2\n", []int{2}},
		"indented":                     {"clusters:\n  - id: a\n    sim: small\n    #sasl: {password: hunter2}\n", []int{4}},
		"a commented list item":        {"clusters:\n  - id: a\n#  - password: hunter2\n", []int{3}},
		"the directory":                {"auth:\n  ldap:\n    url: ldaps://l\n    # bind_password: hunter2\n", []int{4}},
		"an api key":                   {"assistant:\n  # api_key: sk-123\n  url: http://a\n", []int{2}},
		"a token":                      {"clusters:\n  - id: a\n    # token: abc\n", []int{3}},
		"headers inline":               {"export:\n  # headers: {Authorization: Bearer abc}\n", []int{2}},
		"another case":                 {"# Password: hunter2\nteams: []\n", []int{1}},
		"quoted":                       {"# \"password\": 'hunter2'\nteams: []\n", []int{1}},
		"two of them":                  {"# password: a\n# token: b\nteams: []\n", []int{1, 2}},
		"the key and no value":         {"# password:\nteams: []\n", nil},
		"an empty value":               {"# password: ''\n# token: \"\"\n# api_key: null\nteams: []\n", nil},
		"empty braces":                 {"# sasl: {password: }\n# headers: {}\nteams: []\n", nil},
		"the key cited in a sentence":  {"# put the password in password_file\nteams: []\n", nil},
		"a file":                       {"# password_file: /secrets/p\n# bind_password_file: /secrets/b\n# token_file: /s/t\nteams: []\n", nil},
		"another key":                  {"# passwords: a\n# mypassword: b\n# keystore: c\nteams: []\n", nil},
		"not a comment":                {"teams:\n  - {name: 'a#b', topics: ['x']}\n", nil},
		"a hash inside a word":         {"clusters:\n  - {id: a, sim: small, name: a#password: x}\n", nil},
		"a secret field is not a note": {"clusters:\n  - {id: a, sim: small}\n", nil},
	} {
		if got := commentSecretLines(tc.text); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: lines %v, want %v", name, got, tc.want)
		}
	}
}

// 27-R3: a secret commented out over several lines is found too: a key of a secret with no value on its
// line, and under it commented lines that are more indented and hold values. The line is the one of the key.
// A false alarm is refused, a leak is not.
func TestASecretInACommentOnSeveralLinesIsFound(t *testing.T) {
	for name, tc := range map[string]struct {
		text string
		want []int // the lines, from 1
	}{
		"a map under the key":       {"export:\n  otlp: {url: 'http://c:4318'}\n  # headers:\n  #   X-Key: abc\n", []int{3}},
		"no space after the hash":   {"#headers:\n#  X-Key: abc\nteams: []\n", []int{1}},
		"a list under the key":      {"# password:\n#   - abc\nteams: []\n", []int{1}},
		"a list of maps":            {"# headers:\n#   - X-Key: abc\nteams: []\n", []int{1}},
		"a scalar under the key":    {"# password:\n#     hunter2\nteams: []\n", []int{1}},
		"deeper":                    {"# export:\n#   headers:\n#     X-Key:\n#       abc\nteams: []\n", []int{2}},
		"a flow that opens":         {"# headers: {\n#   X-Key: abc\n# }\nteams: []\n", []int{1}},
		"a flow list that opens":    {"# token: [\n#   abc\n# ]\nteams: []\n", []int{1}},
		"an empty line between":     {"# headers:\n#\n#   X-Key: abc\nteams: []\n", []int{1}},
		"in a code block, indented": {"clusters:\n  - id: a\n    sim: small\n    # sasl:\n    #   password:\n    #     hunter2\n", []int{5}},
		"after a field":             {"clusters:\n  - {id: a, sim: small}  # headers:\n    #   X-Key: abc\n", []int{2}},
		"two blocks":                {"# headers:\n#   X-Key: abc\n# password:\n#   hunter2\nteams: []\n", []int{1, 3}},
		"the value line has a key":  {"# sasl:\n#   password:\n#     abc\nteams: []\n", []int{2}},

		"keys with no value at all":           {"# headers:\n#   X-Key:\nteams: []\n", nil},
		"an empty map under":                  {"# headers:\n#   {}\nteams: []\n", nil},
		"the same indent, next key":           {"# password:\n# retries: 3\nteams: []\n", nil},
		"less indented":                       {"#   password:\n# retries: 3\nteams: []\n", nil},
		"a note under the key, refused":       {"# password:\n#   (the key is password_file)\nteams: []\n", []int{1}}, // a note that looks like a value: refused
		"stops at a line of code":             {"# password:\nteams: []\n#   X: abc\n", nil},
		"stops at an empty line":              {"# headers:\n\n#   X-Key: abc\nteams: []\n", nil},
		"stops when it is not indented":       {"# headers:\n#   X-Key:\n# a note\n#   still\nteams: []\n", nil},
		"a value on the key line, none under": {"# note: here\n# password:\n", nil},
	} {
		if got := commentSecretLines(tc.text); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: lines %v, want %v", name, got, tc.want)
		}
	}
	// Named by its line, never by its value.
	if got := commentSecrets("export:\n  # headers:\n  #   X-Key: hunter2\n", 10); !reflect.DeepEqual(got, []string{"comment, line 12"}) || strings.Contains(strings.Join(got, ""), "hunter2") {
		t.Errorf("%v", got)
	}
}

// The migration of a file keeps in the file the section that has such a block, and names its line.
func TestASectionWithABlockOfSecretsInACommentStaysInTheFile(t *testing.T) {
	file := "server: {secrets_dir: " + t.TempDir() + "}\nauth: {mode: local}\n" +
		"teams:\n  - {name: payments, topics: ['^p']}\n" +
		"export:\n  otlp: {url: 'http://c:4318'}\n  # headers:\n  #   X-Key: hunter2\n"
	ex, err := ExtractSettings(file)
	if err != nil || !reflect.DeepEqual(ex.Sections, []string{"teams"}) || len(ex.HeldBack) != 1 || ex.HeldBack[0].Section != "export" ||
		!reflect.DeepEqual(ex.HeldBack[0].Fields, []string{"comment, line 7"}) || strings.Contains(ex.Text, "hunter2") {
		t.Errorf("%+v %v", ex, err)
	}
}

// The list of the keys comes from the structure of the configuration, as the fields are found.
func TestTheKeysOfSecretsAreTheOnesOfTheStructure(t *testing.T) {
	got := secretKeyNames()
	for _, want := range []string{"password", "bind_password", "api_key", "token", "headers", "keystore_password", "truststore_password"} {
		found := false
		for _, g := range got {
			found = found || g == want
		}
		if !found {
			t.Errorf("%s is not in %v", want, got)
		}
	}
}

func TestASectionWithASecretInACommentStaysInTheFile(t *testing.T) {
	file := "server: {secrets_dir: " + t.TempDir() + "}\nauth: {mode: local}\n" +
		"teams:\n  - {name: payments, topics: ['^p']}\n" +
		"# the old one\n# password: hunter2\n" + // above the key: the lines of the section
		"clusters:\n  - {id: a, sim: small}\n" +
		"export:\n  otlp: {url: 'http://c:4318'}\n  # headers: {X-Key: hunter2}\n"
	ex, err := ExtractSettings(file)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(ex.Sections, []string{"teams"}) || len(ex.HeldBack) != 2 {
		t.Fatalf("%+v", ex)
	}
	// The lines are those of the file, and no value is in them.
	if h := ex.HeldBack[0]; h.Section != "clusters" || !reflect.DeepEqual(h.Fields, []string{"comment, line 6"}) {
		t.Errorf("%+v", h)
	}
	if h := ex.HeldBack[1]; h.Section != "export" || !reflect.DeepEqual(h.Fields, []string{"comment, line 11"}) {
		t.Errorf("%+v", h)
	}
	if strings.Contains(ex.Text, "hunter2") {
		t.Errorf("the secret is in the text taken:\n%s", ex.Text)
	}
	// The file keeps them in force.
	_, m, err := Compose(file, ex.Text, Options{})
	if err != nil || !reflect.DeepEqual(m.KeptInFile, []string{"clusters", "export"}) {
		t.Errorf("%+v %v", m, err)
	}
	// The directory, cut out of auth.
	ldap := "auth:\n  mode: local\n  ldap:\n    url: ldaps://l\n    # bind_password: hunter2\n"
	ex, err = ExtractSettings(ldap)
	if err != nil || len(ex.HeldBack) != 1 || ex.HeldBack[0].Section != "auth.ldap" || !reflect.DeepEqual(ex.HeldBack[0].Fields, []string{"comment, line 5"}) {
		t.Errorf("%+v %v", ex, err)
	}
}

// A save (and so a rollback and an import, which end in it) is refused with the section and the line.
func TestASecretInACommentIsRefusedAtTheSave(t *testing.T) {
	file := "server: {listen: '127.0.0.1:0'}\nauth: {mode: local}\n"
	for name, text := range map[string]string{
		"clusters": "clusters:\n  - id: a\n    sim: small\n    # password: hunter2\n",
		"above":    "# was: token: hunter2\nteams:\n  - {name: t, topics: ['^t']}\n",
	} {
		err := Validate(file, text, "")
		var loc *Located
		if !errors.As(err, &loc) || strings.Contains(err.Error(), "hunter2") || !strings.Contains(err.Error(), "comment") {
			t.Errorf("%s: %v", name, err)
			continue
		}
		wantSection, wantLine := "clusters", 4
		if name == "above" {
			wantSection, wantLine = "teams", 1
		}
		if loc.Section != wantSection || loc.Line != wantLine || loc.FromFile {
			t.Errorf("%s: %+v", name, loc)
		}
	}
	// The same section without the secret, with the key cited, with a file: saved.
	for _, text := range []string{
		"clusters:\n  - id: a\n    sim: small\n    # password:\n    # password_file: /nowhere\n",
		"clusters:\n  - id: a\n    sim: small\n",
	} {
		if err := Validate(file, text, ""); err != nil {
			t.Errorf("%q: %v", text, err)
		}
	}
}

// Two forms of a secret in a comment that the first rules missed (train 2 27-X1, point D). A key of a secret
// that is alive, with no value, whose entries are commented out under it; and a comment at the end of the line
// of such a key. The rule is the safe one: a live key of a secret with no value of its own (empty, null, or a
// flow that opens) that has any text in its comment, or under it more indented commented lines that hold a
// value, is refused. A false alarm is refused, a leak is not; a _file key is not a key of a secret.
func TestASecretInTheCommentOfALiveKeyIsFound(t *testing.T) {
	for name, tc := range map[string]struct {
		text string
		want []int // the lines, from 1
	}{
		"entries commented under a live key":   {"export:\n  otlp:\n    url: http://c:4318\n    headers:\n    #   Authorization: Bearer abc\n", []int{4}},
		"a commented list under a live key":    {"clusters:\n  - id: a\n    sasl:\n      password:\n      #   - hunter2\n", []int{4}},
		"commented deeper than a live key":     {"export:\n  headers:\n  # X-Key: abc\n  #   more\n", []int{2}},
		"a live key with a null and a comment": {"clusters:\n  - id: a\n    sasl: {username: u}\n    password: ~ # hunter2\n", []int{4}},
		"after the colon":                      {"clusters:\n  - id: a\n    sasl:\n      password: # hunter2\n", []int{4}},
		"a note that looks like a value":       {"assistant:\n  api_key:   # old: sk-123\n", []int{2}},
		"an empty string and a comment":        {"clusters:\n  - id: a\n    sasl:\n      password: \"\"  # hunter2\n", []int{4}},
		"headers that open a flow":             {"export:\n  headers: { # Authorization: Bearer abc\n  }\n", []int{2}},
		"a list item key":                      {"export:\n  - headers: # abc\n", []int{2}},
		"quoted key":                           {"export:\n  \"token\":   # abc\n", []int{2}},

		"a live key with its entries alive":    {"export:\n  headers:\n    X-Key_file: /s/k\n    # a note\n", nil},
		"a file and a comment about the old":   {"clusters:\n  - id: a\n    sasl:\n      password_file: /x # ancien: hunter2\n", nil},
		"a file with no value and a comment":   {"clusters:\n  - id: a\n    sasl:\n      password_file: # the file of the password\n", nil},
		"a live key and nothing after":         {"clusters:\n  - id: a\n    sasl:\n      password:\n    retries: 3\n", nil},
		"a comment not indented under the key": {"export:\n    headers:\n  # X-Key: abc\n", nil},
		"a live key stops at a line of code":   {"export:\n  headers:\n  other: 1\n  #   X-Key: abc\n", nil},
		"an empty comment":                     {"clusters:\n  - id: a\n    sasl:\n      password: #\n", nil},
		"a value that is a secret is not this": {"clusters:\n  - id: a\n    sasl:\n      password: hunter2  # kept\n", nil},
		"a hash in a word":                     {"clusters:\n  - id: a\n    sasl:\n      password:#abc\n", nil},
		"a key that is not a secret":           {"clusters:\n  - id: a\n    name: # abc\n", nil},
		"a longer key":                         {"clusters:\n  - id: a\n    passwords: # abc\n    mypassword: # abc\n", nil},
	} {
		if got := commentSecretLines(tc.text); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: lines %v, want %v", name, got, tc.want)
		}
	}
	// Such a section is held back at the migration, and refused at the save, with its line and never its value.
	file := "server: {secrets_dir: " + t.TempDir() + "}\nauth: {mode: local}\nteams:\n  - {name: t, topics: ['^t']}\n" +
		"export:\n  otlp:\n    url: 'http://c:4318'\n    headers:\n    #   Authorization: Bearer hunter2\n" +
		"assistant:\n  api_key: # sk-hunter2\n"
	ex, err := ExtractSettings(file)
	if err != nil || !reflect.DeepEqual(ex.Sections, []string{"teams"}) || len(ex.HeldBack) != 2 ||
		!reflect.DeepEqual(ex.HeldBack[0].Fields, []string{"comment, line 8"}) || !reflect.DeepEqual(ex.HeldBack[1].Fields, []string{"comment, line 11"}) || strings.Contains(ex.Text, "hunter2") {
		t.Errorf("%+v %v", ex, err)
	}
	err = Validate("server: {listen: '127.0.0.1:0'}\nauth: {mode: local}\n", "export:\n  otlp:\n    url: 'http://c:4318'\n    headers:\n    #   Authorization: Bearer hunter2\n", "")
	var loc *Located
	if !errors.As(err, &loc) || strings.Contains(err.Error(), "hunter2") || loc.Section != "export" || loc.Line != 4 {
		t.Errorf("save: %v %+v", err, loc)
	}
}
