package history

import (
	"encoding/json"
	"strings"
	"testing"
)

// What the export and the assistant see of an event of Connect: no whole trace, no value of a configuration.
func TestPublicKeepsOnlyTheNamesOfTheKeysChanged(t *testing.T) {
	raw := json.RawMessage(`{"connector":"a","changed":[{"key":"tasks.max","before":"1","after":"4"},{"key":"password","masked":true}],"trace":"start","trace_full":"the whole stack"}`)
	got := string(Public("connector.config_changed", raw))
	for _, leak := range []string{"before", `"4"`, "whole stack", "trace_full"} {
		if strings.Contains(got, leak) {
			t.Errorf("%q leaks in %s", leak, got)
		}
	}
	for _, kept := range []string{`"tasks.max"`, `"password"`, `"masked":true`, `"trace":"start"`} {
		if !strings.Contains(got, kept) {
			t.Errorf("%q is lost from %s", kept, got)
		}
	}
	other := json.RawMessage(`{"changed":[{"key":"x","from":"1","to":"2"}]}`)
	if string(Public("topic_config_changed", other)) != string(other) {
		t.Error("the details of another event were changed")
	}
	if got := Public("connector.failed", json.RawMessage(`{"trace_full":"x","state":"FAILED"}`)); strings.Contains(string(got), "trace_full") {
		t.Errorf("a failure keeps its whole trace: %s", got)
	}
}
