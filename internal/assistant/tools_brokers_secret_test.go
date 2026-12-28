package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// The simulator holds a witness secret and witness paths of key stores on every broker: none reaches the assistant.
func TestNoSecretLeavesToTheAssistant(t *testing.T) {
	b, s := lostBench(t)
	if err := s.SetBrokerConfig(2, "num.partitions", "17"); err != nil {
		t.Fatal(err)
	}
	c, _ := b.reg.Get("prod")
	c.Collector().CollectTopology(context.Background())
	// A change of a path of key stores is a change the history could tell.
	if err := s.SetBrokerConfig(2, "ssl.keystore.location", "/witness-moved/keystore.jks"); err != nil {
		t.Fatal(err)
	}
	b.clk.Advance(time.Minute)
	c.Collector().CollectTopology(context.Background())
	out, err := json.Marshal(b.run("broker_detail", `{"broker":2,"changes":true}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "num.partitions") || strings.Contains(string(out), "witness-") {
		t.Errorf("broker_detail: %s", out)
	}
	// The configuration of the broker says its gap first, and names neither a secret nor the path of a key store.
	for _, args := range []string{`{"broker":2}`, `{"broker":2,"q":"keystore"}`, `{"broker":2,"q":"ssl"}`} {
		out, err = json.Marshal(b.run("broker_configuration", args))
		if err != nil {
			t.Fatal(err)
		}
		for _, no := range []string{"witness-", `"path"`, "masked", "keystore.location", "truststore.location", "password"} {
			if strings.Contains(string(out), no) {
				t.Errorf("broker_configuration %s says %s: %s", args, no, out)
			}
		}
	}
	first := b.run("broker_configuration", `{"broker":2}`)["entries"].([]any)[0].(map[string]any)
	if first["key"] != "num.partitions" || first["state"] != "apart" && first["state"] != "waiting" {
		t.Errorf("the gap is not first: %v", first)
	}
	got := b.run("broker_configuration", `{"broker":2,"q":"NUM.PARTITIONS"}`)["entries"].([]any)
	for _, e := range got {
		if key := e.(map[string]any)["key"].(string); !strings.Contains(key, "num.partitions") {
			t.Errorf("the filter by key: %s", key)
		}
	}
	if len(got) == 0 {
		t.Error("the filter by key keeps nothing")
	}
}

// The options of restart_ready are those of the route: what they add is absent without them.
func TestRestartReadyOptions(t *testing.T) {
	b := newBench(t, "clusters:\n  - id: demo\n    sim: small\n")
	b.collect(2)
	plain, wide := b.run("restart_ready", `{"broker":1}`), b.run("restart_ready", `{"broker":1,"wider":true,"others":true,"topics":true}`)
	for _, k := range []string{"rack", "others", "topics"} {
		if _, ok := plain[k]; ok {
			t.Errorf("%s without its option: %v", k, plain[k])
		}
		if _, ok := wide[k]; !ok {
			t.Errorf("%s with its option is absent: %v", k, wide)
		}
	}
}
