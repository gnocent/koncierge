package clusters

import (
	"context"
	"encoding/json"
	"testing"
)

type criticalRow struct {
	Name     string `json:"name"`
	Critical bool   `json:"critical"`
}

type criticalMarkOut struct {
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Critical bool   `json:"critical"`
	Author   string `json:"author"`
	Orphan   bool   `json:"orphan"`
}

// An operator marks a topic and a group critical: the lists and the details say so, the filter keeps them,
// the list of the marks gives them, the audit trail keeps one line each, and a reader may not.
func TestAnOperatorMarksATopicAndAGroupCritical(t *testing.T) {
	r, op, reader, sam := catalogRig(t)
	var groups struct {
		Items []criticalRow `json:"items"`
	}
	if status := reader.fetch("GET", "/api/v1/clusters/a/groups", nil, &groups); status != 200 || len(groups.Items) < 2 {
		t.Fatalf("groups: %d %+v", status, groups)
	}
	group := groups.Items[0].Name

	var mark criticalMarkOut
	if status := op.fetch("PUT", "/api/v1/clusters/a/topics/orders/critical", map[string]any{"critical": true}, &mark); status != 200 ||
		mark.Kind != "topic" || mark.Name != "orders" || !mark.Critical || mark.Author != "olga" {
		t.Fatalf("topic: %d %+v", status, mark)
	}
	if status := op.fetch("PUT", "/api/v1/clusters/a/groups/"+group+"/critical", map[string]any{"critical": true}, &mark); status != 200 || mark.Kind != "group" || !mark.Critical {
		t.Fatalf("group: %d %+v", status, mark)
	}
	// Doing it again changes nothing and writes no line: one line each.
	op.fetch("PUT", "/api/v1/clusters/a/topics/orders/critical", map[string]any{"critical": true}, nil)
	journal, err := r.st.AuditsOf(context.Background(), "a/orders", 10, 0)
	if err != nil || len(journal) != 1 || journal[0].Action != "critical.update" || journal[0].Actor != "olga" {
		t.Fatalf("journal: %+v %v", journal, err)
	}
	var d struct {
		Kind     string
		Critical bool
	}
	if err := json.Unmarshal(journal[0].Details, &d); err != nil || d.Kind != "topic" || !d.Critical {
		t.Errorf("details: %s %v", journal[0].Details, err)
	}

	// The readers see it on the rows and the details, and the filter keeps the marked ones only.
	var topics struct {
		Items []criticalRow `json:"items"`
	}
	if status := reader.fetch("GET", "/api/v1/clusters/a/topics", nil, &topics); status != 200 {
		t.Fatalf("topics: %d", status)
	}
	for _, it := range topics.Items {
		if it.Critical != (it.Name == "orders") {
			t.Errorf("topic %s: critical %v", it.Name, it.Critical)
		}
	}
	if status := reader.fetch("GET", "/api/v1/clusters/a/topics?critical=true", nil, &topics); status != 200 || len(topics.Items) != 1 || topics.Items[0].Name != "orders" {
		t.Errorf("filter of the topics: %d %+v", status, topics.Items)
	}
	if status := reader.fetch("GET", "/api/v1/clusters/a/groups?critical=true", nil, &groups); status != 200 || len(groups.Items) != 1 || groups.Items[0].Name != group || !groups.Items[0].Critical {
		t.Errorf("filter of the groups: %d %+v", status, groups.Items)
	}
	var topic, grp struct {
		Summary criticalRow `json:"summary"`
	}
	if status := reader.fetch("GET", "/api/v1/clusters/a/topics/orders", nil, &topic); status != 200 || !topic.Summary.Critical {
		t.Errorf("topic detail: %d %+v", status, topic)
	}
	var other struct {
		Summary criticalRow `json:"summary"`
	}
	if status := reader.fetch("GET", "/api/v1/clusters/a/topics/payments", nil, &other); status != 200 || other.Summary.Critical {
		t.Errorf("another topic: %d %+v", status, other)
	}
	if status := reader.fetch("GET", "/api/v1/clusters/a/groups/"+group, nil, &grp); status != 200 || !grp.Summary.Critical {
		t.Errorf("group detail: %d %+v", status, grp)
	}
	var list struct {
		Items []criticalMarkOut `json:"items"`
	}
	if status := reader.fetch("GET", "/api/v1/clusters/a/critical", nil, &list); status != 200 || len(list.Items) != 2 || list.Items[0].Kind != "group" || list.Items[1].Name != "orders" || list.Items[0].Orphan {
		t.Errorf("list: %d %+v", status, list.Items)
	}
	// Another cluster has no mark.
	if status := reader.fetch("GET", "/api/v1/clusters/b/topics?critical=true", nil, &topics); status != 200 || len(topics.Items) != 0 {
		t.Errorf("cluster b: %d %+v", status, topics.Items)
	}

	// Who may not: a reader (403), a person who sees nothing (404 as for an unknown cluster), a body without the field (400),
	// an object that does not exist (404).
	if status, _ := reader.do("PUT", "/api/v1/clusters/a/topics/payments/critical", map[string]any{"critical": true}); status != 403 {
		t.Errorf("reader: %d", status)
	}
	if status, _ := sam.do("PUT", "/api/v1/clusters/a/topics/payments/critical", map[string]any{"critical": true}); status != 404 {
		t.Errorf("stranger: %d", status)
	}
	if status, _ := op.do("PUT", "/api/v1/clusters/a/topics/payments/critical", map[string]any{}); status != 400 {
		t.Errorf("no field: %d", status)
	}
	if status, _ := op.do("PUT", "/api/v1/clusters/a/topics/ghost/critical", map[string]any{"critical": true}); status != 404 {
		t.Errorf("a topic that does not exist: %d", status)
	}
	if status, _ := op.do("PUT", "/api/v1/clusters/a/groups/ghost/critical", map[string]any{"critical": true}); status != 404 {
		t.Errorf("a group that does not exist: %d", status)
	}

	// The mark is removed by false, and a line says so.
	var removed criticalMarkOut
	if status := op.fetch("PUT", "/api/v1/clusters/a/topics/orders/critical", map[string]any{"critical": false}, &removed); status != 200 || removed.Critical || removed.Author != "" || removed.Name != "orders" {
		t.Errorf("remove: %d %+v", status, removed)
	}
	if status := reader.fetch("GET", "/api/v1/clusters/a/topics?critical=true", nil, &topics); status != 200 || len(topics.Items) != 0 {
		t.Errorf("after the removal: %d %+v", status, topics.Items)
	}
	if journal, _ := r.st.AuditsOf(context.Background(), "a/orders", 10, 0); len(journal) != 2 {
		t.Errorf("journal after the removal: %d", len(journal))
	}
}

// The mark of an object that is gone stays, told as an orphan, until an operator removes it.
func TestTheMarkOfAGoneObjectIsAnOrphan(t *testing.T) {
	r, op, reader, _ := catalogRig(t)
	if _, err := r.st.SetCritical(context.Background(), "a", "topic", "ghost", "olga", true); err != nil {
		t.Fatal(err)
	}
	var list struct {
		Items []criticalMarkOut `json:"items"`
	}
	if status := reader.fetch("GET", "/api/v1/clusters/a/critical?orphan=true", nil, &list); status != 200 || len(list.Items) != 1 || list.Items[0].Name != "ghost" || !list.Items[0].Orphan {
		t.Errorf("orphans: %d %+v", status, list.Items)
	}
	if status, _ := op.do("PUT", "/api/v1/clusters/a/topics/ghost/critical", map[string]any{"critical": false}); status != 200 {
		t.Errorf("clear: %d", status)
	}
	if status := reader.fetch("GET", "/api/v1/clusters/a/critical?orphan=true", nil, &list); status != 200 || len(list.Items) != 0 {
		t.Errorf("after: %d %+v", status, list.Items)
	}
}
