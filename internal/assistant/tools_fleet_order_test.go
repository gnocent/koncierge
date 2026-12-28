package assistant

import (
	"strings"
	"testing"
)

// next_actions says the order the route gives: the severe problems of every environment first.
func TestNextActionsSaysTheRedOnesFirst(t *testing.T) {
	for _, tool := range fleetTools() {
		if tool.Name != "next_actions" {
			continue
		}
		severe, env := strings.Index(tool.Description, "severe"), strings.Index(tool.Description, "environment")
		if severe < 0 || env < severe {
			t.Errorf("order: %s", tool.Description)
		}
	}
}
