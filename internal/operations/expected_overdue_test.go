package operations

import (
	"context"
	"slices"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

func TestOverdueUnits(t *testing.T) {
	const min = int64(60_000)
	down := []store.OperationUnit{{Unit: "a", State: store.UnitDown, Down: min}, {Unit: "b", State: store.UnitDown, Down: 2 * min}}
	must(t, Overdue(down, nil, 11*min) == nil, "ten minutes at least, without a usual duration")
	got := Overdue(down, nil, 11*min+1)
	must(t, slices.Equal(got, []string{"a"}), "%v", got)
	usual := map[string]*Usual{"a": {DownMs: 5 * min}}
	must(t, Overdue(down[:1], usual, 16*min) == nil, "three times the usual duration")
	must(t, len(Overdue(down[:1], usual, 16*min+1)) == 1, "past three times")
	// What was observed on the units done goes before the usual duration, as in Forecast.
	done := append([]store.OperationUnit{{Unit: "c", State: store.UnitChecked, Down: 1, Back: 1 + 6*min}}, down[0])
	must(t, Overdue(done, usual, 19*min) == nil, "observed: 18 minutes")
	must(t, len(Overdue(done, usual, 19*min+1)) == 1, "past the observed one")
	back := []store.OperationUnit{{Unit: "a", State: store.UnitCatchingUp, Down: min, Back: 2 * min}}
	must(t, Overdue(back, nil, 100*min) == nil, "a unit that came back is not overdue")
}

func TestALostBrokerThatDoesNotComeBackIsNoLongerExpected(t *testing.T) {
	g := newRig(t)
	usual := func(context.Context) (func([]int32) *Usual, error) {
		return func([]int32) *Usual { return &Usual{DownMs: 60_000, SyncMs: 1000} }, nil
	}
	g.r.d.Usual = usual
	g.declare(0, 3_600_000, "broker")
	at := func(ms int64) {
		g.clk.Advance(time.UnixMilli(ms).Sub(g.clk.Now()))
		g.f.at = ms
		g.step()
	}
	at(2000)
	g.f.stop(1)
	at(30_000)
	lost := iss(diag.KindBrokerLost, 1)
	expected := func() bool { _, _, ok := g.r.Expects(lost); return ok }
	must(t, expected(), "the stop of the unit in progress is expected")
	down := g.units()[0].Down
	at(down + 600_000)
	must(t, expected(), "ten minutes at least")
	at(down + 600_001)
	must(t, !expected(), "a broker that does not come back is no longer expected")
	_, _, ok := g.r.Expects(iss(diag.KindLeadershipAway, 1))
	must(t, !ok, "nor are its leaders away")
	_, _, ok = g.r.Expects(iss(diag.KindLeadersNotPreferred))
	must(t, ok, "what the whole window expects stays so")
	g.r = g.newRunner()
	g.r.d.Usual = usual
	at(down + 700_000)
	must(t, !expected(), "after a restart of Koncierge")
	cur, _ := g.r.Current()
	must(t, len(cur.Overdue) == 1, "%v", cur.Overdue)
	// An old advice says nothing of how long the unit has been down.
	g.clk.Advance(5 * time.Minute)
	g.step()
	cur, _ = g.r.Current()
	must(t, cur.Advice.Kind == AdviceStale && cur.Overdue == nil, "%s %v", cur.Advice.Kind, cur.Overdue)
}

// With a parallelism of two, the other unit in progress stays held back.
func TestOnlyTheOverdueUnitStopsBeingExpected(t *testing.T) {
	st := stateOf(t)
	st.Units[2].Overlap = false
	st.Within, st.Beyond = []string{"h1", "h3"}, nil
	st.Overdue = []string{"h1"}
	_, ok := Expects(st, iss(diag.KindMachineLost, 1, 2))
	must(t, !ok, "the overdue unit was expected")
	u, ok := Expects(st, iss(diag.KindMachineLost, 5, 6))
	must(t, ok && slices.Equal(u, []string{"h3"}), "%v %v", u, ok)
}
