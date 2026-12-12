package clusters

import (
	"slices"
	"testing"

	"koncierge/internal/config"
)

// A declaration wins over the recognition by name: three topics of any name, an absent one is the defect "absent", no declaration leaves the
// recognition as it was.
func TestDeclaredInternalTopicsWinOverTheName(t *testing.T) {
	cn := config.Connect{Name: "a", InternalTopics: config.ConnectInternalTopics{Config: "x-cfg", Offsets: "x-off", Status: "x-sta"}}
	// Two triplets by name: ambiguous without a declaration, found with it.
	topics := append(triplet("a", 1, 3, compact, 2), triplet("b", 1, 3, compact, 2)...)
	topics = append(topics, itTopic("x-cfg", 1, 3, compact, 2), itTopic("x-off", 25, 3, compact, 2))
	topo := itTopo(3, topics...)
	if out := internalTopicsFor(topo, config.Connect{Name: "a"}, 1); out.Found || out.Reason != "ambiguous" || out.Declared {
		t.Errorf("not declared: %+v", out)
	}
	out := internalTopicsFor(topo, cn, 2)
	if !out.Found || !out.Declared || len(out.Items) != 3 || out.Items[0].Topic != "x-cfg" || out.Items[2].Topic != "x-sta" {
		t.Fatalf("declared: %+v", out)
	}
	if got := codes(out.Items[0]); len(got) != 0 {
		t.Errorf("a healthy declared topic has defects: %v", got)
	}
	if got := codes(out.Items[2]); !slices.Equal(got, []string{"absent"}) {
		t.Errorf("the declared topic that does not exist: %v, want [absent]", got)
	}
}

// When one Connect cluster declares its topics and another does not, the recognition by name of the second counts only the
// undeclared Connect clusters and never takes a topic that the first declared.
func TestRecognitionByNameIgnoresTheDeclaringConnect(t *testing.T) {
	declaring := config.Connect{Name: "a", InternalTopics: config.ConnectInternalTopics{Config: "x-cfg", Offsets: "x-off", Status: "x-sta"}}
	plain := config.Connect{Name: "b"}
	topics := append(triplet("b", 1, 3, compact, 2), itTopic("x-cfg", 1, 3, compact, 2), itTopic("x-off", 25, 3, compact, 2), itTopic("x-sta", 5, 3, compact, 2))
	topo := itTopo(3, topics...)
	out := internalTopicsAmong(topo, []config.Connect{declaring, plain}, plain)
	// The triplet left is not given to the second Connect: two Connect clusters are still two (arbitrage 7, the rule is unchanged).
	if out.Found || out.Declared || out.Reason != "ambiguous" {
		t.Fatalf("the second Connect: %+v", out)
	}
	// The declared topics are not candidates: with a triplet named like them, the second one finds none.
	only := itTopo(3, triplet("x", 1, 3, compact, 2)...)
	decl := config.Connect{Name: "a", InternalTopics: config.ConnectInternalTopics{Config: "x-configs", Offsets: "x-offsets", Status: "x-status"}}
	if out := internalTopicsAmong(only, []config.Connect{decl, plain}, plain); out.Found || out.Reason != "none" {
		t.Errorf("declared topics taken as candidates: %+v", out)
	}
}

// A request filters the topology of the declared topics once for all its Connect clusters, not once per Connect.
func TestTheInternalTopicsOfARequestAreFilteredOnce(t *testing.T) {
	declaring := config.Connect{Name: "a", InternalTopics: config.ConnectInternalTopics{Config: "x-cfg", Offsets: "x-off", Status: "x-sta"}}
	b, c := config.Connect{Name: "b"}, config.Connect{Name: "c"}
	topo := itTopo(3, append(triplet("b", 1, 3, compact, 2), itTopic("x-cfg", 1, 3, compact, 2))...)
	cfgs := []config.Connect{declaring, b, c}
	before := internalViewsBuilt.Load()
	plan := newInternalPlan(topo, cfgs)
	for _, cn := range cfgs {
		plan.of(cn)
	}
	if got := internalViewsBuilt.Load() - before; got != 1 {
		t.Errorf("filtered topologies for 3 Connect clusters: %d, want 1", got)
	}
}
