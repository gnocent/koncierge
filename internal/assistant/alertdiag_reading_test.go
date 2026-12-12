package assistant

import "testing"

func i32(n int32) *int32 { return &n }

// The problem reading_incomplete is about the reading of the cluster, as cluster_changed is: it names no topic and no
// group, so it is never listed against one when an object is diagnosed.
func TestReadingIncompleteNamesNoObject(t *testing.T) {
	it := issue{ID: "reading_incomplete", Kind: "reading_incomplete"}
	it.Focus.Topics = []string{"orders"}
	items := []issue{it}
	for _, group := range []bool{false, true} {
		if got := naming(items, "orders", group); len(got) != 0 {
			t.Errorf("group=%v: %+v", group, got)
		}
	}
}
