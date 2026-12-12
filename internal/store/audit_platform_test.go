package store

import (
	"context"
	"testing"
)

// The filter by platform access is one more condition on the scope of the reader: the lines of the door of the access
// (platform.*, its name as the target) and the entries written for a person it spoke for; another access, and a
// target that only looks like the name, are not in it; and it never widens a scope, but for Door
// (the lines of the door of that access, for the super administrators).
func TestAuditByPlatformAccessNarrowsTheScope(t *testing.T) {
	ctx := context.Background()
	st, _ := open(t)
	st.Audit(ctx, "admin", "platform.create", "agent", map[string]any{"id": 1, "groups": 2})
	st.Audit(ctx, "platform", "platform.refused_address", "agent", map[string]string{"address": "10.9.9.9"})
	st.Audit(ctx, "bob", "assistant.tool", "banc/list_topics", map[string]any{"platform": "agent"})
	st.Audit(ctx, "bob", "assistant.tool", "list_clusters", map[string]any{"platform": "agent"})
	st.Audit(ctx, "platform", "platform.refused_address", "other", map[string]string{"address": "10.9.9.9"})
	st.Audit(ctx, "bob", "assistant.tool", "banc/list_topics", map[string]any{"platform": "other"})
	// Not of the access: a cluster action whose target is its name, an entry without details, a text that is not an object.
	st.Audit(ctx, "admin", "topic.create", "agent", nil)
	st.Audit(ctx, "admin", "topic.create", "banc/agent", map[string]any{"platform": "agent-2"})

	n := func(sc AuditScope) int {
		t.Helper()
		got, err := st.AuditsIn(ctx, sc, 100, 0)
		if err != nil {
			t.Fatal(err)
		}
		return len(got)
	}
	if got := n(AuditScope{Platform: "agent"}); got != 4 {
		t.Errorf("the entries of agent: %d, want 4", got)
	}
	if got := n(AuditScope{Platform: "other"}); got != 2 {
		t.Errorf("the entries of other: %d, want 2", got)
	}
	if got := n(AuditScope{Platform: "nobody"}); got != 0 {
		t.Errorf("the entries of an access that does not exist: %d", got)
	}
	// The scope of the reader still holds: who reads the clusters of banc only gets what is there (a line of the door has
	// no cluster), who reads none gets nothing.
	if got := n(AuditScope{Platform: "agent", Only: []string{"banc/"}}); got != 1 {
		t.Errorf("agent, a reader of banc: %d, want 1", got)
	}
	if got := n(AuditScope{Platform: "agent", Only: []string{}}); got != 0 {
		t.Errorf("agent, a reader of nothing: %d, want 0", got)
	}
	if got := n(AuditScope{Platform: "agent", Except: []string{"banc/"}}); got != 3 {
		t.Errorf("agent, except banc: %d, want 3", got)
	}
	// Door: the lines of the door of that access are read whatever the scope says, and the entries for a person stay in it.
	if got := n(AuditScope{Platform: "agent", Door: true, Only: []string{}}); got != 2 {
		t.Errorf("agent, the door, a reader of nothing: %d, want 2", got)
	}
	if got := n(AuditScope{Platform: "agent", Door: true, Only: []string{"banc/"}}); got != 3 {
		t.Errorf("agent, the door, a reader of banc: %d, want 3", got)
	}
	if got := n(AuditScope{Platform: "agent", Door: true, Except: []string{"banc/"}}); got != 3 {
		t.Errorf("agent, the door, except banc: %d, want 3", got)
	}
	if got := n(AuditScope{Platform: "agent", Door: true, Prefix: "banc/", Only: []string{}}); got != 0 {
		t.Errorf("agent, the door, for a cluster: %d, want 0", got)
	}
	if got := n(AuditScope{Door: true}); got != n(AuditScope{}) {
		t.Errorf("the door without an access widens the scope: %d", got)
	}
}
