package clusters

import (
	"testing"

	"koncierge/internal/diag"
)

func TestPlaceTopicsRoute(t *testing.T) {
	r := newRig(t)
	r.run(4)
	read := func(query string) diag.PlaceView {
		t.Helper()
		var out diag.PlaceView
		if status := r.get("/api/v1/clusters/demo/place/topics"+query, &out); status != 200 {
			t.Fatalf("%q: status %d", query, status)
		}
		return out
	}
	all := read("")
	if len(all.Brokers) != len(r.c.coll.Latest().Topology.Brokers) {
		t.Fatalf("cluster: %d brokers", len(all.Brokers))
	}
	b := all.Brokers[0]
	if len(b.Topics) != 3 || b.TopicsTotal <= 3 || b.Topics[0].Led < b.Topics[2].Led || b.Topics[0].Family == "" {
		t.Errorf("broker %d: %+v", b.ID, b)
	}
	one := read("?scope=broker&name=1&top=1&by=bytes")
	if len(one.Brokers) != 1 || len(one.Brokers[0].Topics) != 1 || one.Brokers[0].Topics[0].Bytes <= 0 {
		t.Errorf("broker 1: %+v", one)
	}
	if none := read("?top=0").Brokers[0]; len(none.Topics) != 0 || none.TopicsTotal != b.TopicsTotal {
		t.Errorf("top=0: %+v", none)
	}
	for query, want := range map[string]int{
		"?scope=topic": 400, "?scope=rack": 400, "?scope=cluster&name=a": 400, "?by=name": 400, "?top=21": 400, "?top=-1": 400, "?top=x": 400,
		"?scope=rack&name=nowhere": 404, "?scope=broker&name=99": 404,
	} {
		if status := r.get("/api/v1/clusters/demo/place/topics"+query, nil); status != want {
			t.Errorf("%s: status %d, want %d", query, status, want)
		}
	}
}
