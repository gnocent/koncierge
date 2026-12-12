package diag

import (
	"encoding/json"
	"strings"
	"testing"
)

// The problem names both ids and the date, is severe, and owns no topic nor group.
func TestClusterChangedIssue(t *testing.T) {
	is := ClusterChangedIssue("abc", "xyz", 1_700_000_000_000)
	if is.ID != KindClusterChanged || is.Kind != "cluster_changed" || is.Severity != Severe || is.Since != 1_700_000_000_000 {
		t.Fatalf("issue: %+v", is)
	}
	if is.ClusterChange == nil || is.ClusterChange.Expected != "abc" || is.ClusterChange.Received != "xyz" {
		t.Fatalf("ids: %+v", is.ClusterChange)
	}
	if ItemsOf(is.Kind) != "" || len(is.Items) != 0 {
		t.Errorf("items of the kind: %q", ItemsOf(is.Kind))
	}
	b, _ := json.Marshal(is)
	if !strings.Contains(string(b), `"cluster_change":{"expected":"abc","received":"xyz"}`) {
		t.Errorf("json: %s", b)
	}
	// Any other problem says nothing of it.
	other, _ := json.Marshal(Issue{ID: "x", Kind: KindCollectionFailed})
	if strings.Contains(string(other), "cluster_change") {
		t.Errorf("json: %s", other)
	}
}
