package clusters

import (
	"os"
	"path/filepath"
	"testing"
)

// A first capture that cannot be read is not an empty history: the field is left out of the list, so that the
// interface greys nothing instead of reading "no history" and greying every comparison.
func TestListLeavesOutHistoryFromWhenItCannotBeRead(t *testing.T) {
	r := newRig(t)
	r.run(9)
	var list struct {
		Items []map[string]any `json:"items"`
	}
	if r.get("/api/v1/clusters", &list); len(list.Items) != 1 || list.Items[0]["history_from"] == nil {
		t.Fatalf("with captures: %+v", list.Items)
	}
	// The week files are closed, then replaced by what is not a database: reading them again fails.
	hist := r.c.History()
	hist.Close()
	weeks, _ := filepath.Glob(filepath.Join(hist.Dir(), "20*.db"))
	if len(weeks) == 0 {
		t.Fatalf("no week file in %s", hist.Dir())
	}
	for _, f := range weeks {
		if err := os.WriteFile(f, []byte("not a database, not even the header of one"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var broken struct {
		Items []map[string]any `json:"items"`
	}
	if status := r.get("/api/v1/clusters", &broken); status != 200 || len(broken.Items) != 1 {
		t.Fatalf("with an unreadable history: %d %+v", status, broken.Items)
	}
	if v, there := broken.Items[0]["history_from"]; there {
		t.Errorf("history_from %v, want it left out when the first capture cannot be read", v)
	}
}
