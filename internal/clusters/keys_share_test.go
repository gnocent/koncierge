package clusters

import (
	"strings"
	"testing"

	"koncierge/internal/source"
)

// The bytes of the sample are shared by what each partition holds in the window: a partition with one message among forty does not
// get the whole budget, it is cut (told), and what the others read is not its to take.
func TestKeysRouteBytesAreSharedByTheOffsetsOfThePartitions(t *testing.T) {
	m := keysRouteRig(t)
	old := keysBytes
	keysBytes = 300
	defer func() { keysBytes = old }()
	val := []byte(strings.Repeat("v", 20))
	for i := 0; i < 40; i++ {
		m.produce("hot-events", "x", val)
	}
	if _, _, err := m.sim.Produce(t.Context(), "hot-events", source.Record{Partition: 1, Key: []byte("y"), Value: val}); err != nil {
		t.Skip("the topic has one partition")
	}
	status, out, body := m.keys(m.alice, "hot-events", "?window=10m")
	if status != 200 {
		t.Fatalf("%d %s", status, body)
	}
	for _, p := range out.Partitions {
		if p.Partition == 1 && (p.State != "cut" || p.Read != 0) {
			t.Errorf("the small partition got more than its share: %+v", p)
		}
	}
}
