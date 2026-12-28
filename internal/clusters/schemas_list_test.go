package clusters

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"slices"
	"testing"

	"koncierge/internal/store"
)

func schemaItems() []schemaItem {
	return []schemaItem{
		{Subject: "a", Type: "AVRO", Level: "BACKWARD", Versions: 3, ChangedAt: 5000, Broken: "backward"},
		{Subject: "b", Type: "PROTOBUF", Level: "FULL_TRANSITIVE", Own: "FULL_TRANSITIVE", Versions: 1, ChangedAt: 1000, Unsigned: true},
		{Subject: "c", Type: "JSON", Level: "NONE", Own: "NONE", Versions: 3, NoTopic: noTopicAbsent, Broken: "backward"},
		{Subject: "d", Unread: true},
		{Subject: "e", Type: "AVRO", Level: "BACKWARD_TRANSITIVE", Versions: 2, Deleted: true, ChangedAt: 9000},
	}
}

func schemaListOf(t *testing.T, url string) ([]string, error) {
	t.Helper()
	q, err := schemaQueryOf(httptest.NewRequest("GET", url, nil), 86_400_500)
	if err != nil {
		return nil, err
	}
	topics := func(n string) int { return map[string]int{"b": 1}[n] }
	var out []schemaItem
	for _, it := range schemaItems() {
		if q.keeps(it, topics) {
			out = append(out, it)
		}
	}
	sortSchemas(out, q.Sort)
	return subjectNames(out), nil
}

func TestSchemaListFilters(t *testing.T) {
	for _, c := range []struct {
		url  string
		want []string
	}{
		{"/x", []string{"a", "b", "c", "d", "e"}},
		{"/x?type=AVRO", []string{"a", "e"}},
		{"/x?type=AVRO&type=JSON", []string{"a", "c", "e"}},
		{"/x?level=BACKWARD", []string{"a", "e"}}, // the family takes its transitive variant
		{"/x?level=FULL", []string{"b"}},
		{"/x?level=NONE&type=AVRO", nil},
		{"/x?only=own", []string{"b", "c"}},
		{"/x?only=deleted", []string{"e"}},
		{"/x?only=topic_absent", []string{"c"}},
		{"/x?only=broken", []string{"a"}}, // broken and changed in the period
		{"/x?only=no_topic", []string{"a", "c", "d", "e"}},
		{"/x?only=changed", []string{"a", "b", "e"}},               // the default period is 7 days before now
		{"/x?only=changed&changed_since=5000", []string{"a", "e"}}, // a date that is not known is never changed
		{"/x?only=own&only=changed&changed_since=500", []string{"b"}},
		{"/x?sort=versions", []string{"a", "c", "e", "b", "d"}},
		{"/x?sort=changed", []string{"e", "a", "b", "c", "d"}}, // the date not known last, by name
	} {
		got, err := schemaListOf(t, c.url)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: %v %v, want %v", c.url, got, err, c.want)
		}
	}
	for _, bad := range []string{"/x?type=XML", "/x?level=FULL_TRANSITIVE", "/x?only=zz", "/x?sort=date", "/x?changed_since=-1"} {
		if _, err := schemaListOf(t, bad); err == nil {
			t.Errorf("%s: no error", bad)
		}
	}
}

func TestSchemaListSummaryAndLevels(t *testing.T) {
	q := schemaQuery{SinceMs: 4000}
	first := func(n string) int64 { return map[string]int64{"a": 100, "c": 6000, "e": 7000}[n] }
	got := summarize(schemaItems(), q, 4, first, 50)
	absent := 1
	want := schemaSummary{Versions: 9, Inherited: 2, NoControl: 1, Changed: 2, Registered: 4, New: 2, TopicAbsent: &absent, Broken: 1}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("summary %+v, want %+v", got, want)
	}
	if got := summarize(schemaItems(), q, 0, first, 0); got.New != 0 {
		t.Errorf("not followed yet: %d new", got.New)
	}
	lv := schemaLevels(schemaItems())
	if lv["BACKWARD"] != 2 || lv["FULL"] != 1 || lv["NONE"] != 1 || len(lv) != 3 {
		t.Errorf("levels %v", lv)
	}
}

