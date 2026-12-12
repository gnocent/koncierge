package clusters

import "testing"

// Each row of the list of the topics carries the family that the rules of the cluster give it: the one the filter `family` keeps it by.
func TestTheTopicsListGivesTheFamilyOfEachTopic(t *testing.T) {
	r := newRig(t)
	r.run(2)
	var page struct {
		Items []topicOut `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/topics?internal=true", &page); status != 200 || len(page.Items) == 0 {
		t.Fatalf("topics: %d, %d rows", status, len(page.Items))
	}
	for _, it := range page.Items {
		if it.Family == "" {
			t.Fatalf("%s: no family", it.Name)
		}
	}
	want := page.Items[0]
	var kept struct {
		Items []topicOut `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/topics?internal=true&family="+want.Family, &kept); status != 200 {
		t.Fatalf("family: %d", status)
	}
	found := false
	for _, it := range kept.Items {
		if it.Family != want.Family {
			t.Errorf("%s: family %q under the filter %q", it.Name, it.Family, want.Family)
		}
		found = found || it.Name == want.Name
	}
	if !found {
		t.Errorf("%s missing from its own family %q", want.Name, want.Family)
	}
}
