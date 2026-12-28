package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"koncierge/internal/sim"
)

// broker_replicas answers the tab Replicas of a broker, cut: the topics at fault first, the others counted.
func TestToolBrokerReplicas(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: isr\n    sim: replicas-isr\n  - id: wide\n    sim: wide\n")
	b.collect(24)
	late := func(topic any) (n int) {
		for _, r := range topic.(map[string]any)["replicas"].([]any) {
			if r.(map[string]any)["role"] == "out_of_isr" {
				n++
			}
		}
		return n
	}

	got := b.run("broker_replicas", fmt.Sprintf(`{"cluster":"isr","broker":%d}`, sim.ReplicasFollower))
	topics := got["topics"].([]any)
	if late(topics[0]) == 0 || got["summary"].(map[string]any)["late"].(float64) != 5 {
		t.Errorf("the topics with late copies come first: %v", topics[0])
	}
	if link := fmt.Sprint(got["link"]); !strings.Contains(link, fmt.Sprintf("/c/isr/b/%d?", sim.ReplicasFollower)) || !strings.Contains(link, "tab=replicas") {
		t.Errorf("link: %s", link)
	}

	first := topics[0].(map[string]any)["topic"].(string)
	one := b.run("broker_replicas", fmt.Sprintf(`{"cluster":"isr","broker":%d,"q":%q,"by":"produced"}`, sim.ReplicasFollower, first+"/"))
	if kept := one["topics"].([]any); len(kept) != 1 || kept[0].(map[string]any)["topic"] != first {
		t.Errorf("q keeps the topic named: %v", kept)
	}

	wide := b.run("broker_replicas", `{"cluster":"wide","broker":1,"cmp":"hour"}`)
	all := int(wide["summary"].(map[string]any)["topics"].(float64))
	if n := len(wide["topics"].([]any)); n > 20 || n == 0 || int(wide["topics_left_out"].(float64)) != all-n {
		t.Errorf("wide: %d topics of %d, left out %v", n, all, wide["topics_left_out"])
	}

	over := b.run("broker_replicas", `{"cluster":"wide","broker":1,"as":"time","by":"produced","cmp":"hour"}`)
	rows := over["rows"].([]any)
	if len(rows) == 0 || len(rows) > 20 || over["cols"].(float64) != 24 {
		t.Errorf("time: %d rows, %v columns", len(rows), over["cols"])
	}

	for _, bad := range []string{`{"cluster":"isr"}`, `{"cluster":"isr","broker":1,"by":"cpu"}`, `{"cluster":"isr","broker":1,"dir":"/nope"}`} {
		if _, err := b.cat.Run(context.Background(), b.env(operator), "broker_replicas", json.RawMessage(bad)); err == nil {
			t.Errorf("%s: accepted", bad)
		}
	}
}
