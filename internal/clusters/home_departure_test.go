package clusters

import (
	"testing"
	"time"

	"koncierge/internal/diag"
)

// A lost broker tells how it left, from its broker_left event: a stop asked is clean, a kill is not told clean; the
// departure carries the date of the problem.
func TestAnIssueOfALostBrokerTellsHowItLeft(t *testing.T) {
	for _, tc := range []struct {
		name string
		stop func(r *rig) error
		want []string // the accepted verdicts
	}{
		{"stop", func(r *rig) error { return r.sim.StopBroker(1) }, []string{diag.DepartureClean}},
		{"kill", func(r *rig) error { return r.sim.KillBroker(1) }, []string{diag.DepartureAbrupt}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: jbod\n")
			r.run(8)
			if err := tc.stop(r); err != nil {
				t.Fatal(err)
			}
			r.clk.Advance(time.Minute)
			r.run(4)
			var out struct {
				Items []diag.Issue `json:"items"`
			}
			if st := r.get("/api/v1/clusters/demo/issues", &out); st != 200 {
				t.Fatalf("status %d", st)
			}
			for _, it := range out.Items {
				if it.Kind != diag.KindBrokerLost {
					continue
				}
				d := it.Departure
				if d == nil || d.At != it.Since || !contains(tc.want, d.How) {
					t.Fatalf("departure %+v of %+v, want one of %v", d, it, tc.want)
				}
				return
			}
			t.Fatalf("no broker_lost in %+v", out.Items)
		})
	}
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}