func TestSchemaListOverHTTP(t *testing.T) {
	r := schemasRig(t)
	var list schemasOut
	if status := r.get("/api/v1/clusters/demo/schemas?type=AVRO&level=FULL", &list); status != 200 || !slices.Equal(subjectNames(list.Items), []string{"audit-log-value"}) {
		t.Fatalf("filtered: %d %v", status, subjectNames(list.Items))
	}
	if list.Summary == nil || list.Listed != 8 || list.Levels["FULL"] != 1 {
		t.Errorf("summary %+v levels %v", list.Summary, list.Levels)
	}
	if status := r.get("/api/v1/clusters/demo/schemas?type=XML", &list); status != 400 {
		t.Errorf("unknown type: %d", status)
	}
}

func TestTheListNamesItsPeriod(t *testing.T) {
	q, err := schemaQueryOf(httptest.NewRequest("GET", "/x", nil), 1_000_000_000)
	if err != nil || q.SinceMs != 1_000_000_000-7*86_400_000 {
		t.Fatalf("default: %d %v", q.SinceMs, err)
	}
	r := schemasRig(t)
	var list schemasOut
	if status := r.get("/api/v1/clusters/demo/schemas?changed_since=1234", &list); status != 200 || list.ChangedSince != 1234 {
		t.Errorf("asked: %d %d", status, list.ChangedSince)
	}
	if status := r.get("/api/v1/clusters/demo/schemas", &list); status != 200 || list.ChangedSince == 1234 || list.ChangedSince == 0 {
		t.Errorf("default: %d %d", status, list.ChangedSince)
	}
}

func TestBrokenFollowsTheLevel(t *testing.T) {
	yes, no := true, false
	for _, c := range []struct {
		level             string
		backward, forward *bool
		want              string
	}{
		{"BACKWARD", &no, &no, "backward"},
		{"BACKWARD_TRANSITIVE", &yes, &no, ""},
		{"FORWARD", &no, &yes, ""},
		{"FORWARD", &yes, &no, "forward"},
		{"FULL", &no, &no, "both"},
		{"FULL_TRANSITIVE", &yes, &no, "forward"},
		{"NONE", &no, &no, "backward"},
		{"BACKWARD", nil, nil, ""},
	} {
		if got := brokenOf(c.level, schemaShape{Backward: c.backward, Forward: c.forward}); got != c.want {
			t.Errorf("%s: %q, want %q", c.level, got, c.want)
		}
	}
}

// The list says of each subject what its usage says: why it has no topic, and who refers to it.
func TestTheListSaysWhyThereIsNoTopic(t *testing.T) {
	r := schemasRig(t)
	var list schemasOut
	if status := r.get("/api/v1/clusters/demo/schemas", &list); status != 200 {
		t.Fatalf("list: %d", status)
	}
	without, referred := 0, 0
	for _, it := range list.Items {
		var u usageOut
		if status := r.get("/api/v1/clusters/demo/schemas/"+it.Subject+"/usage", &u); status != 200 {
			t.Fatalf("%s: %d", it.Subject, status)
		}
		if it.NoTopic != u.NoTopic || it.ReferencedBy != len(u.ReferencedBy) {
			t.Errorf("%s: %q %d, usage %q %+v", it.Subject, it.NoTopic, it.ReferencedBy, u.NoTopic, u.ReferencedBy)
		}
		if it.NoTopic != "" {
			without++
		}
		referred += it.ReferencedBy
	}
	if without == 0 || referred == 0 {
		t.Errorf("the demo shows neither: %d without a topic, %d references", without, referred)
	}
}

func TestLevelsIgnoreTheirOwnFilter(t *testing.T) {
	r := schemasRig(t)
	var all, one schemasOut
	r.get("/api/v1/clusters/demo/schemas", &all)
	if status := r.get("/api/v1/clusters/demo/schemas?level=FULL", &one); status != 200 || one.Total >= all.Total || !reflect.DeepEqual(one.Levels, all.Levels) {
		t.Errorf("%d: %d of %d, levels %v, want %v", status, one.Total, all.Total, one.Levels, all.Levels)
	}
}

