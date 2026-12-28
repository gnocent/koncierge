package assistant

import "testing"

// A filter on an object narrows the list, so nothing counted under it is said of the whole cluster.
func TestFiltersOnAnObjectSayNoClusterTotal(t *testing.T) {
	b := newBench(t, topologieYAML)
	b.collect(12)
	for _, args := range []string{`{"broker":1}`, `{"group":"nobody"}`} {
		if m := b.run("list_topics", args); m["topics_in_cluster"] != nil || m["topics_by_nature"] != nil {
			t.Errorf("list_topics %s: %v, %v", args, m["topics_in_cluster"], m["topics_by_nature"])
		}
	}
	for _, args := range []string{`{"topic_family":"nothing"}`, `{"broker":"1"}`, `{"host":"10.20.2.99"}`, `{"net":"10.20.2.0/24"}`, `{"state":"Empty"}`} {
		if m := b.run("list_groups", args); m["groups_in_cluster"] != nil {
			t.Errorf("list_groups %s: %v", args, m["groups_in_cluster"])
		}
	}
	if m := b.run("list_groups", `{}`); m["groups_in_cluster"] == nil {
		t.Error("list_groups without a filter says no total")
	}
	if m := b.run("consumer_topology", `{"topic_family":"nothing"}`); m["machines_total"] != 0.0 {
		t.Errorf("consumer_topology of a family that is not read: %v", m["machines_total"])
	}
}
