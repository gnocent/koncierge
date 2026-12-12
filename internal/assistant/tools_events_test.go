package assistant

import (
	"strings"
	"testing"
)

// The assistant is told every kind of event it may ask the journal for, the gap of the log of
// metadata among them.
func TestTheEventsToolKnowsTheGapOfTheMetaLog(t *testing.T) {
	for _, tool := range New(nil).Tools() {
		if tool.Name != "events" {
			continue
		}
		types, _ := tool.Params["properties"].(map[string]any)["types"].(map[string]any)
		if d, _ := types["description"].(string); !strings.Contains(d, "metadata_log_gap") {
			t.Errorf("types of events: %q", d)
		}
		return
	}
	t.Fatal("no events tool")
}
