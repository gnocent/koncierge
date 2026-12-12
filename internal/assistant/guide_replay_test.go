package assistant

import (
	"strings"
	"testing"
)

// The sheet of the topics says that a replay can write to another cluster, not that its target is
// always one of the same cluster.
func TestGuideSaysAReplayCanTargetAnotherCluster(t *testing.T) {
	var text string
	for _, s := range sheets {
		if s.Name == "topics" {
			text = s.Text
		}
	}
	if text == "" {
		t.Fatal("no sheet topics")
	}
	for _, want := range []string{"another configured cluster", "target_cluster", "operator of both"} {
		if !strings.Contains(text, want) {
			t.Errorf("the sheet does not say %q", want)
		}
	}
	if strings.Contains(text, "on a topic of the same cluster that exists") {
		t.Error("the sheet still says that the target is always of the same cluster")
	}
}
