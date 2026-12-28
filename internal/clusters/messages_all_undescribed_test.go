package clusters

import (
	"strings"
	"testing"

	"koncierge/internal/sim"
)

// A topic that could not be described has no partition to read: it is an error, not an empty window read to its end.
func TestReadingATopicThatCannotBeDescribedIsAnError(t *testing.T) {
	r := simRig(t, sim.Spec{Seed: 1, Topics: []sim.TopicSpec{{Name: "hidden", Partitions: 2, RF: 3, Messages: 100, Undescribable: true}}})
	r.run(2)
	for _, query := range []string{"?from=0", "?last=100"} {
		if status, body := r.rawGet("/api/v1/clusters/demo/topics/hidden/messages" + query); status != 502 || !strings.Contains(string(body), "undescribable") {
			t.Errorf("%s: %d %s", query, status, body)
		}
	}
}
