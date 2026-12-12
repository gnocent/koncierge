package clusters

import (
	"strings"
	"testing"
)

// A refused request (a partition the topic does not have) leaves no entry of the journal: nothing was read.
func TestKeysRouteARefusedPartitionIsNotJournaled(t *testing.T) {
	m := keysRouteRig(t)
	m.produce("hot-events", "x", []byte(`{"id":1}`))
	if status, _, body := m.keys(m.alice, "hot-events", "?partition=9999"); status != 400 {
		t.Fatalf("%d %s", status, body)
	}
	if n := len(keysAudits(m)); n != 0 {
		t.Errorf("%d entries for a refused request", n)
	}
	if status, _, body := m.keys(m.alice, "hot-events", "?partition=0"); status != 200 {
		t.Fatalf("%d %s", status, body)
	}
	if as := keysAudits(m); len(as) != 1 || !strings.Contains(string(as[0].Details), `"partition":0`) {
		t.Errorf("the entry does not name the partition: %+v", as)
	}
}