// The list of a registry says which subject its last version breaks.
func TestTheListSaysWhatIsBroken(t *testing.T) {
	r, _ := shapeRig(t, 1, 2)
	r.pass()
	var list schemasOut
	if status := r.get("/api/v1/clusters/demo/schemas", &list); status != 200 || len(list.Items) != 1 || list.Items[0].Broken != "backward" {
		t.Errorf("%d %+v", status, list.Items)
	}
}

// A subject changed whose new version could not be compared is not one that reads: it is counted apart, and no 0 is said
// for the broken ones.
func TestAChangedSubjectNotJudgedIsNotReadable(t *testing.T) {
	yes := true
	detail := func(latest int, shapes ...schemaShape) subjectState {
		d := schemaDetail{Type: "JSON", Shapes: shapes}
		for _, sh := range shapes {
			d.Versions = append(d.Versions, sh.Version)
		}
		d.Latest.Version = latest
		return subjectState{ReadMs: 1, Detail: d}
	}
	one, two := schemaShape{Version: 1}, schemaShape{Version: 2}
	judged := schemaShape{Version: 2, Backward: &yes, Forward: &yes}
	uncounted := detail(2, one, two)
	snap := schemaSnap{GlobalLevel: "BACKWARD", subject: map[string]subjectState{
		"judged": detail(2, one, judged), "not-judged": uncounted, "first": detail(1, one), "unread": {},
	}}
	items := func(names ...string) []schemaItem {
		var out []schemaItem
		for _, n := range names {
			it := snap.item(n)
			it.ChangedAt = 5000
			out = append(out, it)
		}
		return out
	}
	served := func(names ...string) map[string]any {
		t.Helper()
		s := summarize(items(names...), schemaQuery{SinceMs: 4000}, 0, func(string) int64 { return 0 }, 0)
		raw, err := json.Marshal(s)
		var m map[string]any
		if err == nil {
			err = json.Unmarshal(raw, &m)
		}
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	if m := served("judged", "first"); m["unjudged"] != 0.0 || m["broken"] != 0.0 {
		t.Errorf("all judged: %v", m)
	}
	m := served("judged", "not-judged", "unread")
	if _, ok := m["broken"]; ok || m["unjudged"] != 2.0 {
		t.Errorf("two not judged: %v", m)
	}
	broken := items("not-judged")[0]
	broken.Broken = "backward"
	got := summarize(append(items("not-judged"), broken), schemaQuery{SinceMs: 4000}, 0, func(string) int64 { return 0 }, 0)
	if got.Broken != 1 {
		t.Errorf("a known broken one stays counted: %+v", got)
	}
}

// The version a change touched is served with it; a level or a mode touches none, and an undated change says nothing.
func TestTheListNamesTheVersionThatChanged(t *testing.T) {
	r, _ := shapeRig(t, 1, 2)
	r.pass()
	for _, c := range []struct {
		last store.SchemaLastChange
		want int
	}{
		{store.SchemaLastChange{Kind: store.SchemaSoftDeleted, Version: 1, LastMs: 5000}, 1},
		{store.SchemaLastChange{Kind: store.SchemaLevel, LastMs: 5000}, 0},
		{store.SchemaLastChange{Kind: store.SchemaRegistered, Version: 2}, 0},
	} {
		r.c.schemaSt.lastChanges = func(context.Context, int64) (map[string]store.SchemaLastChange, error) {
			return map[string]store.SchemaLastChange{"s-value": c.last}, nil
		}
		var list schemasOut
		if status := r.get("/api/v1/clusters/demo/schemas", &list); status != 200 || len(list.Items) != 1 || list.Items[0].ChangeVersion != c.want {
			t.Errorf("%+v: %d %+v", c.last, status, list.Items)
		}
	}
}
