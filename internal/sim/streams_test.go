package sim

import (
	"slices"
	"testing"
)

// A group declares roundrobin unless its spec names another assignor, and none while it has no
// members; the preset streams has the assignor stream on its applications.
func TestGroupProtocol(t *testing.T) {
	c, _ := preset(t, "streams")
	topo := read(t, c)
	want := map[string][2]string{ // state, protocol
		"orders-enricher":        {"Stable", "stream"},
		"fraud-scoring-stream":   {"Stable", "stream"},
		"legacy-billing-sync":    {"Empty", ""},
		"orders-enricher-canary": {"Stable", "roundrobin"},
		"billing":                {"Stable", "roundrobin"},
	}
	for name, w := range want {
		g := topo.Group(name)
		if g == nil {
			t.Fatalf("no group %s", name)
		}
		if g.State != w[0] || g.Protocol != w[1] || g.ProtocolType != "consumer" {
			t.Errorf("%s: %s %s/%s, want %v", name, g.State, g.ProtocolType, g.Protocol, w)
		}
	}
	s := sample(t, c)
	rep := "orders-enricher-KSTREAM-AGGREGATE-0000000004-repartition"
	for _, group := range []string{"orders-enricher", "orders-enricher-canary"} {
		if len(s.Commits[group][rep]) != 12 {
			t.Errorf("%s: commits on the repartition = %d partitions", group, len(s.Commits[group][rep]))
		}
	}
	if _, ok := s.Commits["legacy-billing-sync"]["billing.invoices.v1"]; !ok {
		t.Error("the emptied group keeps its commits")
	}
	for _, tp := range topo.Topics {
		if tp.Internal && !slices.Contains([]string{"__consumer_offsets", "__transaction_state"}, tp.Name) {
			t.Errorf("%s is marked internal: Kafka marks no topic of an application", tp.Name)
		}
	}
}
