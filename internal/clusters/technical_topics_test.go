package clusters

import (
	"testing"

	"koncierge/internal/diag"
)

// Every route that counts topics gives the technical ones apart, so that topics minus technical is the same number of
// topics of users on all of them (the topics that a route leaves out of its set are the technical ones alone).
func TestTheRoutesAgreeOnTheTopicsOfUsers(t *testing.T) {
	for _, preset := range []string{"streams33", "manual"} {
		t.Run(preset, func(t *testing.T) {
			r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: "+preset+"\n")
			r.run(6)
			topo := r.c.coll.Latest().Topology
			users, technical := 0, diag.TechnicalIn(topo.Topics, r.c.declaredTopics())
			for i := range topo.Topics {
				if !diag.Technical(&topo.Topics[i], r.c.declaredTopics()) {
					users++
				}
			}
			if preset == "streams33" && technical == 0 {
				t.Fatal("the preset has no technical topic: the test proves nothing")
			}
			base := "/api/v1/clusters/demo"
			var sum struct {
				Counts    struct{ Topics int }
				Technical int
			}
			var flow struct {
				Whole struct{ Topics, Technical int }
			}
			var fam struct {
				Items []struct{ Topics, Technical int }
			}
			var ex struct {
				Total struct{ Topics, Technical int }
			}
			var teams struct {
				Items []struct{ Topics, Technical int }
				None  struct{ Topics, Technical int }
			}
			r.get(base+"/summary", &sum)
			r.get(base+"/flow", &flow)
			r.get(base+"/families?limit=1000", &fam)
			r.get(base+"/exchanges", &ex)
			r.get(base+"/teams", &teams)
			if sum.Counts.Topics-sum.Technical != users || sum.Technical != technical {
				t.Errorf("summary: %d topics, %d technical; want %d users, %d technical", sum.Counts.Topics, sum.Technical, users, technical)
			}
			if ex.Total.Topics-ex.Total.Technical != users || ex.Total.Technical != technical {
				t.Errorf("exchanges: %+v; want %d users, %d technical", ex.Total, users, technical)
			}
			fn, ft := 0, 0
			for _, f := range fam.Items {
				fn += f.Topics
				ft += f.Technical
			}
			if fn-ft != users || flow.Whole.Topics-flow.Whole.Technical != users {
				t.Errorf("families %d-%d, flow %+v; want %d users", fn, ft, flow.Whole, users)
			}
			tn, tt := teams.None.Topics, teams.None.Technical
			for _, it := range teams.Items {
				tn, tt = tn+it.Topics, tt+it.Technical
			}
			if tn-tt != users {
				t.Errorf("teams: %d topics, %d technical; want %d users", tn, tt, users)
			}
			if l := logicalOf(topo, r.c.declaredTopics()); l.Topics-l.Technical != users {
				t.Errorf("fleet: %+v; want %d users", l, users)
			}
		})
	}
}
