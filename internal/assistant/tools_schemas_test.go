package assistant

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// The views of the tool schemas tell the history, the usage and the difference of a subject, from the collection.
func TestTheSchemasToolTellsTheHistoryTheUsageAndTheDifference(t *testing.T) {
	b := ecoBench(t)
	h, err := b.try("schemas", `{"cluster":"demo","subject":"orders-value","view":"history"}`)
	if err != nil {
		t.Fatal(err)
	}
	if field(h, "subject") != "orders-value" || h["changes"] == nil || h["topic"] == nil || field(h, "followed_since") == "" {
		t.Errorf("history: %v", h)
	}
	for _, row := range rowsOf(t, h, "changes") {
		if row["when"] == "" || row["date_known"] == "" {
			t.Errorf("a change with no date said: %v", row)
		}
		if _, leaks := row["journal"]; leaks {
			t.Errorf("the entry of the journal reached the model: %v", row)
		}
	}
	if field(h, "link") != "/c/demo/schemas?subject=orders-value&view=history" {
		t.Errorf("link of the history: %v", h["link"])
	}
	u, err := b.try("schemas", `{"cluster":"demo","subject":"orders-value","view":"usage"}`)
	if err != nil {
		t.Fatal(err)
	}
	if tp := rowsOf(t, u, "topics"); len(tp) != 1 || field(tp[0], "topic") != "orders" || field(tp[0], "role") != "value" {
		t.Errorf("usage: %v", u)
	}
	if field(u, "compatibility_level") == "" || !strings.Contains(field(u, "update_order"), "first") && !strings.Contains(field(u, "update_order"), "order") {
		t.Errorf("usage without the order of the update: %v", u)
	}
	if tp := rowsOf(t, u, "topics")[0]; tp["produced_msg_per_s"] == nil || tp["produced_bytes_per_s"] == nil {
		t.Errorf("a topic of the subject says what is written to it in messages and in bytes: %v", tp)
	}
	if tp := rowsOf(t, u, "topics"); tp[0]["retention_ms"] != float64(7*24*3600*1000) || field(u, "link") != "/c/demo/schemas?subject=orders-value&view=full" {
		t.Errorf("retention and link of the usage: %v", u)
	}
	d, err := b.try("schemas", `{"cluster":"demo","subject":"orders-value","view":"diff","from":1,"to":2}`)
	if err != nil {
		t.Fatal(err)
	}
	if ch := rowsOf(t, d, "changes"); len(ch) != 1 || field(ch[0], "field") != "channel" || d["verdict"] == nil {
		t.Errorf("diff: %v", d)
	}
	// the version with one more field, that has a default, is read both ways
	if field(d, "update_order") != updateOrder("FULL") || field(d, "update_order_from") != "this change" {
		t.Errorf("order of the change: %v", d)
	}
	p, err := b.try("schemas", `{"cluster":"demo","subject":"payments-value","view":"diff","from":1,"to":1}`)
	if err == nil && p != nil {
		t.Errorf("a difference of a version with itself: %v", p)
	}
	if _, err := b.try("schemas", `{"cluster":"demo","view":"usage"}`); err == nil || !strings.Contains(err.Error(), "needs a subject") {
		t.Errorf("a view without a subject: %v", err)
	}
}

// A change that no verdict judges takes the order that the level asks for, and says that it was not checked.
func TestTheOrderOfADifferenceThatIsNotJudged(t *testing.T) {
	ans := map[string]any{}
	orderOfDiff(ans, "", "BACKWARD")
	if ans["update_order"] != updateOrder("BACKWARD") || !strings.Contains(field(ans, "update_order_from"), "not checked") {
		t.Errorf("from the level: %v", ans)
	}
	orderOfDiff(ans, "none", "")
	if !strings.HasPrefix(field(ans, "update_order"), "no order holds") {
		t.Errorf("neither side reads: %v", ans)
	}
}

// The list says the period that "changed" counts and takes the two particularities of it; a registry that fails says its tries.
func TestTheSchemasListTellsThePeriodAndTheFailingRegistry(t *testing.T) {
	b := ecoBench(t)
	for _, only := range []string{"topic_absent", "broken"} {
		ans, err := b.try("schemas", `{"cluster":"demo","only":"`+only+`"}`)
		if err != nil || ans["changed_since"] == nil {
			t.Errorf("only %s: %v %v", only, ans, err)
		}
	}
	x, ans := &exec{env: Env{Loc: time.UTC}}, map[string]any{}
	x.staleNote(ans, staleness{StaleSince: 1000, StaleReason: "unreachable", FailedTries: 3, NextTryAt: 2000, Addresses: []string{"http://registry:8081"}})
	if ans["failed_tries"] != 3 || ans["next_try_at"] == nil || ans["addresses"] == nil || !strings.Contains(field(ans, "stale_note"), "unreachable") {
		t.Errorf("stale: %v", ans)
	}
}

