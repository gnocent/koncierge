package config

import (
	"encoding/json"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// Scalars that look like something else than what the configuration reads are shown as it reads them,
// and a section goes back to the text it came from, whatever the scalars.
const scalarDoc = "clusters:\n" +
	"  - id: 007\n" +
	"    name: yes\n" +
	"    bootstrap:\n" +
	"      - a:9092\n" +
	"    port: \"9092\"\n" +
	"    ratio: 1.5\n" +
	"    legacy: 1e3\n" +
	"    hex: 0x10\n" +
	"    on: true\n" +
	"    maybe: ~\n" +
	"    empty:\n" +
	"    note: True\n" +
	"  - id: 008\n" +
	"    name: Beta\n"

func clusterList(t *testing.T, raw json.RawMessage) []map[string]any {
	t.Helper()
	var l []map[string]any
	if err := json.Unmarshal(raw, &l); err != nil {
		t.Fatal(err)
	}
	return l
}

func TestScalarsAreShownAsTheConfigurationReadsThem(t *testing.T) {
	c := clusterList(t, valueJSON(t, scalarDoc, "clusters"))[0]
	want := map[string]any{
		"id": "007", "name": "yes", "port": "9092", "ratio": 1.5, "legacy": "1e3", "hex": "0x10",
		"on": true, "maybe": "~", "empty": nil, "note": "True",
	}
	for k, w := range want {
		if c[k] != w {
			t.Errorf("%s: %#v, want %#v", k, c[k], w)
		}
	}
	// A string field is a string whatever the text; a null there is the empty string.
	typed := "clusters:\n  - id: 7\n    name: ~\n    client_id: 1e3\n"
	if c := clusterList(t, valueJSON(t, typed, "clusters"))[0]; c["id"] != "7" || c["name"] != "" || c["client_id"] != "1e3" {
		t.Errorf("%#v", c)
	}
	// A bool or a number field gives its bool or number, even from a text that is not the canonical one.
	if v := valueJSON(t, "assistant:\n  mcp: yes\n", "assistant"); string(v) != `{"mcp":true}` {
		t.Errorf("%s", v)
	}
}

func TestASectionWithOddScalarsGoesBackAsItIs(t *testing.T) {
	text, err := SectionFromValue(scalarDoc, "clusters", valueJSON(t, scalarDoc, "clusters"))
	if err != nil {
		t.Fatal(err)
	}
	parts, _ := SplitSettings(scalarDoc)
	if text != parts[0].Text {
		t.Fatalf("%q\nwant\n%q", text, parts[0].Text)
	}
	// Changing another field touches none of those lines.
	l := clusterList(t, valueJSON(t, scalarDoc, "clusters"))
	l[0]["client_id"] = "kc"
	nv, _ := json.Marshal(l)
	got, err := SectionFromValue(scalarDoc, "clusters", nv)
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Replace(scalarDoc, "    note: True\n", "    note: True\n    client_id: kc\n", 1); got != want {
		t.Fatalf("%q\nwant\n%q", got, want)
	}
}

// 007 and 7 are two identities; an element whose id is 007 stays itself when the list is changed around.
func TestAnIdThatLooksLikeANumberKeepsItsElement(t *testing.T) {
	l := clusterList(t, valueJSON(t, scalarDoc, "clusters"))
	l[0], l[1] = l[1], l[0] // the elements swap places
	nv, _ := json.Marshal(l)
	got, err := SectionFromValue(scalarDoc, "clusters", nv)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "id: 007\n") || strings.Contains(got, "id: 7") || !strings.Contains(got, "name: yes\n") || !strings.Contains(got, "ratio: 1.5\n") {
		t.Fatalf("the element was rebuilt:\n%s", got)
	}
	// The same in a list that has no type: the identity is the value.
	un := "alerts:\n  x:\n    - id: 007\n      v: 1\n    - id: 1.0\n      v: 2\n"
	text, err := SectionFromValue(un, "alerts", json.RawMessage(`{"x":[{"id":1,"v":2},{"id":"007","v":3}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if want := "alerts:\n  x:\n    - id: 1.0\n      v: 2\n    - id: 007\n      v: 3\n"; text != want {
		t.Fatalf("%q\nwant\n%q", text, want)
	}
}

// A string that YAML would read as something else is written between quotes, and read back as a string
// by the configuration.
func TestAStringThatLooksLikeSomethingElseIsQuoted(t *testing.T) {
	for _, s := range []string{"yes", "No", "on", "007", "7", "null", "~", "1e3", "0x10", "true", "1.5", ""} {
		raw, _ := json.Marshal([]map[string]any{{"id": "a", "name": s}})
		text, err := SectionFromValue("", "clusters", raw)
		if err != nil {
			t.Fatal(s, err)
		}
		if !strings.Contains(text, "name: \""+s+"\"") {
			t.Errorf("%q is not quoted:\n%s", s, text)
		}
		var cfg Config
		if err := yaml.Unmarshal([]byte(text), &cfg); err != nil || len(cfg.Clusters) != 1 || cfg.Clusters[0].Name != s {
			t.Errorf("%q read back as %#v (%v)", s, cfg.Clusters, err)
		}
		if v := clusterList(t, valueJSON(t, text, "clusters"))[0]["name"]; v != s {
			t.Errorf("%q shown as %#v", s, v)
		}
	}
	// A plain word stays plain.
	if text, _ := SectionFromValue("", "clusters", json.RawMessage(`[{"id":"a","name":"Alpha"}]`)); !strings.Contains(text, "name: Alpha\n") {
		t.Errorf("%s", text)
	}
}
