package clusters

import (
	"encoding/json"
	"testing"
)

// A partition whose end is not known says no lag for its groups: 0 would read "up to date".
func TestTopicLogOfAnUnknownEndSaysNoLag(t *testing.T) {
	r := newRig(t)
	r.run(5)
	delete(r.c.coll.Latest().Offsets.End["orders"], 2)
	for _, query := range []string{"", "?partition=2"} {
		var log struct {
			Partitions []struct {
				Groups []map[string]json.RawMessage `json:"groups"`
			} `json:"partitions"`
		}
		if status := r.get("/api/v1/clusters/demo/topics/orders/log"+query, &log); status != 200 {
			t.Fatalf("log: %d", status)
		}
		p := log.Partitions[len(log.Partitions)-1]
		if query == "" {
			p = log.Partitions[2]
		}
		if len(p.Groups) == 0 {
			t.Fatalf("%q: no group on the partition", query)
		}
		for _, g := range p.Groups {
			if g["lag"] != nil || g["wait_ms"] != nil {
				t.Errorf("%q: lag %s, wait_ms %s with no end", query, g["lag"], g["wait_ms"])
			}
		}
	}
}
