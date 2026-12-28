package clusters

import (
	"slices"
	"testing"

	"koncierge/internal/source"
)

// A subject of a context of the registry is tied to the topics by its name without the context.
func TestASubjectOfAContextFindsItsTopic(t *testing.T) {
	topo := &source.Topology{Topics: []source.Topic{{Name: "orders"}}}
	for _, subject := range []string{":.paris:orders-value", ":.paris:orders-com.shop.Order"} {
		if names, _ := topicsOfSubject(topo, subject); !slices.Equal(names, []string{"orders"}) || noTopicOf(topo, subject) != "" {
			t.Errorf("%s: %v %q", subject, names, noTopicOf(topo, subject))
		}
	}
	if got := noTopicOf(topo, ":.paris:gone-value"); got != noTopicAbsent {
		t.Error(got)
	}
}
