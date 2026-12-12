package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/auth"
)

// The tools ask the API as the person: a cluster where it has no role is not
// listed, and answers as one that does not exist; where it is a reader, the
// plans are refused.
func TestToolsKeepTheRolesOfThePerson(t *testing.T) {
	b := newBench(t, "clusters:\n  - {id: a, sim: small, actions: {enabled: true}}\n  - {id: b, sim: small, actions: {enabled: true}}\n  - {id: c, sim: small, actions: {enabled: true}}\n")
	b.collect(4)
	alice := auth.User{Name: "alice", Clusters: map[string]auth.Role{"a": auth.RoleOperator, "b": auth.RoleReader, "c": auth.RoleNone}}
	ctx := context.Background()

	out, err := b.cat.Run(ctx, b.env(alice), "list_clusters", nil)
	if err != nil {
		t.Fatal(err)
	}
	var list struct {
		Clusters []struct{ ID string } `json:"clusters"`
	}
	if err := json.Unmarshal(out, &list); err != nil || len(list.Clusters) != 2 || list.Clusters[0].ID != "a" || list.Clusters[1].ID != "b" {
		t.Errorf("list_clusters: %s %v", out, err)
	}
	for _, tool := range []string{"cluster_status", "list_topics", "list_brokers"} {
		if out, err := b.cat.Run(ctx, b.env(alice), tool, json.RawMessage(`{"cluster":"c"}`)); err == nil || !strings.Contains(err.Error(), "unknown cluster") {
			t.Errorf("%s on c: %s %v", tool, out, err)
		}
		if out, err := b.cat.Run(ctx, b.env(alice), tool, json.RawMessage(`{"cluster":"zzz"}`)); err == nil || !strings.Contains(err.Error(), "unknown cluster") {
			t.Errorf("%s on zzz: %s %v", tool, out, err)
		}
	}
	if _, err := b.cat.Run(ctx, b.env(alice), "cluster_status", json.RawMessage(`{"cluster":"b"}`)); err != nil {
		t.Errorf("cluster_status on b: %v", err)
	}
	// The person with no role anywhere sees an empty fleet.
	nobody := auth.User{Name: "dave"}
	if out, err := b.cat.Run(ctx, b.env(nobody), "list_clusters", nil); err != nil || strings.Contains(string(out), `"id"`) {
		t.Errorf("list_clusters of nobody: %s %v", out, err)
	}
}
