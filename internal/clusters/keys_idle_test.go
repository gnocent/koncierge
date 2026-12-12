package clusters

import "testing"

// A partition with no message in the window is read: it counts (state counted, no message), it is not told unread.
func TestKeysRouteAnEmptyPartitionIsCountedNotUnread(t *testing.T) {
	m := keysRouteRig(t)
	m.produce("hot-events", "x", []byte(`{"id":1}`))
	status, out, body := m.keys(m.alice, "hot-events", "?window=10m")
	if status != 200 || len(out.Partitions) == 0 {
		t.Fatalf("%d %s", status, body)
	}
	for _, p := range out.Partitions {
		if p.State != "counted" {
			t.Errorf("partition %d: %s", p.Partition, p.State)
		}
	}
	if n, body := m.keysNumbers(m.alice, "hot-events"); n == nil || n["partitions_unread"] != nil {
		t.Errorf("unread in the numbers: %s", body)
	}
}
