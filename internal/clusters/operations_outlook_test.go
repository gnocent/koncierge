package clusters

import (
	"encoding/json"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/operations"
	"koncierge/internal/source"
	"koncierge/internal/store"
)

// The checks of the units done date their verdict: the forecast counts them, and the gap between two units.
func TestOperationForecastCountsTheChecks(t *testing.T) {
	const min = int64(60_000)
	now := 100 * min
	in := diag.Input{Topology: &source.Topology{At: now, Brokers: []source.Broker{{ID: 1, Host: "m1"}, {ID: 2, Host: "m2"}, {ID: 3, Host: "m3"}}}}
	done := func(unit string, down int64) store.OperationUnit {
		raw, _ := json.Marshal(operations.Checks{At: down + 10*min})
		return store.OperationUnit{Unit: unit, State: store.UnitChecked, Down: down, Back: down + 3*min, Synced: down + 5*min, Checks: raw}
	}
	units := []store.OperationUnit{done("1", 10*min), done("2", 40*min), {Unit: "3", State: store.UnitPending}}
	defs := []operations.UnitDef{{ID: "1", Brokers: []int32{1}}, {ID: "2", Brokers: []int32{2}}, {ID: "3", Brokers: []int32{3}}}
	op := store.Operation{ID: 1, Started: 5 * min, Parallel: 1}
	out, _ := liveOf(liveInput{Now: now, EveryMs: 30_000, In: in, Operation: &operationDetail{Operation: op, Defs: defs},
		State: &operations.State{Op: op, Defs: defs, Units: units, At: now}})
	if out.Forecast == nil || out.Forecast.Earliest || out.Forecast.EndMs != 110*min {
		t.Fatalf("forecast: %+v", out.Forecast)
	}
	c := &Climb{Unit: "broker"}
	climbAhead(c, climbInput{In: in, Now: now, Parallel: 1, Units: units}, []int32{1, 2}, []int32{3})
	if c.End != 110*min || c.Earliest {
		t.Fatalf("climb: %+v", c)
	}
	climbAhead(c, climbInput{In: in, Now: now, Parallel: 1, Units: units[:1]}, []int32{1}, []int32{2, 3})
	if !c.Earliest {
		t.Fatalf("climb, no gap seen: %+v", c)
	}
}
