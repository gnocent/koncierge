package assistant

import (
	"encoding/json"
	"strings"
	"testing"
)

// The assistant and the MCP read Kafka Connect and never change it: no tool takes the
// kind of an action, and none offers the pause, the resume or the restart of a connector
// or of a task. (The plans of the assistant for Connect are for later.)
func TestNoToolOffersAConnectAction(t *testing.T) {
	for _, tool := range New(nil).Tools() {
		params, err := json.Marshal(tool.Params)
		if err != nil {
			t.Fatal(err)
		}
		whole := tool.Name + " " + tool.Description + " " + string(params)
		for _, kind := range []string{"connector.pause", "connector.resume", "connector.restart", "task.restart", "connector.stop", "connector.offsets", "connector.bulk"} {
			if strings.Contains(whole, kind) {
				t.Errorf("the tool %s offers %s", tool.Name, kind)
			}
		}
		params = withoutEventKind(t, tool.Name, params)
		if strings.Contains(string(params), `"kind"`) || strings.Contains(string(params), `"connector"`) && strings.HasPrefix(tool.Name, "plan_") {
			t.Errorf("the tool %s takes a kind of action or a connector: %s", tool.Name, params)
		}
	}
}
