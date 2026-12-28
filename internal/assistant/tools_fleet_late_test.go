package assistant

import (
	"strings"
	"testing"
)

// group_late is raised without an age too: the words do not state one.
func TestGroupLateDoesNotStateAnUnmeasuredAge(t *testing.T) {
	if !strings.Contains(meanings["group_late"], "lag over speed") {
		t.Errorf("group_late: %s", meanings["group_late"])
	}
}
