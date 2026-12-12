package clusters

import (
	"fmt"
	"net/url"
	"testing"
)

// The route answers for a known topic from the collection, and 404 for an unknown one; the topic of the rig has
// its partitions measured on the size axis once the brokers have been read.
func TestDistributionRouteAnswersForATopic(t *testing.T) {
	r := newRig(t)
	r.run(3)
	name := r.c.coll.Latest().Topology.Topics[0].Name
	var d distribution
	if status := r.get("/api/v1/clusters/demo/topics/"+url.PathEscape(name)+"/distribution", &d); status != 200 {
		t.Fatalf("status %d", status)
	}
	if d.Topic != name || d.Partitions == 0 || len(d.Axes) < 7 {
		t.Errorf("distribution: %+v", d)
	}
	var none distribution
	if status := r.get("/api/v1/clusters/demo/topics/nobody-here/distribution", &none); status != 404 {
		t.Errorf("unknown topic: %d", status)
	}
}

// At a past date, the route answers from the capture alone: placement and size, no rate.
func TestDistributionRouteInThePastKeepsPlacementAndSize(t *testing.T) {
	r := newRig(t)
	r.run(4)
	at := r.c.coll.Latest().Topology.At
	name := r.c.coll.Latest().Topology.Topics[0].Name
	var d distribution
	if status := r.get("/api/v1/clusters/demo/topics/"+url.PathEscape(name)+fmt.Sprintf("/distribution?at=%d", at), &d); status != 200 {
		t.Fatalf("status %d", status)
	}
	for _, a := range d.Axes {
		if (a.Key == "produced" || a.Key == "read" || a.Key == "lag") && a.Note != "unmeasured" {
			t.Errorf("%s is measured in the past: %+v", a.Key, a)
		}
	}
}
