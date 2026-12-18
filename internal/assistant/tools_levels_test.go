package assistant

import (
	"fmt"
	"testing"
)

func validLevel(v any) bool {
	s, _ := v.(string)
	return s == "ok" || s == "warn" || s == "bad" || s == "mute"
}

// rowLevel is the level of a row of a list: a row without level is ok.
func rowLevel(v any) any {
	if v == nil {
		return "ok"
	}
	return v
}

// The tools that give a cluster, a broker, a topic or a group repeat the level the server served with it (and its cause):
// the detail and the list say the same, and nothing is judged again here.
func TestTheMCPToolsSayTheLevelOfTheirObjects(t *testing.T) {
	b := fleetBench(t)
	for _, c := range b.run("list_clusters", `{}`)["clusters"].([]any) {
		m := c.(map[string]any)
		if !validLevel(m["level"]) {
			t.Errorf("cluster %v: level %v", m["id"], m["level"])
		}
	}
	// A broker: the list and the detail agree.
	brokers := b.run("list_brokers", `{"cluster":"prod"}`)["brokers"].([]any)
	if len(brokers) == 0 {
		t.Fatal("no broker")
	}
	for _, x := range brokers {
		row := x.(map[string]any)
		if row["level"] != nil && !validLevel(row["level"]) {
			t.Fatalf("list_brokers: %v", row)
		}
		d := b.run("broker_detail", fmt.Sprintf(`{"cluster":"prod","broker":%v}`, row["id"]))
		if d["level"] != rowLevel(row["level"]) || row["level"] != nil && d["cause"] != row["cause"] {
			t.Errorf("broker %v: detail %v/%v, list %v/%v", row["id"], d["level"], d["cause"], row["level"], row["cause"])
		}
	}
	// A topic.
	topics := b.run("list_topics", `{"cluster":"prod","internal":true}`)["topics"].([]any)
	if len(topics) == 0 {
		t.Fatal("no topic")
	}
	row := topics[0].(map[string]any)
	d := b.run("topic_detail", fmt.Sprintf(`{"cluster":"prod","topic":%q}`, row["name"]))
	if !validLevel(d["level"]) || d["level"] != rowLevel(row["level"]) || row["level"] != nil && d["cause"] != row["cause"] {
		t.Errorf("topic %v: detail %v/%v, list %v/%v", row["name"], d["level"], d["cause"], row["level"], row["cause"])
	}
	// A group.
	// The list of the groups is cut to fit its answer: its rows stay as they were, the detail says the level.
	groups := b.run("list_groups", `{"cluster":"prod"}`)["groups"].([]any)
	if len(groups) == 0 {
		t.Fatal("no group")
	}
	d = b.run("group_detail", fmt.Sprintf(`{"cluster":"prod","group":%q}`, groups[0].(map[string]any)["name"]))
	if !validLevel(d["level"]) {
		t.Errorf("group detail: %v", d["level"])
	}
	// The row of the list says the same level, as its health.
	if row := groups[0].(map[string]any); row["health"] != d["level"] {
		t.Errorf("group row: health %v, detail level %v", row["health"], d["level"])
	}
	// The racks.
	racks := b.run("list_brokers", `{"cluster":"prod","group_by":"rack"}`)
	for _, r := range racks["racks"].([]any) {
		if l := r.(map[string]any)["level"]; l != nil && !validLevel(l) {
			t.Errorf("rack: %v", r)
		}
	}
}
