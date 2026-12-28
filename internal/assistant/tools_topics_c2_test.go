package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

const topics30YAML = "clusters:\n  - id: demo\n    name: Demo\n    sim: topics30\n"

// list_topics of the lot C2: the nature (the technical topics left out and counted), the retention in force, the mean
// size and the new sorts; open_screen opens the same list.
func TestListTopicsSaysTheRetentionAndTheNature(t *testing.T) {
	b := newBench(t, topics30YAML)
	b.collect(60)

	def := b.run("list_topics", `{"limit":50}`)
	hidden, _ := def["hidden"].(map[string]any)
	if hidden["streams"] != float64(2) || hidden["connect"] != float64(4) || hidden["other"] != float64(1) {
		t.Errorf("hidden: %v", def["hidden"])
	}
	// The topics of the cluster are all of them, the technical ones too, whatever nature is listed, with their split by nature.
	nat, _ := def["topics_by_nature"].(map[string]any)
	sum := 0.0
	for _, n := range nat {
		sum += n.(float64)
	}
	if def["topics_in_cluster"] != sum || sum <= def["matched"].(float64) || nat["streams"] != float64(2) || nat["user"] == nil {
		t.Errorf("topics_in_cluster %v, by nature %v, matched %v", def["topics_in_cluster"], def["topics_by_nature"], def["matched"])
	}
	if only := b.run("list_topics", `{"nature":"streams"}`); only["topics_in_cluster"] != sum {
		t.Errorf("topics_in_cluster with nature streams: %v, want %v", only["topics_in_cluster"], sum)
	}
	if one := b.run("list_topics", `{"q":"paiements"}`); one["topics_in_cluster"] != nil {
		t.Errorf("a search has no count of the cluster: %v", one["topics_in_cluster"])
	}
	by := map[string]map[string]any{}
	for _, it := range def["topics"].([]any) {
		m := it.(map[string]any)
		by[m["name"].(string)] = m
	}
	if _, ok := by["_schemas"]; ok {
		t.Error("_schemas is listed by default")
	}
	pay := by["paiements.transactions"]
	if pay == nil || pay["retention_by"] != "size" || pay["nature"] != "user" || pay["retention_fill"] == nil || pay["retention_kept_ms"] == nil {
		t.Errorf("paiements.transactions: %v", pay)
	}

	all := b.run("list_topics", `{"nature":"all","limit":50,"sort":"name"}`)
	if all["hidden"] != nil || all["matched"].(float64) <= def["matched"].(float64) {
		t.Errorf("nature all: matched %v (default %v), hidden %v", all["matched"], def["matched"], all["hidden"])
	}
	if only := b.run("list_topics", `{"nature":"streams"}`); only["matched"] != float64(2) {
		t.Errorf("nature streams: %v", only["matched"])
	}
	// The topics that keep the least come first; those that are fullest come first.
	kept := b.run("list_topics", `{"sort":"kept","limit":3}`)
	if kept["sort"] != "kept" || len(kept["topics"].([]any)) == 0 {
		t.Errorf("sort kept: %v", kept)
	}
	if full := b.run("list_topics", `{"sort":"fill","limit":1}`); full["topics"].([]any)[0].(map[string]any)["retention_fill"] == nil {
		t.Errorf("sort fill: %v", full["topics"])
	}
	big := b.run("list_topics", `{"min_mean_size":900000}`)
	if n := names(big["topics"], "name"); len(n) != 1 || n[0] != "documents.scannes" || big["topics"].([]any)[0].(map[string]any)["near_max"] != true {
		t.Errorf("min_mean_size: %v", big["topics"])
	}
	if _, err := b.cat.Run(context.Background(), b.env(operator), "list_topics", json.RawMessage(`{"nature":"weird"}`)); err == nil || !strings.Contains(err.Error(), "nature must be one of") {
		t.Errorf("nature weird: %v", err)
	}

	// The screen opens the same list, with the same parameters.
	s := b.run("open_screen", `{"screen":"topics","nature":"streams","min_mean_size":100}`)
	if l, _ := s["link"].(string); !strings.Contains(l, "tab=topics") || !strings.Contains(l, "min_mean_size=100") || !strings.Contains(l, "nature=streams") {
		t.Errorf("open_screen: %v", s)
	}
	if s["total"] != float64(1) { // the compacted changelog has no mean size, so the filter leaves it out
		t.Errorf("open_screen total: %v", s)
	}
}

