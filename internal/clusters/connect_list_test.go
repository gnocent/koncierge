package clusters

import (
	"slices"
	"strings"
	"testing"
)

// The list filters by type and class, counts what each filter would keep, and sorts by health, failed tasks, failures, lag or name.
func TestConnectListFiltersCountsAndSorts(t *testing.T) {
	r := connectSimRig(t)
	r.c.ReadConnectNow(r.ctx)
	if got := connectorNames(r.connectList("?type=sink").Items); !slices.Equal(got, []string{"audit-sink", "clickstream-archive", "warehouse-sink"}) {
		t.Errorf("type=sink: %v", got)
	}
	all := r.connectList("")
	if all.Types["sink"] != 3 || all.Types["source"] != 1 || len(all.Classes) != 4 || all.OtherClasses != 0 {
		t.Errorf("types %v classes %v other %d", all.Types, all.Classes, all.OtherClasses)
	}
	// The counts of the types are those under the other filters: with state=FAILED only audit-sink is left.
	failed := r.connectList("?state=FAILED")
	if failed.Types["sink"] != 1 || failed.Types["source"] != 0 || failed.Counts["ALL"] != 4 {
		t.Errorf("under state=FAILED: types %v counts %v", failed.Types, failed.Counts)
	}
	if got := connectorNames(r.connectList("?class=io.confluent.connect.jdbc.JdbcSourceConnector").Items); !slices.Equal(got, []string{"orders-source"}) {
		t.Errorf("class: %v", got)
	}
	if got := connectorNames(r.connectList("?sort=name").Items); !slices.Equal(got, []string{"audit-sink", "clickstream-archive", "orders-source", "warehouse-sink"}) {
		t.Errorf("sort=name: %v", got)
	}
	if got := connectorNames(r.connectList("?sort=failed_tasks").Items); got[0] != "audit-sink" {
		t.Errorf("sort=failed_tasks: %v", got)
	}
	// q finds a connector by the name of a topic it works on too.
	topic := all.Items[0].Topics[0]
	if got := connectorNames(r.connectList("?q=" + strings.ToUpper(topic)).Items); !slices.Contains(got, all.Items[0].Name) {
		t.Errorf("q=%s: %v", topic, got)
	}
	for _, bad := range []string{"?type=both", "?sort=colour"} {
		if status := r.get("/api/v1/clusters/demo/connect"+bad, nil); status != 400 {
			t.Errorf("%s: %d", bad, status)
		}
	}
	// The lag of a sink is the one of its group, as the groups list it; a source has none.
	by := map[string]connectorItem{}
	for _, it := range all.Items {
		by[it.Name] = it
	}
	if by["warehouse-sink"].Lag == nil || by["orders-source"].Lag != nil {
		t.Errorf("lag: %+v %+v", by["warehouse-sink"].Lag, by["orders-source"].Lag)
	}
}

// The failures of the last 7 days are counted from the journal, by connector, and the list can be sorted by them.
func TestConnectListCountsTheFailuresOfSevenDays(t *testing.T) {
	r := connectSimRig(t)
	r.c.ReadConnectNow(r.ctx)
	for range 3 {
		if _, err := r.c.History().RecordEvent(r.ctx, "connector.failed", "warn", "main/warehouse-sink", 0, map[string]any{"connector": "warehouse-sink"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.c.History().RecordEvent(r.ctx, "connector.failed", "warn", "main/orders-source", 0, map[string]any{"connector": "orders-source"}); err != nil {
		t.Fatal(err)
	}
	by := map[string]int{}
	for _, it := range r.connectList("").Items {
		by[it.Name] = it.Failures7d
	}
	if by["warehouse-sink"] != 3 || by["orders-source"] != 1 || by["audit-sink"] != 0 {
		t.Errorf("failures_7d: %v", by)
	}
	if got := connectorNames(r.connectList("?sort=failures").Items); got[0] != "warehouse-sink" || got[1] != "orders-source" {
		t.Errorf("sort=failures: %v", got)
	}
}

// A list that keeps nothing says so with empty lists, never with null: the screen reads classes and items as lists.
func TestConnectListEmptyListsAreNotNull(t *testing.T) {
	r := connectSimRig(t)
	r.c.ReadConnectNow(r.ctx)
	var m map[string]any
	if status := r.get("/api/v1/clusters/demo/connect?state=OTHER", &m); status != 200 {
		t.Fatalf("status %d", status)
	}
	for _, k := range []string{"classes", "items", "clusters"} {
		if l, ok := m[k].([]any); !ok || len(l) != 0 && k != "clusters" {
			t.Errorf("%s: %#v", k, m[k])
		}
	}
	if m["total"] != float64(0) {
		t.Errorf("total %v", m["total"])
	}
}
