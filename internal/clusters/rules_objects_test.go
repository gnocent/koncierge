package clusters

import (
	"fmt"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/rules"
)

// With a root problem the problem of a rule keeps the names of all the objects that cross it, sorted, while Items stops
// at fifty; without one it keeps none.
func TestARuleIssueKeepsAllItsObjectsWithARoot(t *testing.T) {
	var hits []rules.Hit
	for i := range 60 {
		hits = append(hits, rules.Hit{Object: fmt.Sprintf("g%02d", 59-i), Value: float64(i)})
	}
	r := &rules.Rule{Name: "slow", Def: rules.Metric{Name: rules.GroupLagMessages, Scope: rules.ScopeGroup}, Op: ">", Value: 1, Severity: "warn"}
	for _, keep := range []bool{true, false} {
		iss := (&ruleSources{in: diag.Input{KeepObjects: keep}}).issue(r, hits)
		want := 0
		if keep {
			want = 60
		}
		if len(iss.Objects) != want || iss.Total != 60 || len(iss.Items) != 50 {
			t.Fatalf("keep=%v: %d objects, total %d, %d items", keep, len(iss.Objects), iss.Total, len(iss.Items))
		}
		if keep && (iss.Objects[0] != "g00" || iss.Objects[59] != "g59") {
			t.Errorf("not sorted: %v", iss.Objects[:2])
		}
	}
}
