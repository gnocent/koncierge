package clusters

import (
	"net/http/httptest"
	"slices"
	"testing"
)

func schemaItems() []schemaItem {
	return []schemaItem{
		{Subject: "a", Type: "AVRO", Level: "BACKWARD", Versions: 3, ChangedAt: 5000},
		{Subject: "b", Type: "PROTOBUF", Level: "FULL_TRANSITIVE", Own: "FULL_TRANSITIVE", Versions: 1, ChangedAt: 1000, Unsigned: true},
		{Subject: "c", Type: "JSON", Level: "NONE", Own: "NONE", Versions: 3},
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
		{"/x?only=no_topic", []string{"a", "c", "d", "e"}},
		{"/x?only=changed", []string{"a", "b", "e"}},               // since 500: the default period is a day before now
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
	want := schemaSummary{Versions: 9, Inherited: 2, NoControl: 1, Changed: 2, Registered: 4, New: 2}
	if got != want {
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
