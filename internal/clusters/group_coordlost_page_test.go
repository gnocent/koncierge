package clusters

import (
	"net/url"
	"testing"

	"koncierge/internal/sim"
)

// The problem group_coordinator_lost links to the page of each group it names: the page answers, says since when the
// group is not listed and why, instead of a 404.
func TestThePageOfAGroupWhoseCoordinatorIsLostAnswers(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: suite\n")
	r.run(8)
	if err := r.sim.BrokerDown(sim.SuiteLostBroker); err != nil {
		t.Fatal(err)
	}
	r.run(8)
	name := sim.SuiteLostNames()[0]
	var page struct {
		CoordLost *coordLostOut `json:"coord_lost"`
	}
	if s := r.get("/api/v1/clusters/demo/groups/"+url.PathEscape(name), &page); s != 200 {
		t.Fatalf("the page of %s: %d", name, s)
	}
	if page.CoordLost == nil || page.CoordLost.Since <= 0 || page.CoordLost.Cause != "no_leader" || page.CoordLost.Broker == nil || *page.CoordLost.Broker != sim.SuiteLostBroker {
		t.Errorf("coord_lost: %+v", page.CoordLost)
	}
	if s := r.get("/api/v1/clusters/demo/groups/nobody-at-all", nil); s != 404 {
		t.Errorf("an unknown group: %d", s)
	}
}
