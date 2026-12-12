package config

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

const valueDoc = "clusters:\n" +
	"  - id: a\n" +
	"    name: Alpha\n" +
	"    bootstrap:\n" +
	"      - a1:9092\n" +
	"      - a2:9092\n" +
	"    sim: small\n" +
	"    future_key: kept\n" +
	"  - id: b\n" +
	"    sim: small\n" +
	"teams:\n" +
	"  - name: payments\n" +
	"    topics: ['^payments\\.']\n"

func valueJSON(t *testing.T, doc, key string) json.RawMessage {
	t.Helper()
	v, err := SectionValue(doc, key)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The value of a section is what its key holds, with the keys of the YAML.
func TestTheValueOfASectionIsWhatItsKeyHolds(t *testing.T) {
	got := string(valueJSON(t, valueDoc, "teams"))
	if got != `[{"name":"payments","topics":["^payments\\."]}]` {
		t.Fatal(got)
	}
	if v, err := SectionValue(valueDoc, "export"); err != nil || v != nil {
		t.Fatalf("a section that is not there has no value: %v %v", v, err)
	}
	ldap := "auth:\n  ldap:\n    url: ldaps://d:636\n    start_tls: false\n    reader_groups: [a]\n"
	if got := string(valueJSON(t, ldap, "auth.ldap")); got != `{"reader_groups":["a"],"start_tls":false,"url":"ldaps://d:636"}` {
		t.Fatal(got)
	}
}

// What a GET gives, a PUT gives back: the text of the section is not touched, comments included.
func TestAValueThatIsTheSectionGivesTheTextAsItIs(t *testing.T) {
	doc := "# who owns what\n" + valueDoc
	for _, key := range []string{"clusters", "teams", "export"} {
		text, err := SectionFromValue(doc, key, valueJSON(t, doc, key))
		if err != nil {
			t.Fatal(key, err)
		}
		parts, _ := SplitSettings(doc)
		want := ""
		for _, p := range parts {
			if p.Key == key {
				want = p.Text
			}
		}
		if text != want {
			t.Errorf("%s:\n%q\nwant\n%q", key, text, want)
		}
	}
	// A layout that the encoder would not write is kept too: nothing is re-written when nothing changes.
	odd := "teams:\n-   name:   payments\n    topics: [ '^payments\\.' ]   # note\n"
	if text, err := SectionFromValue(odd, "teams", valueJSON(t, odd, "teams")); err != nil || text != odd {
		t.Fatalf("%q %v", text, err)
	}
	// 5 and 5.0 are one number, a string that looks like one is not.
	n := "alerts:\n  min_duration: 5m\n  saturation_days: 5.0\n"
	if text, err := SectionFromValue(n, "alerts", json.RawMessage(`{"min_duration":"5m","saturation_days":5}`)); err != nil || text != n {
		t.Fatalf("%q %v", text, err)
	}
}

// A key that changes changes its line only: the order, the keys that the form does not know and the
// other scalars stay.
func TestAChangedKeyChangesItsLineOnly(t *testing.T) {
	v := valueJSON(t, valueDoc, "clusters")
	var l []map[string]any
	if err := json.Unmarshal(v, &l); err != nil {
		t.Fatal(err)
	}
	l[0]["name"] = "Alpha cluster"
	nv, _ := json.Marshal(l)
	got, err := SectionFromValue(valueDoc, "clusters", nv)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(strings.TrimSuffix(strings.SplitAfter(valueDoc, "teams:")[0], "teams:"), "name: Alpha\n", "name: Alpha cluster\n", 1)
	if got != want {
		t.Fatalf("\n%s\nwant\n%s", got, want)
	}
}

// Keys go, keys come at the end of their table, a list takes the length of the new one, a string that
// looks like something else is quoted.
func TestKeysGoAndComeAtTheEnd(t *testing.T) {
	cases := []struct{ name, doc, key, value, want string }{
		{"removed", valueDoc, "teams", `[{"name":"payments"}]`, "teams:\n  - name: payments\n"},
		{"added at the end", valueDoc, "teams", `[{"name":"payments","topics":["^payments\\."],"mail":{"to":["a@x"]}}]`,
			"teams:\n  - name: payments\n    topics: ['^payments\\.']\n    mail:\n      to:\n        - a@x\n"},
		{"list shorter", valueDoc, "clusters", `[{"id":"a","name":"Alpha","bootstrap":["a1:9092"],"sim":"small","future_key":"kept"}]`,
			"clusters:\n  - id: a\n    name: Alpha\n    bootstrap:\n      - a1:9092\n    sim: small\n    future_key: kept\n"},
		{"a new section", valueDoc, "export", `{"interval":"1m"}`, "export:\n  interval: 1m\n"},
		{"look-alikes", "assistant:\n  language: en\n", "assistant", `{"language":"true","model":"123","name":"null","x":"a: b"}`,
			"assistant:\n  language: \"true\"\n  model: \"123\"\n  name: \"null\"\n  x: 'a: b'\n"},
		{"a bool", "assistant:\n  mcp: false\n", "assistant", `{"mcp":true}`, "assistant:\n  mcp: true\n"},
		{"the directory", "auth:\n  ldap:\n    url: ldap://d\n", "auth.ldap", `{"url":"ldaps://d","start_tls":false}`, "auth:\n  ldap:\n    url: ldaps://d\n    start_tls: false\n"},
		{"a new directory", "", "auth.ldap", `{"url":"ldaps://d"}`, "auth:\n  ldap:\n    url: ldaps://d\n"},
		{"null removes", valueDoc, "teams", `null`, ""},
	}
	for _, c := range cases {
		got, err := SectionFromValue(c.doc, c.key, json.RawMessage(c.value))
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got != c.want {
			t.Errorf("%s:\n%q\nwant\n%q", c.name, got, c.want)
		}
		if got != "" {
			if _, err := ReplaceSection(c.doc, c.key, got); err != nil {
				t.Errorf("%s: the text is not a section: %v", c.name, err)
			}
		}
	}
}

func TestAValueThatCannotBeTakenIsRefused(t *testing.T) {
	deep := strings.Repeat("[", 80) + strings.Repeat("]", 80)
	for name, v := range map[string]string{"a key twice": `{"a":1,"a":2}`, "too deep": deep, "not json": `{"a":`} {
		if _, err := SectionFromValue(valueDoc, "teams", json.RawMessage(v)); !errors.Is(err, ErrBadValue) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := SectionFromValue(valueDoc, "server", json.RawMessage(`{}`)); err == nil {
		t.Error("a bootstrap key is not a section")
	}
}

const keyedDoc = "clusters:\n" +
	"  # first\n" +
	"  - id: a\n" +
	"    name: 'Alpha' # quoted on purpose\n" +
	"    sim: small\n" +
	"  # second\n" +
	"  - id: b\n" +
	"    name: Beta\n" +
	"    sim: small\n" +
	"  # third\n" +
	"  - id: c\n" +
	"    name: \"Gamma\"\n" +
	"    sim: small\n"

// sameAsValue checks that the text, taken as the section key of a document, holds the JSON value.
func sameAsValue(t *testing.T, text, key, value string) {
	t.Helper()
	want, err := parseJSONValue(json.RawMessage(value))
	if err != nil {
		t.Fatal(err)
	}
	have, err := SectionValue(text, key)
	if err != nil {
		t.Fatalf("%v\n%s", err, text)
	}
	if !sameValue(have, want.plain()) {
		t.Fatalf("the text does not hold the value:\n%s\nvalue %s", text, value)
	}
}

// Taking an element out of the middle of a list of tables (they share the key id) leaves the lines of the
// others as they were: the elements are matched by their id, not by their position.
func TestRemovingTheMiddleElementLeavesTheOthersAlone(t *testing.T) {
	value := `[{"id":"a","name":"Alpha","sim":"small"},{"id":"c","name":"Gamma","sim":"small"}]`
	got, err := SectionFromValue(keyedDoc, "clusters", json.RawMessage(value))
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(keyedDoc, "  # second\n  - id: b\n    name: Beta\n    sim: small\n", "", 1)
	if got != want {
		t.Fatalf("\n%s\nwant\n%s", got, want)
	}
	sameAsValue(t, got, "clusters", value)
}

// Moving a rule moves its comment with it, and a table that has no id is matched by name.
func TestMovingAnElementMovesItsComment(t *testing.T) {
	doc := "teams:\n" +
		"  # payments owns these\n" +
		"  - name: payments\n" +
		"    topics: ['^payments\\.']\n" +
		"  # orders owns these\n" +
		"  - name: orders\n" +
		"    topics: ['^orders\\.']\n"
	value := `[{"name":"orders","topics":["^orders\\."]},{"name":"payments","topics":["^payments\\."]}]`
	got, err := SectionFromValue(doc, "teams", json.RawMessage(value))
	if err != nil {
		t.Fatal(err)
	}
	sameAsValue(t, got, "teams", value)
	for _, c := range []struct{ comment, name string }{{"# payments owns these", "name: payments"}, {"# orders owns these", "name: orders"}} {
		i := strings.Index(got, c.comment)
		if i < 0 || !strings.HasPrefix(got[i+len(c.comment):], "\n  - "+c.name) {
			t.Errorf("the comment %q is not above %q:\n%s", c.comment, c.name, got)
		}
	}
	if strings.Index(got, "name: orders") > strings.Index(got, "name: payments") {
		t.Errorf("the order is not the one of the value:\n%s", got)
	}
}

// An element whose identity changes is a new one: the text stays right, the others keep their lines.
func TestRenamingAnElementKeepsTheTextRight(t *testing.T) {
	value := `[{"id":"a","name":"Alpha","sim":"small"},{"id":"b2","name":"Beta","sim":"small"},{"id":"c","name":"Gamma","sim":"small"}]`
	got, err := SectionFromValue(keyedDoc, "clusters", json.RawMessage(value))
	if err != nil {
		t.Fatal(err)
	}
	sameAsValue(t, got, "clusters", value)
	for _, line := range []string{"  # first\n  - id: a\n    name: 'Alpha' # quoted on purpose\n", "  # third\n  - id: c\n    name: \"Gamma\"\n"} {
		if !strings.Contains(got, line) {
			t.Errorf("the lines of an element that did not change are gone:\n%s", got)
		}
	}
}

// A name that two elements share is no identity: the elements are matched by position, the text is right.
func TestADuplicateIdentityFallsBackToPosition(t *testing.T) {
	doc := "teams:\n  - name: x\n    topics: [a]\n  - name: x\n    topics: [b]\n  - name: y\n    topics: [c]\n"
	value := `[{"name":"y","topics":["c"]},{"name":"x","topics":["a"]}]`
	got, err := SectionFromValue(doc, "teams", json.RawMessage(value))
	if err != nil {
		t.Fatal(err)
	}
	sameAsValue(t, got, "teams", value)
	// The same when the duplicate is in the value only.
	value = `[{"name":"x","topics":["a"]},{"name":"x","topics":["z"]}]`
	got, err = SectionFromValue("teams:\n  - name: x\n    topics: [a]\n  - name: y\n    topics: [b]\n", "teams", json.RawMessage(value))
	if err != nil {
		t.Fatal(err)
	}
	sameAsValue(t, got, "teams", value)
}

// With nothing changed, a list matched by identity gives the text as it is, comments and styles included.
func TestAKeyedListThatDoesNotChangeGivesTheTextAsItIs(t *testing.T) {
	text, err := SectionFromValue(keyedDoc, "clusters", valueJSON(t, keyedDoc, "clusters"))
	if err != nil || text != keyedDoc {
		t.Fatalf("%q %v", text, err)
	}
}

// A list in flow style that does not change is not quoted by the writing of another one: the diff of a form shows the line that
// changed, not every `bootstrap: [host:9092]` of the section.
func TestAFlowListKeepsItsPlainWords(t *testing.T) {
	doc := "clusters:\n  - id: a\n    bootstrap: [h1:1]\n  - id: b\n    bootstrap: [h1:1]\n"
	raw := valueJSON(t, doc, "clusters")
	changed := strings.Replace(string(raw), `"h1:1"`, `"h2:2"`, 1)
	got, err := SectionFromValue(doc, "clusters", json.RawMessage(changed))
	if err != nil {
		t.Fatal(err)
	}
	if want := "clusters:\n  - id: a\n    bootstrap: [h2:2]\n  - id: b\n    bootstrap: [h1:1]\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	// What YAML would read as another thing stays quoted.
	odd := strings.Replace(string(raw), `"h1:1"`, `"a: b"`, 1)
	if got, err = SectionFromValue(doc, "clusters", json.RawMessage(odd)); err != nil || !strings.Contains(got, `['a: b']`) {
		t.Fatalf("%v %q", err, got)
	}
}
