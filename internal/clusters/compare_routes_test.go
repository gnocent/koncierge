package clusters

import (
	"net/http"
	"strings"
	"testing"

	"koncierge/internal/store"
)

// compareRoutes are the six routes of the comparison, each with what it takes (the readings by id are asked as the second reading).
func compareRoutes(topic string) []struct{ method, path string } {
	base := "/api/v1/clusters/demo/topics/" + topic + "/messages/"
	return []struct{ method, path string }{
		{"GET", base + "analysis"}, {"POST", base + "keys"}, {"GET", base + "readings"}, {"POST", base + "readings"},
		{"PUT", base + "readings/1"}, {"DELETE", base + "readings/1"},
	}
}

func auditActions(m *maskRig, topic string) map[string]int {
	all, _ := m.server.Store().AuditsOf(m.t.Context(), "demo/"+topic, 50, 0)
	n := map[string]int{}
	for _, e := range all {
		n[e.Action]++
	}
	return n
}

// While the masking rules are not in force (the repair mode) none of the six routes answers, for anybody: 503, nothing journaled, nothing
// kept. Back in force, each one answers.
func TestCompareRoutesAreClosedInRepairMode(t *testing.T) {
	m := newMaskRig(t)
	m.produce("hot-events", "k", []byte(`{"id":1}`))
	m.server.SetMaskingClosed(true)
	for _, p := range []*person{m.alice, m.carol} {
		for _, r := range compareRoutes("hot-events") {
			status, body := p.do(r.method, r.path, map[string]any{"name": "x", "spec": map[string]any{"mode": "last"}})
			if status != http.StatusServiceUnavailable || !strings.Contains(body, "masking_unavailable") {
				t.Errorf("%s %s in repair mode: %d %s", r.method, r.path, status, body)
			}
		}
	}
	if n := auditActions(m, "hot-events"); len(n) != 0 {
		t.Errorf("entries written in repair mode: %v", n)
	}
	if items, err := m.server.Store().MessageReadings(m.t.Context(), "demo", "hot-events"); err != nil || len(items) != 0 {
		t.Errorf("readings kept in repair mode: %v %v", items, err)
	}
	m.server.SetMaskingClosed(false)
	for _, r := range compareRoutes("hot-events")[:4] {
		if status, body := m.alice.do(r.method, r.path, map[string]any{"name": "x", "spec": map[string]any{"mode": "last"}}); status >= 500 || status == http.StatusForbidden {
			t.Errorf("%s %s once the masking is in force: %d %s", r.method, r.path, status, body)
		}
	}
}

// A reader of the cluster, who has no right on its messages, is refused by each of the six: 403, and nothing journaled.
func TestCompareRoutesRefuseWhoCannotReadTheMessages(t *testing.T) {
	m := newMaskRig(t)
	for _, r := range compareRoutes("hot-events") {
		status, body := m.rita.do(r.method, r.path, map[string]any{"name": "x", "spec": map[string]any{"mode": "last"}})
		if status != http.StatusForbidden {
			t.Errorf("%s %s as a reader: %d %s", r.method, r.path, status, body)
		}
	}
	if n := auditActions(m, "hot-events"); len(n) != 0 {
		t.Errorf("entries written for a refused caller: %v", n)
	}
}

// Keeping, changing and deleting a reading each write one entry, a gesture (no message is read) of the family of the messages, which holds
// no text of the filters.
func TestCompareRoutesAuditTheSavedReadingsWithoutFilter(t *testing.T) {
	m := newMaskRig(t)
	status, ro, body := m.keep(m.alice, "hot-events", "mine", false, `{"mode":"last","filters":{"value":"needle-in-filter"}}`)
	if status != http.StatusCreated {
		t.Fatalf("keep: %d %s", status, body)
	}
	if status, body := m.change(m.alice, "hot-events", ro.ID, "renamed", false, `{"mode":"last","filters":{"value":"needle-in-filter"}}`); status != 200 {
		t.Fatalf("change: %d %s", status, body)
	}
	if status, body := m.remove(m.alice, readingsPath("hot-events", ro.ID)); status != http.StatusNoContent {
		t.Fatalf("delete: %d %s", status, body)
	}
	all, _ := m.server.Store().AuditsOf(m.t.Context(), "demo/hot-events", 50, 0)
	seen := map[string]int{}
	for _, e := range all {
		if !strings.HasPrefix(e.Action, "messages.saved.") {
			continue
		}
		seen[e.Action]++
		if strings.Contains(string(e.Details), "needle-in-filter") {
			t.Errorf("%s holds the text of a filter: %s", e.Action, e.Details)
		}
		if nature, family := store.ClassifyAudit(e.Action, e.Details); nature != store.NatureGesture || family != store.FamilyMessages {
			t.Errorf("%s is %s of %s", e.Action, nature, family)
		}
	}
	for _, a := range []string{"messages.saved.add", "messages.saved.update", "messages.saved.delete"} {
		if seen[a] != 1 {
			t.Errorf("%d entries %s, want 1 (%v)", seen[a], a, seen)
		}
	}
}
