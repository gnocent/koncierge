package operations

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"koncierge/internal/store"
)

func TestReportOfAnOperation(t *testing.T) {
	f := newFake(2)
	before := f.snap(nil)
	f.stop(1)
	f.start(true, 1) // led by the others now: not preferred
	cur := f.snap(nil)
	chk, _ := json.Marshal(Checks{At: 900, Verdict: VerdictSame})
	st := State{Op: store.Operation{ID: 1, Started: 100}, Before: before, Cur: cur, Units: []store.OperationUnit{
		{Unit: "h1", State: store.UnitChecked, Down: 200, Back: 400, Synced: 700, Restarts: 1, Checks: chk},
		{Unit: "h2", State: store.UnitChecked, Down: 800, Back: 800, Synced: 850, Restarts: 1, Deduced: true, Early: true},
		{Unit: "h3", State: store.UnitPending},
		{Unit: "h4", State: store.UnitMarked, MarkedBy: "alice"},
		{Unit: "h5", State: store.UnitDown, Down: 950, Restarts: 2, Overlap: true},
	}}
	eps := []store.Episode{
		{ID: 1, Alert: "machine_lost:h1", Kind: "machine_lost", Subject: "h1", Opened: 200, Closed: 400, Notified: 210}, // went out: carried partitions
		{ID: 2, Alert: "replicas_out_of_isr", Kind: "replicas_out_of_isr", Opened: 400, Closed: 700},                    // expected, nothing sent
		{ID: 3, Alert: "under_min_isr", Kind: "under_min_isr", Opened: 250, Closed: 390, Notified: 260},
		{ID: 4, Alert: "disk_full:x", Kind: "disk_full", Subject: "x", Opened: 300}, // under a silence
		{ID: 5, Alert: "group_lag:g", Kind: "group_lag", Subject: "g", Opened: 300, Notified: 310},
	}
	sil := []store.Silence{{Cluster: "c", Object: "x", Until: 5000, Created: 100}}
	rp := BuildReport(ReportInput{Op: st.Op, End: 1000, State: st, Expected: []ExpectedAlert{{ID: "replicas_out_of_isr"}}, Episodes: eps, Silences: sil})
	must(t, rp.Duration == 900 && rp.Restarts == 4, "%+v", rp)
	must(t, len(rp.Forgotten) == 1 && rp.Forgotten[0] == "h3" && len(rp.Unseen) == 1 && rp.Unseen[0] == "h4", "%+v %+v", rp.Forgotten, rp.Unseen)
	must(t, len(rp.Expected) == 1 && rp.Expected[0].ID == 2 && len(rp.Silenced) == 1 && rp.Silenced[0].ID == 4 && len(rp.Sent) == 3, "%+v", rp)
	kinds := map[string]int{}
	for _, r := range rp.Risks {
		kinds[r.Kind]++
	}
	must(t, kinds[RiskLossSent] == 1 && kinds[RiskUnderMinISR] == 1 && kinds[RiskOverlap] == 1 && kinds[RiskEarly] == 1, "%v", kinds)
	must(t, rp.NotPreferred > 0, "the leaders of the stopped broker are not back: %d", rp.NotPreferred)
	var prev int64
	for _, e := range rp.Sequence {
		must(t, e.At >= prev, "the sequence is not in time: %+v", rp.Sequence)
		prev = e.At
	}
	must(t, rp.Sequence[0].Kind == SeqDown && rp.Sequence[0].Unit == "h1", "%+v", rp.Sequence)
}

// The report is frozen when the operation ends.
func TestRunnerFreezesTheReportAtTheEnd(t *testing.T) {
	g := newRig(t)
	g.declare(1000, 100_000, "machine")
	g.step()
	g.f.at = 2000
	g.step()
	g.f.at = 3000
	g.f.stop(1, 2)
	g.clk.Set(time.UnixMilli(3000))
	g.step()
	ended, err := g.r.End(context.Background(), g.id, "alice")
	must(t, err == nil && ended, "%v %v", ended, err)
	o := g.op()
	var rp Report
	must(t, json.Unmarshal(o.Report, &rp) == nil && rp.EndedBy == store.OperationEndedByPerson && rp.Restarts == 1 && len(rp.Forgotten) == 3, "%s", o.Report)
}
