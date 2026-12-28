package clusters

import (
	"testing"
	"time"

	"koncierge/internal/diag"
)

// On the simulator, from the collection to the problem: a group whose member leaves and comes back in a
// loop (stock-reservations, read in the stream of __consumer_offsets) and a group of the consumer
// protocol whose epoch climbs (fraud-scorer-v2) raise group_rebalancing; a calm group does not; stopped,
// both are resolved once their rebalances have left the hour.
func TestTheRebalancesOfTheSimulatorRaiseTheProblemAndResolveIt(t *testing.T) {
	r := rigWith(t, "clusters:\n  - id: demo\n    name: Demo\n    sim: storm\n    collect: {consumer_offsets: true}\n")
	r.run(48) // 12 minutes: six turns of the loop of the classic group (a restart counts when the member is back), and twelve of the other
	named := func() map[string]int64 {
		out := map[string]int64{}
		var is struct {
			Items []diag.Issue `json:"items"`
		}
		r.get("/api/v1/clusters/demo/issues", &is)
		for _, iss := range is.Items {
			if iss.Kind == diag.KindRebalancing {
				for _, it := range iss.Items {
					out[it.Name] = it.Value
				}
			}
		}
		return out
	}
	raised := named()
	if len(raised) != 2 || raised["stock-reservations"] < 5 || raised["fraud-scorer-v2"] < 5 {
		t.Fatalf("problem on %v, want stock-reservations (5 or more) and fraud-scorer-v2 (5 or more) only", raised)
	}

	summary := func(group string) diag.RebalanceSummary {
		t.Helper()
		var g struct {
			Summary struct {
				Rebalances *diag.RebalanceSummary `json:"rebalances"`
			} `json:"summary"`
		}
		if status := r.get("/api/v1/clusters/demo/groups/"+group, &g); status != 200 || g.Summary.Rebalances == nil {
			t.Fatalf("%s: status %d, rebalances %+v", group, status, g.Summary.Rebalances)
		}
		return *g.Summary.Rebalances
	}
	s := summary("stock-reservations")
	if s.Source != diag.RebalanceStream || s.Restarts != int(raised["stock-reservations"]) || s.LongestMs != 48_000 || s.Last == 0 || s.TopMember == "" || s.TopMemberMoves != s.Count {
		t.Errorf("stock-reservations: %+v", s)
	}
	if e := summary("fraud-scorer-v2"); e.Source != diag.RebalanceEpoch || e.Restarts != int(raised["fraud-scorer-v2"]) || e.TopMember != "" {
		t.Errorf("fraud-scorer-v2: %+v", e)
	}
	if b := summary("billing"); b.Count != 0 || b.LongestMs != 0 {
		t.Errorf("billing: %+v", b)
	}

	// The loops stop: the problem holds while the rebalances are in the hour, and is gone after.
	for _, g := range []string{"stock-reservations", "fraud-scorer-v2"} {
		if err := r.sim.SetRebalanceLoop(g, 0); err != nil {
			t.Fatal(err)
		}
	}
	r.run(8) // 2 minutes more
	if still := named(); len(still) != 2 {
		t.Errorf("problem on %v two minutes after the loops stopped, want both still", still)
	}
	r.run(int(time.Hour / (15 * time.Second)))
	if gone := named(); len(gone) != 0 {
		t.Errorf("problem on %v an hour after the loops stopped, want none", gone)
	}
}
