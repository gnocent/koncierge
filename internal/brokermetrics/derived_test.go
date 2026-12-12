package brokermetrics

import (
	"math"
	"testing"
)

func TestDerivedWorksOutTheSharesAndHoldsBackUnderTheFloor(t *testing.T) {
	// 0.4 requests a second: below the floor, no share, even with a failure.
	if d := Derived(map[Metric]float64{ProduceRequests: 0.4, ProduceFailed: 0.2}); len(d) != 0 {
		t.Errorf("under the floor: %v", d)
	}
	// 10 a second of which 3 failed: 0.3. Fetch at the floor exactly: counted.
	d := Derived(map[Metric]float64{ProduceRequests: 10, ProduceFailed: 3, FetchRequests: 1, FetchFailed: 0.5, OpenFDs: 930, MaxFDs: 1000})
	if math.Abs(d[ProduceFailedRatio]-0.3) > 1e-9 || math.Abs(d[FetchFailedRatio]-0.5) > 1e-9 || math.Abs(d[FDUsedRatio]-0.93) > 1e-9 {
		t.Errorf("%v", d)
	}
	// Without the maximum, without the totals, without the failures: nothing.
	if d := Derived(map[Metric]float64{OpenFDs: 930, ProduceRequests: 10}); len(d) != 0 {
		t.Errorf("incomplete: %v", d)
	}
	if d := Derived(map[Metric]float64{OpenFDs: 1, MaxFDs: 0}); len(d) != 0 {
		t.Errorf("no limit: %v", d)
	}
	if len(DerivedCatalog()) != 3 {
		t.Error("catalog")
	}
}
