package diag

import (
	"testing"

	"koncierge/internal/source"
)

// A pair at risk by the projection of the corridor alone has no age to count by: the verdict does not make one up
// (an oldest message "0 s old"), the corridor dates the catch.
func TestAProjectedPairWithNoAgeHasNoCountByAge(t *testing.T) {
	projected := GroupLag{Group: "g", Topic: "t", Lag: 40, Retention: 7 * 24 * 3600 * 1000, Projected: true}
	if !AtRisk(projected) {
		t.Fatal("the corridor says it is caught")
	}
	if got := retentionProofs([]GroupLag{projected}, 40); len(got) != 0 {
		t.Errorf("a proof by age for a group of unknown age: %+v", got)
	}
	projected.Behind = &Behind{Lo: 9 * 24 * 3600 * 1000, Hi: 9 * 24 * 3600 * 1000}
	if got := retentionProofs([]GroupLag{projected}, 40); len(got) != 1 || got[0].Code != "retention_close" {
		t.Errorf("a known age keeps its proof: %+v", got)
	}
	if AtRisk(GroupLag{Lag: 0, Projected: true}) {
		t.Error("nothing to read, nothing to lose")
	}
}

// A retention of 0 (unknown) never makes a group urgent by age; the loss stays urgent without it.
func TestRetentionRiskNeedsARetentionToBeSevereByAge(t *testing.T) {
	topo := &source.Topology{Groups: []source.Group{{Name: "g", Members: []source.Member{{ID: "m"}}}}}
	topo.Sort()
	in := Input{Topology: topo, Lags: []GroupLag{{Group: "g", Topic: "t", Lag: 10, Projected: true}}}
	iss, ok := retentionRisk(in)
	if !ok || iss.Severity == Severe {
		t.Fatalf("no retention: %+v", iss)
	}
	in.Lags[0].Lost = true
	if iss, ok = retentionRisk(in); !ok || iss.Severity != Severe {
		t.Fatalf("lost: %+v", iss)
	}
}
