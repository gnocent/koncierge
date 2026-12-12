package clusters

import "testing"

// A rename that does not say `shared` keeps the scope: the reading stays shared for the team.
func TestReadingsRenameWithoutSharedKeepsTheScope(t *testing.T) {
	m := keysRouteRig(t)
	status, made, body := m.keep(m.alice, "hot-events", "team view", true, `{"mode":"date","window":{"from_span":"-PT15M"}}`)
	if status != 201 && status != 200 {
		t.Fatalf("%d %s", status, body)
	}
	status, out := m.alice.do("PUT", readingsPath("hot-events", made.ID), map[string]any{"name": "renamed"})
	if status != 200 {
		t.Fatalf("%d %s", status, out)
	}
	list, body := m.readings(m.carol, "hot-events")
	found := false
	for _, r := range list {
		found = found || r.Name == "renamed"
	}
	if !found {
		t.Errorf("the renamed reading left the team: %s", body)
	}
}
