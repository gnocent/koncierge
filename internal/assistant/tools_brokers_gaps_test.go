package assistant

import (
	"context"
	"testing"
)

// broker_detail gives the gaps of the broker asked, from the comparison of the page: the key that another broker
// holds differently is named for that broker and not for the others.
func TestBrokerDetailConfigGapsAreThoseOfTheBrokerAsked(t *testing.T) {
	b, s := lostBench(t)
	if err := s.SetBrokerConfig(2, "num.partitions", "17"); err != nil {
		t.Fatal(err)
	}
	c, _ := b.reg.Get("prod")
	c.Collector().CollectTopology(context.Background())

	keysOf := func(id string) (map[string]bool, map[string]any) {
		d := b.run("broker_detail", `{"broker":`+id+`}`)
		g, _ := d["config_gaps"].(map[string]any)
		if g == nil {
			t.Fatalf("broker %s: no config_gaps in %v", id, d["config_gaps_unavailable"])
		}
		keys := map[string]bool{}
		for _, it := range g["gaps"].([]any) {
			keys[it.(map[string]any)["key"].(string)] = true
		}
		return keys, g
	}
	two, g := keysOf("2")
	if !two["num.partitions"] || g["tracked"] == nil || g["brokers"] == nil {
		t.Errorf("broker 2: %v", g)
	}
	if one, _ := keysOf("1"); one["num.partitions"] {
		t.Errorf("broker 1 does not differ from the majority: %v", one)
	}
}
