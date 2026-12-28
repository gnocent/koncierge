package assistant

import (
	"math"
	"testing"

	"koncierge/internal/diag"
)

// The flow says its rates in bytes beside the messages, as the bubbles of the screen do: topics, consumer groups, brokers and chains.
func TestFlowToolSaysTheBytesBesideTheMessages(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: small\n")
	b.collect(140)
	res := b.run("flow", `{"level":"topics","brokers":true,"paths":true}`)
	per := func(m map[string]any, rate, bytes string) float64 {
		r, _ := m[rate].(float64)
		v, _ := m[bytes].(float64)
		if r == 0 {
			return 0
		}
		return v / r
	}
	of := func(list, name string) map[string]any {
		for _, x := range res[list].([]any) {
			if m := x.(map[string]any); m["name"] == name {
				return m
			}
		}
		t.Fatalf("%s: no %s", list, name)
		return nil
	}
	// clickstream alone is written all the time here: one mean size makes every rate of its chain.
	size := per(of("topics", "clickstream"), "rate_per_s", "rate_bytes_per_s")
	if size < 100 || size > 2000 {
		t.Fatalf("the mean size of clickstream: %v bytes, %v", size, of("topics", "clickstream"))
	}
	if got := per(of("groups", "clickstream-agg"), "read_per_s", "read_bytes_per_s"); math.Abs(got/size-1) > 0.05 {
		t.Errorf("clickstream-agg reads messages of %v bytes, clickstream has %v", got, size)
	}
	loads, _ := res["broker_load"].([]any)
	chains, _ := res["chains"].([]any)
	said := 0
	for _, c := range chains {
		if m := c.(map[string]any); m["topic"] == "clickstream" {
			if got := per(m, "rate", "bytes_per_s"); math.Abs(got/size-1) > 0.05 {
				t.Errorf("chain %v: messages of %v bytes", m, got)
			}
			said++
		}
	}
	led := 0
	for _, l := range loads {
		if m := l.(map[string]any); per(m, "rate_per_s", "rate_bytes_per_s") > 0 && per(m, "read_per_s", "read_bytes_per_s") > 0 && per(m, "replication_per_s", "replication_bytes_per_s") > 0 {
			led++
		}
	}
	// The list and the page of a topic say the same.
	list := b.run("list_topics", `{"q":"clickstream"}`)["topics"].([]any)[0].(map[string]any)
	page := b.run("topic_detail", `{"topic":"clickstream"}`)
	for where, m := range map[string]map[string]any{"list_topics": list, "topic_detail": page} {
		if got := per(m, "produced_msg_s", "produced_bytes_s"); math.Abs(got/size-1) > 0.05 {
			t.Errorf("%s: messages of %v bytes, the flow has %v", where, got, size)
		}
		if got, _ := m["mean_size_bytes"].(float64); math.Abs(got/size-1) > 0.05 {
			t.Errorf("%s: a mean size of %v bytes, the flow has %v", where, got, size)
		}
	}
	// So does a consumer group, topic by topic.
	read := 0
	for _, x := range b.run("group_detail", `{"group":"clickstream-agg"}`)["readings"].([]any) {
		m := x.(map[string]any)
		if got := per(m, "read_msg_s", "read_bytes_s"); got != 0 {
			if read++; m["topic"] == "clickstream" && math.Abs(got/size-1) > 0.05 {
				t.Errorf("group_detail: messages of %v bytes, the flow has %v", got, size)
			}
		}
	}
	if read == 0 {
		t.Error("group_detail says the bytes of no topic")
	}
	// So does its family, and the consumer group that reads it there.
	for _, f := range b.run("families", `{"q":"clickstream"}`)["families"].([]any) {
		m := f.(map[string]any)
		if m["name"] != "clickstream" {
			continue
		}
		reader := m["readers"].([]any)[0].(map[string]any)
		for where, got := range map[string]float64{"produced": per(m, "produced_msg_s", "produced_bytes_s"), "read": per(m, "read_msg_s", "read_bytes_s"),
			"reader": per(reader, "read_msg_s", "read_bytes_s")} {
			if math.Abs(got/size-1) > 0.05 {
				t.Errorf("families, %s: messages of %v bytes, the flow has %v: %v", where, got, size, m)
			}
		}
		size = 0
	}
	if size != 0 {
		t.Error("families: no family clickstream")
	}
	if said == 0 || led == 0 {
		t.Errorf("%d chains and %d brokers say their bytes: %v", said, led, res["broker_load"])
	}
}

// What has no mean size says no bytes; a sum that lacks a part says it is a floor.
func TestFlowToolSaysNoBytesItDoesNotKnow(t *testing.T) {
	v := 100.4
	loads := brokerLoadOut([]diag.BrokerLoad{{ID: 1, Rate: 5}, {ID: 2, Rate: 5, BytesRate: &v, BytesPartial: true}})
	if _, has := loads[0]["rate_bytes_per_s"]; has || loads[1]["rate_bytes_per_s"] != 100.0 || loads[1]["bytes_partial"] != true {
		t.Errorf("broker load: %v", loads)
	}
	// A topic of known size at rest and a compacted one that is written: nothing is added up, which is not 0 bytes.
	none := 0.0
	if m := brokerLoadOut([]diag.BrokerLoad{{ID: 1, Rate: 50, BytesRate: &none, BytesPartial: true}})[0]; m["rate_bytes_per_s"] != nil || m["bytes_partial"] != nil {
		t.Errorf("a floor of nothing: %v", m)
	}
	if m := brokerLoadOut([]diag.BrokerLoad{{ID: 1, BytesRate: &none}})[0]; m["rate_bytes_per_s"] != 0.0 {
		t.Errorf("a broker at rest: %v", m)
	}
	topics := []diag.FlowNode{{ID: "t:a", Name: "a"}}
	places := []diag.FlowNode{{ID: "r:x", Kind: diag.NodeRack, Name: "x"}}
	groups := []diag.FlowNode{{ID: "g:g", Name: "g"}}
	chain := func(paths ...diag.FlowPath) map[string]any { return chainsOut(paths, topics, places, groups)[0] }
	p := diag.FlowPath{Topic: "t:a", Place: "r:x", Group: "g:g", Rate: 5}
	known := p
	known.BytesRate = &v
	if m := chain(p); m["bytes_per_s"] != nil || m["bytes_partial"] != nil {
		t.Errorf("no mean size: %v", m)
	}
	if m := chain(known, known); m["bytes_per_s"] != 201.0 || m["bytes_partial"] != nil {
		t.Errorf("two members: %v", m)
	}
	if m := chain(known, p); m["bytes_per_s"] != 100.0 || m["bytes_partial"] != true {
		t.Errorf("one part missing: %v", m)
	}
}
