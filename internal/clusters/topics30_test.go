package clusters

import (
	"net/url"
	"testing"

	"koncierge/internal/sim"
)

// The preset topics30 gives each topic the verdict of retention it is made for, after the fifteen minutes that the e2e
// cluster replays; its technical topics are hidden by default and counted; its long names are as long as they say.
func TestTheTopics30PresetShowsEachVerdict(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: topics30\n")
	r.run(4 * 15)
	if n := len(sim.Topics30LongTopic); n != 180 {
		t.Errorf("the long topic has %d characters, want 180", n)
	}
	type row struct {
		Name   string `json:"name"`
		By     string `json:"retention_by"`
		Nature string `json:"nature"`
	}
	var page struct {
		Hidden map[string]int `json:"hidden"`
		Items  []row          `json:"items"`
	}
	if status := r.get("/api/v1/clusters/demo/topics?limit=10000", &page); status != 200 {
		t.Fatal(status)
	}
	got := map[string]row{}
	for _, it := range page.Items {
		got[it.Name] = it
	}
	for name, want := range sim.Topics30Verdict {
		if got[name].By != want {
			t.Errorf("%s: verdict %q, want %q", name, got[name].By, want)
		}
	}
	if _, ok := got["vide.sans-message"]; !ok {
		t.Error("the empty topic is not listed")
	}
	if _, ok := got[sim.Topics30LongTopic]; !ok {
		t.Error("the long topic is not listed")
	}
	if page.Hidden[NatureStreams] != 2 || page.Hidden[NatureConnect] != 4 || page.Hidden[NatureOther] != 1 || page.Hidden[NatureKafka] != 2 {
		t.Errorf("hidden: %v", page.Hidden)
	}
	// The 96 partitions decide by size for most of them.
	var d struct {
		Retention *EffectiveRetention `json:"retention"`
	}
	if status := r.get("/api/v1/clusters/demo/topics/clics.web.bruts", &d); status != 200 || d.Retention == nil || len(d.Retention.Partitions) != 96 || d.Retention.Counts[RetSize] < 48 {
		t.Errorf("clics.web.bruts: %d %+v", status, d.Retention)
	}
	var near struct {
		Items []struct {
			Name    string `json:"name"`
			NearMax bool   `json:"near_max"`
		} `json:"items"`
	}
	r.get("/api/v1/clusters/demo/topics?limit=10000&min_mean_size="+url.QueryEscape("900000"), &near)
	if len(near.Items) != 1 || near.Items[0].Name != "documents.scannes" || !near.Items[0].NearMax {
		t.Errorf("min_mean_size: %+v", near.Items)
	}
}
