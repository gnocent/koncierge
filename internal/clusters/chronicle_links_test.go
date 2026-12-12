package clusters

import (
	"fmt"
	"testing"

	"koncierge/internal/source"
)

func TestChronicleLinksOfATopic(t *testing.T) {
	topo := &source.Topology{Topics: []source.Topic{{Name: "orders"}, {Name: "orders-v2"}}}
	near := topicLinks(topo, "orders",
		map[string][]string{"main/sink": {"orders"}, "main/other": {"orders-v2"}},
		[]string{"orders-value", "orders-v2-value", "unrelated"})
	var got []string
	for _, n := range near {
		got = append(got, fmt.Sprintf("%s/%s/%s", n.Kind, n.Name, n.Relation))
	}
	want := "[connector/main/sink/tied_to schema/orders-value/tied_to]"
	if fmt.Sprint(got) != want {
		t.Errorf("got %v", got)
	}
}