// topic_detail gives the retention in force and, on request, the whole configuration with its readable values.
func TestTopicDetailGivesTheRetentionAndTheSettings(t *testing.T) {
	b := newBench(t, topics30YAML)
	b.collect(60)
	d := b.run("topic_detail", `{"topic":"paiements.transactions","config":true}`)
	ret, _ := d["retention"].(map[string]any)
	if ret["decides_now"] != "size" || ret["fill_max"] == nil || ret["kept_ms"] == nil || ret["proposal"] == nil || len(ret["fullest_partitions"].([]any)) != 5 {
		t.Errorf("retention: %v", ret)
	}
	if d["messages_kept_approx"] == nil || d["cleanup_policy"] != "delete" {
		t.Errorf("messages_kept_approx %v, policy %v", d["messages_kept_approx"], d["cleanup_policy"])
	}
	if d["configuration_set_on_topic"].(float64) < 3 {
		t.Errorf("entries set on the topic: %v", d["configuration_set_on_topic"])
	}
	var found bool
	for _, it := range d["configuration"].([]any) {
		m := it.(map[string]any)
		if m["key"] != "retention.bytes" {
			continue
		}
		found = true
		rd, _ := m["readable"].(map[string]any)
		if m["value"] != "53687091200" || rd["kind"] != "bytes" || rd["value"] != float64(53687091200) {
			t.Errorf("retention.bytes: %v", m)
		}
		if e, _ := m["effect"].(map[string]any); e["code"] != "size_first" {
			t.Errorf("retention.bytes effect: %v", m["effect"])
		}
	}
	if !found {
		t.Error("retention.bytes is not among the configuration")
	}
	// Without config: no settings. At a date: said, not read.
	if p := b.run("topic_detail", `{"topic":"paiements.transactions"}`); p["configuration"] != nil {
		t.Errorf("configuration without config: %v", p["configuration"])
	}
}

// A topic that a Connect cluster declares as internal says which one; another topic says nothing of the kind.
func TestTopicDetailNamesTheConnectThatDeclaresIt(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: topics30\n    connect:\n      - {name: main, sim: true, internal_topics: {config: paiements.transactions, offsets: pay-off, status: pay-st}}\n")
	b.collect(60)
	if d := b.run("topic_detail", `{"topic":"paiements.transactions"}`); d["declared_by"] != "main" {
		t.Errorf("declared topic: declared_by %v", d["declared_by"])
	}
	if d := b.run("topic_detail", `{"topic":"audit-log"}`); d["declared_by"] != nil {
		t.Errorf("other topic: declared_by %v", d["declared_by"])
	}
}

// A topic that Koncierge cannot describe says so (undescribable or nonexistent), and invents no partition.
func TestTopicDetailSaysAnUndescribableTopic(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: topics32\n")
	b.collect(60)
	d := b.run("topic_detail", `{"topic":"compta.restreint"}`)
	if d["undescribable"] != true || d["partitions"] != nil {
		t.Errorf("undescribable: %v", d)
	}
	if note, _ := d["note"].(string); !strings.Contains(note, "undescribable or nonexistent") {
		t.Errorf("note: %v", d["note"])
	}
	if d := b.run("topic_detail", `{"topic":"archive-2023"}`); d["undescribable"] != nil || d["partitions"] == nil {
		t.Errorf("another: %v", d["undescribable"])
	}
}
