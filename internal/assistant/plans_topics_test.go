package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"koncierge/internal/config"
)

// plan_topic_config prepares a topic.config through the preview of the API: the changes with what each key becomes, the
// warning of a shorter retention, a link to the page of the topic; nothing is written.
func TestPlanTopicConfig(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n    actions: {enabled: true}\n  - id: closed\n    sim: small\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	b.collect(8)
	ctx := context.Background()

	out := b.run("plan_topic_config", `{"cluster":"atelier","topic":"orders","set":{"retention.ms":3600000,"retention.bytes":"1073741824"}}`)
	link, _ := out["link"].(string)
	if !strings.HasPrefix(link, "/c/atelier/t/orders?plan=") || out["kind"] != "topic.config" {
		t.Fatalf("plan: %v", out)
	}
	changes, _ := out["config_changes"].([]any)
	if len(changes) != 2 {
		t.Fatalf("config_changes: %v", out["config_changes"])
	}
	for _, c := range changes {
		m := c.(map[string]any)
		becomes, _ := m["becomes"].(map[string]any)
		if m["key"] == "retention.ms" && (m["after"] != "3600000" || becomes["value"] != "3600000" || becomes["source"] != "DYNAMIC_TOPIC_CONFIG") {
			t.Errorf("retention.ms: %v", m)
		}
	}
	warned := false
	for _, w := range out["warnings"].([]any) {
		warned = warned || w.(map[string]any)["code"] == "retention_shorter"
	}
	if !warned {
		t.Errorf("a shorter retention is not warned of: %v", out["warnings"])
	}
	// The plan kept is what the page takes.
	var kept prepared
	code, raw, _ := b.srv.Call(ctx, operator, "GET", "/api/v1/assistant/plans/"+planID(t, link), nil)
	if code != 200 || json.Unmarshal(raw, &kept) != nil || kept.Kind != "topic.config" || kept.Body["topic"] != "orders" {
		t.Errorf("kept: %d %s", code, raw)
	}
	// Back to the default: the key goes, with what it becomes.
	un := b.run("plan_topic_config", `{"cluster":"atelier","topic":"payments","unset":["retention.ms"]}`)
	if un["kind"] != "topic.config" {
		t.Errorf("unset: %v", un)
	}
	for name, args := range map[string]string{
		"nothing":       `{"cluster":"atelier","topic":"orders"}`,
		"both":          `{"cluster":"atelier","topic":"orders","set":{"retention.ms":"1"},"unset":["retention.ms"]}`,
		"no topic":      `{"cluster":"atelier","set":{"retention.ms":"1"}}`,
		"a fraction":    `{"cluster":"atelier","topic":"orders","set":{"retention.ms":1.5}}`,
		"an object":     `{"cluster":"atelier","topic":"orders","set":{"retention.ms":{"a":1}}}`,
		"closed":        `{"cluster":"closed","topic":"orders","set":{"retention.ms":"1"}}`,
		"unknown topic": `{"cluster":"atelier","topic":"nope","set":{"retention.ms":"1"}}`,
	} {
		if _, err := b.cat.Run(ctx, b.env(operator), "plan_topic_config", json.RawMessage(args)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if n := len(b.cat.plans.plans); n != 2 {
		t.Errorf("%d plans kept, want the two prepared", n)
	}
}

// plan_topic_purge, plan_topic_partitions and plan_topic_copy prepare the gesture through the preview of the API, with the link of
// the page that opens it set (?plan=); the purge up to a group takes the positions of the group as the collection holds them.
func TestPlanTopicPurgePartitionsAndCopy(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n    actions: {enabled: true}\n  - id: closed\n    sim: small\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	b.collect(8)
	ctx := context.Background()

	keep := b.run("plan_topic_purge", `{"cluster":"atelier","topic":"orders","keep_last":10}`)
	if link, _ := keep["link"].(string); !strings.HasPrefix(link, "/c/atelier/t/orders?plan=") || keep["kind"] != "topic.purge" || keep["destructive"] != true {
		t.Fatalf("purge: %v", keep)
	}
	if p, _ := keep["purge"].(map[string]any); p == nil || p["messages_removed"] == nil {
		t.Errorf("the preview of the purge: %v", keep["purge"])
	}
	grp := b.run("plan_topic_purge", `{"cluster":"atelier","topic":"orders","group":"analytics"}`)
	if p, _ := grp["purge"].(map[string]any); grp["kind"] != "topic.purge" || p["up_to_the_positions_of_group"] != "analytics" {
		t.Errorf("purge up to a group: %v", grp)
	}
	var kept prepared
	_, raw, _ := b.srv.Call(ctx, operator, "GET", "/api/v1/assistant/plans/"+planID(t, grp["link"].(string)), nil)
	if json.Unmarshal(raw, &kept) != nil || kept.Body["to"] != "positions" || kept.Body["group"] != "analytics" || kept.Body["positions"] == nil {
		t.Errorf("kept body: %v", kept.Body)
	}
	add := b.run("plan_topic_partitions", `{"cluster":"atelier","topic":"orders","total":48}`)
	if link, _ := add["link"].(string); !strings.HasPrefix(link, "/c/atelier/t/orders?plan=") || add["kind"] != "topic.partitions" {
		t.Errorf("partitions: %v", add)
	}
	cp := b.run("plan_topic_copy", `{"cluster":"atelier","source":"orders","topic":"orders-fewer","partitions":2}`)
	warned := false
	for _, w := range cp["warnings"].([]any) {
		warned = warned || w.(map[string]any)["code"] == "copy_partitions_differ"
	}
	if cp["kind"] != "topic.copy" || !warned {
		t.Errorf("copy: %v", cp)
	}
	for tool, bad := range map[string][]string{
		"plan_topic_purge":      {`{"cluster":"atelier","topic":"orders"}`, `{"cluster":"atelier","topic":"orders","keep_last":1,"group":"analytics"}`, `{"cluster":"atelier","topic":"orders","date":"yesterday"}`, `{"cluster":"closed","topic":"orders","keep_last":1}`, `{"cluster":"atelier","topic":"orders","group":"nobody"}`},
		"plan_topic_partitions": {`{"cluster":"atelier","topic":"orders"}`, `{"cluster":"atelier","topic":"orders","total":0}`},
		"plan_topic_copy":       {`{"cluster":"atelier","source":"orders"}`, `{"cluster":"atelier","source":"orders","topic":"x","partitions":0}`},
	} {
		for _, args := range bad {
			if _, err := b.cat.Run(ctx, b.env(operator), tool, json.RawMessage(args)); err == nil {
				t.Errorf("%s %s: no error", tool, args)
			}
		}
	}
}

// topics_partitioning gives the verdicts of the view of the API, cut to the rows asked, and a link to the view Découpage; list_topics takes
// the filter split and carries the skew; topic_detail gives the distribution when asked.
func TestTopicsPartitioningAndTheDistribution(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: atelier\n    sim: small\n")
	Register(b.srv, b.cat, config.Assistant{MCP: true})
	b.collect(8)
	view := b.run("topics_partitioning", `{"cluster":"atelier","limit":3}`)
	if view["live"] != true || view["header"] == nil || !strings.Contains(view["link"].(string), "by=split") {
		t.Fatalf("view: %v", view)
	}
	if rows, _ := view["heaviest_partitions"].(map[string]any)["size_bytes"].([]any); len(rows) == 0 || len(rows) > 3 {
		t.Errorf("heaviest by size: %d rows for a limit of 3", len(rows))
	}
	// A broker and a consumer group reduce the topics, and the link says so.
	of := b.run("topics_partitioning", `{"cluster":"atelier","broker":"1,2","group":"billing"}`)
	if l, _ := of["link"].(string); !strings.Contains(l, "broker=1%2C2") || !strings.Contains(l, "group=billing") {
		t.Errorf("link: %v", of["link"])
	}
	if named := b.run("topics_partitioning", `{"cluster":"atelier","q":"no-such-topic-anywhere"}`); len(named["heaviest_partitions"].(map[string]any)["size_bytes"].([]any)) != 0 {
		t.Errorf("q matching nothing keeps rows: %v", named["heaviest_partitions"])
	}
	if far := b.run("topics_partitioning", `{"cluster":"atelier","broker":99}`); len(far["heaviest_partitions"].(map[string]any)["size_bytes"].([]any)) != 0 {
		t.Errorf("broker 99 holds nothing: %v", far["heaviest_partitions"])
	}
	if _, err := b.cat.Run(context.Background(), b.env(operator), "topics_partitioning", json.RawMessage(`{"cluster":"atelier","broker":"x"}`)); err == nil {
		t.Errorf("broker x: no error")
	}
	list := b.run("list_topics", `{"cluster":"atelier","split":"under","sort":"skew"}`)
	if list == nil {
		t.Fatal("no list")
	}
	if _, err := b.cat.Run(context.Background(), b.env(operator), "list_topics", json.RawMessage(`{"cluster":"atelier","split":"nope"}`)); err == nil {
		t.Errorf("split nope: no error")
	}
	detail := b.run("topic_detail", `{"cluster":"atelier","topic":"orders","distribution":true}`)
	d, _ := detail["distribution"].(map[string]any)
	if d == nil || len(d["axes"].([]any)) < 7 || d["partitioning"] == nil {
		t.Errorf("distribution: %v", detail["distribution"])
	}
	if _, has := b.run("topic_detail", `{"cluster":"atelier","topic":"orders"}`)["distribution"]; has {
		t.Errorf("the distribution is given without being asked")
	}
	open := b.run("open_screen", `{"cluster":"atelier","screen":"topics","as":"split","split":"over"}`)
	if l, _ := open["link"].(string); !strings.Contains(l, "by=split") || !strings.Contains(l, "split=over") {
		t.Errorf("open_screen: %v", open)
	}
}
