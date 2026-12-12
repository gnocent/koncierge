package clusters

import "testing"

// The numbers kept say which partition was counted (one asked for is not the topic).
func TestKeysNumbersSayTheOnePartitionCounted(t *testing.T) {
	m := keysRouteRig(t)
	m.produce("hot-events", "client-0", []byte(`{"id":1}`))
	if status, _, body := m.keys(m.alice, "hot-events", "?window=10m&partition=0"); status != 200 {
		t.Fatalf("%d %s", status, body)
	}
	k, body := m.keysNumbers(m.alice, "hot-events")
	if k == nil || k["partition"] != float64(0) {
		t.Fatalf("the partition is not told: %s", body)
	}
	if status, _, body := m.keys(m.alice, "hot-events", "?window=10m"); status != 200 {
		t.Fatalf("%d %s", status, body)
	}
	if k, body := m.keysNumbers(m.alice, "hot-events"); k == nil || k["partition"] != nil {
		t.Fatalf("a count of the topic names a partition: %s", body)
	}
}
