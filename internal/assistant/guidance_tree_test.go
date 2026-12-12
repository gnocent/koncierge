package assistant

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The names of open_screen and the table of the tree (web/src/lib/tree/*.json) say the same thing: each name of
// screens is in the mcp list of one line and one only; each name of a list is a screen; a line with no name says why.
func TestScreensFollowTheTree(t *testing.T) {
	files, err := filepath.Glob("../../web/src/lib/tree/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no table of the tree: %v", err)
	}
	owner := map[string][]string{}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var lines []struct {
			ID      string   `json:"id"`
			MCP     []string `json:"mcp"`
			SansMCP string   `json:"sans_mcp"`
		}
		if err := json.Unmarshal(raw, &lines); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		for _, l := range lines {
			if len(l.MCP) == 0 && l.SansMCP == "" {
				t.Errorf("%s: the line %s has no mcp name and no sans_mcp", filepath.Base(f), l.ID)
			}
			for _, n := range l.MCP {
				if _, ok := screens[n]; !ok {
					t.Errorf("%s: the line %s names %q, which is not a screen of open_screen", filepath.Base(f), l.ID, n)
				}
				owner[n] = append(owner[n], l.ID)
			}
		}
	}
	for _, n := range screenNames() {
		if len(owner[n]) != 1 {
			t.Errorf("the screen %s is in the lists of %v, want one line", n, owner[n])
		}
	}
}
