package clusters

import (
	"slices"
	"testing"
)

// A lag that was not read, and a last write that is not known, are not 0: the sort puts them after what is
// known, in both directions, so that neither the oldest nor the biggest of the list is a guess (T5.11, T6.21).
func TestWhatIsUnknownSortsLastInBothDirections(t *testing.T) {
	r := rigWith(t, kafka4Cluster)
	r.run(6)
	names := func(path string) []string {
		t.Helper()
		var page struct {
			Items []struct {
				Name string `json:"name"`
			} `json:"items"`
		}
		if status := r.get(path, &page); status != 200 {
			t.Fatalf("%s: %d", path, status)
		}
		out := make([]string, 0, len(page.Items))
		for _, it := range page.Items {
			out = append(out, it.Name)
		}
		return out
	}

	// The share groups: the one whose lag the broker did not give is last, ascending or not.
	asc := names("/api/v1/clusters/demo/groups?type=share&sort=lag")
	desc := names("/api/v1/clusters/demo/groups?type=share&sort=lag&desc=true")
	if want := []string{"paiements-relances-batch", "notifications-mail-dispatch", "securite-alertes-triage"}; !slices.Equal(asc, want) {
		t.Errorf("share groups by lag: %v, want %v", asc, want)
	}
	if want := []string{"notifications-mail-dispatch", "paiements-relances-batch", "securite-alertes-triage"}; !slices.Equal(desc, want) {
		t.Errorf("share groups by lag, descending: %v, want %v", desc, want)
	}

	// The topics: those without a date of last write (not written, or not known) come after the others.
	var page struct {
		Items []topicOut `json:"items"`
	}
	for _, dir := range []string{"", "&desc=true"} {
		if status := r.get("/api/v1/clusters/demo/topics?internal=true&limit=1000&sort=last_write"+dir, &page); status != 200 {
			t.Fatalf("topics%s: %d", dir, status)
		}
		unknown := false
		for _, it := range page.Items {
			if it.LastWrite == nil {
				unknown = true
			} else if unknown {
				t.Errorf("sort=last_write%s: %s, dated, comes after a topic without a date", dir, it.Name)
			}
		}
	}
}