// While the registry has not been read once, the tool says that the reading is under way: it does not say that the registry has no
// subject for the topic, no "0 version", no "v0". A subject listed whose detail is not read yet says so, and gives no version.
func TestTheSchemasToolSaysAReadingUnderWayAndASubjectNotReadYet(t *testing.T) {
	b := newBench(t, ecoYAML) // no collection yet
	for _, args := range []string{`{"cluster":"demo","topic":"orders"}`, `{"cluster":"demo"}`, `{"cluster":"demo","subject":"orders-value"}`} {
		ans, err := b.try("schemas", args)
		if err != nil {
			t.Fatalf("%s: %v", args, err)
		}
		if ans["state"] != "reading" || !strings.Contains(field(ans, "note"), "first reading") {
			t.Errorf("%s: %v", args, ans)
		}
		for _, k := range []string{"subjects", "versions", "versions_total", "latest_version", "global_level"} {
			if _, ok := ans[k]; ok {
				t.Errorf("%s: %q is said while nothing was read: %v", args, k, ans)
			}
		}
		if strings.Contains(field(ans, "note"), "has no subject") {
			t.Errorf("%s: %v", args, ans)
		}
	}

	x := &exec{}
	rows := x.subjectRows("demo", []subjectItem{{Role: "value", Subject: "orders-value", Unread: true}, {Role: "key", Subject: "orders-key", Type: "AVRO", Version: 2, ID: 4, Level: "FULL"}})
	if rows[0].NotRead == "" || rows[0].Version != 0 || rows[0].Type != "" || rows[0].Level != "" {
		t.Errorf("a subject not read yet: %+v", rows[0])
	}
	raw, _ := json.Marshal(rows[0])
	if strings.Contains(string(raw), `"version"`) {
		t.Errorf("a version is said of a subject not read yet: %s", raw)
	}
	if rows[1].NotRead != "" || rows[1].Version != 2 || rows[1].Level != "FULL" {
		t.Errorf("a subject read: %+v", rows[1])
	}
}

// The list of subjects takes the filters and the sort of the API and tells the summary of the registry.
func TestSchemasListFiltersAndSummary(t *testing.T) {
	b := ecoBench(t)
	var api struct {
		Total   int
		Summary struct{ Versions int }
	}
	b.apiGet("/clusters/demo/schemas?type=AVRO&sort=versions", &api)
	ans := b.run("schemas", `{"cluster":"demo","type":"AVRO","sort":"versions"}`)
	if ans["subjects_matched"] != float64(api.Total) {
		t.Errorf("type=AVRO: %v, API total %d", ans["subjects_matched"], api.Total)
	}
	sum, _ := ans["summary"].(map[string]any)
	if sum == nil || sum["versions"] != float64(api.Summary.Versions) || api.Summary.Versions == 0 {
		t.Errorf("summary: %v, API %+v", ans["summary"], api.Summary)
	}
	if _, err := b.try("schemas", `{"cluster":"demo","only":"nothing"}`); err == nil {
		t.Errorf("a particularity that is not known must be refused")
	}
}

// The contexts of the registry are told when it has several, and left out for a registry without (Karapace) or with the default only.
func TestSchemaContextsAreToldOnlyWhenThereAreSeveral(t *testing.T) {
	x := &exec{}
	for _, none := range [][]string{nil, {"."}} {
		ans := map[string]any{}
		x.contextsNote(ans, none)
		if len(ans) != 0 {
			t.Errorf("%v: %v", none, ans)
		}
	}
	ans := map[string]any{}
	x.contextsNote(ans, []string{".", ".paris"})
	if c, _ := ans["contexts"].([]string); len(c) != 2 || ans["contexts_note"] == nil {
		t.Errorf("%v", ans)
	}
}

// A reference that was not read is not told as an unreadable text.
func TestAReferenceNotReadIsSaid(t *testing.T) {
	if got := notCompared("reference"); !strings.Contains(got, "by reference") {
		t.Error(got)
	}
}
