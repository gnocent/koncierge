package api

import (
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/store"
)

func TestAVersionNamesWhatItChanged(t *testing.T) {
	s := newSettingsEnv(t)
	cluster := func(id, server string) string {
		return "  - id: " + id + "\n    bootstrap: ['" + server + ":9092']\n"
	}
	rules := "alerts:\n  min_duration: 2m\n  rules:\n    - name: late\n    - name: big\n  events:\n    - name: gone\n"
	s.version("boss", store.SettingUI, rules+"clusters:\n"+cluster("a", "hidden-host")+cluster("b", "h"), "")
	// b is renamed c and five others come, a moves; a rule and a key of alerts go.
	v2 := "alerts:\n  rules:\n    - name: big\n  events:\n    - name: gone\nclusters:\n" + cluster("a", "hidden-other") +
		cluster("c", "h") + cluster("d", "h") + cluster("e", "h") + cluster("f", "h") + cluster("g", "h") + cluster("h", "h")
	s.version("boss", store.SettingUI, v2, "")
	s.version("boss", store.SettingUI, "# a comment only\n"+strings.Replace(v2, "clusters:\n", "clusters:\n  # here\n", 1)+"teams: []\n", "")
	s.version("boss", store.SettingUI, "clusters: []\n", "")
	s.version("boss", store.SettingUI, "clusters:\n  - id: a\n    a_field_of_later: 1\n", "")

	list := s.root("GET", "/api/v1/settings/versions", "")
	var got struct{ Versions []map[string]json.RawMessage }
	decode(t, list, &got)
	if len(got.Versions) != 5 {
		t.Fatal(list.Body.String())
	}
	changes := func(raw json.RawMessage) map[string]sectionChange {
		t.Helper()
		if strings.Contains(string(raw), "hidden") || strings.Contains(string(raw), "9092") || strings.Contains(string(raw), "2m") {
			t.Errorf("a value is in %s", raw)
		}
		var l []sectionChange
		if err := json.Unmarshal(raw, &l); err != nil {
			t.Fatalf("%v in %s", err, raw)
		}
		out := map[string]sectionChange{}
		for _, c := range l {
			out[c.Section] = c
		}
		return out
	}
	said := func(label string, c sectionChange, status, added, removed, changed string) {
		t.Helper()
		b, _ := json.Marshal([]any{c.Status, c.Added, c.Removed, c.Changed})
		want := `["` + status + `",` + added + "," + removed + "," + changed + "]"
		if string(b) != want || c.Apply == "" {
			t.Errorf("%s: %s, want %s", label, b, want)
		}
	}
	const none = `{"count":0,"names":[]}`
	at := func(id int) map[string]sectionChange { return changes(got.Versions[5-id]["changes"]) }

	v := at(1)
	said("first: alerts", v["alerts"], "added", `{"count":4,"names":["late","big","gone","min_duration"]}`, none, none)
	v = at(2)
	said("renamed", v["clusters"], "changed", `{"count":6,"names":["c","d","e","f","g"]}`, `{"count":1,"names":["b"]}`, `{"count":1,"names":["a"]}`)
	said("a rule gone", v["alerts"], "changed", none, `{"count":2,"names":["late","min_duration"]}`, none)
	if c := v["clusters"]; c.LinesAdded == 0 || c.LinesRemoved == 0 {
		t.Errorf("lines: %+v", c)
	}
	v = at(3)
	said("comments", v["clusters"], "changed", none, none, none)
	said("an empty list", v["teams"], "added", none, none, none)
	v = at(4)
	said("emptied", v["clusters"], "changed", none, `{"count":7,"names":["a","c","d","e","f"]}`, none)
	said("removed", v["alerts"], "removed", none, `{"count":2,"names":["big","gone"]}`, none)
	for _, i := range []int{0} { // version 5 does not read
		if raw, ok := got.Versions[i]["changes"]; ok {
			t.Errorf("unreadable: %s", raw)
		}
	}

	// The detail follows against: what coming back to version 1 would do.
	var one struct{ Version map[string]json.RawMessage }
	decode(t, s.root("GET", "/api/v1/settings/versions/1?against=4", ""), &one)
	said("back to 1", changes(one.Version["changes"])["clusters"], "changed", `{"count":2,"names":["a","b"]}`, none, none)
}
