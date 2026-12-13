package clusters

import (
	"strings"
	"testing"
	"time"

	"koncierge/internal/collector"
	"koncierge/internal/diag"
)

const ivHour = int64(time.Hour / time.Millisecond)

func ivIssue(id, severity, class string) FleetIssue {
	return FleetIssue{Issue: diag.Issue{ID: id, Kind: id, Severity: severity}, Class: class}
}

func (r *rig) levels(from int64, slots int, width int64) []string {
	r.t.Helper()
	got, err := r.c.hist.IssueLevels(r.ctx, from, from+int64(slots)*width, slots)
	if err != nil {
		r.t.Fatal(err)
	}
	out := make([]string, len(got))
	for i, s := range got {
		out[i] = s.Level
	}
	return out
}

func wantIv(t *testing.T, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("levels %q, want %q", got, want)
	}
}

// A problem opens when it appears, changes of interval with its level and closes when it is gone.
func TestIntervalsAppearChangeDisappear(t *testing.T) {
	r := newRig(t)
	b := r.clk.Now().UnixMilli()
	r.c.syncIntervals(r.ctx, StateOK, nil, b)
	r.c.syncIntervals(r.ctx, StateOK, []FleetIssue{ivIssue("a", diag.Info, ClassProblem)}, b+ivHour)
	r.c.syncIntervals(r.ctx, StateOK, []FleetIssue{ivIssue("a", diag.Info, ClassProblem)}, b+ivHour+ivHour/2) // nothing changes
	r.c.syncIntervals(r.ctx, StateOK, []FleetIssue{ivIssue("a", diag.Severe, ClassProblem)}, b+2*ivHour)
	r.c.syncIntervals(r.ctx, StateOK, []FleetIssue{ivIssue("a", diag.Warn, ClassProblem)}, b+3*ivHour)
	r.c.syncIntervals(r.ctx, StateOK, nil, b+4*ivHour)
	wantIv(t, r.levels(b, 5, ivHour), "", "low", "high", "medium", "")
}

// An upcoming problem and an operation are not problems: nothing is written.
func TestIntervalsRisksAndOperationsAreNotWritten(t *testing.T) {
	r := newRig(t)
	b := r.clk.Now().UnixMilli()
	r.c.syncIntervals(r.ctx, StateOK, []FleetIssue{ivIssue("risk", diag.Severe, ClassRisk), ivIssue("op", diag.Warn, ClassOperation)}, b)
	r.c.syncIntervals(r.ctx, StateOK, nil, b+ivHour)
	wantIv(t, r.levels(b, 2, ivHour), "", "")
	if open, _ := r.c.hist.OpenIssues(r.ctx); len(open) != 0 {
		t.Errorf("open: %v", open)
	}
}

// An unreachable cluster has one interval of its own and no other; the problems come back with the cluster, and a
// cluster being read changes nothing.
func TestIntervalsUnreachableThenBack(t *testing.T) {
	r := newRig(t)
	b := r.clk.Now().UnixMilli()
	a := []FleetIssue{ivIssue("a", diag.Warn, ClassProblem)}
	r.c.syncIntervals(r.ctx, StateOK, a, b)
	r.c.syncIntervals(r.ctx, StateReading, nil, b+ivHour/2)
	r.c.syncIntervals(r.ctx, StateUnreachable, nil, b+ivHour)
	r.c.syncIntervals(r.ctx, StateUnreachable, nil, b+ivHour+ivHour/2)
	r.c.syncIntervals(r.ctx, StateOK, a, b+2*ivHour)
	r.c.syncIntervals(r.ctx, StateOK, nil, b+3*ivHour)
	wantIv(t, r.levels(b, 3, ivHour), "medium", "unreachable", "medium")
}

// What a run left open is closed at the last capture before the start of the next: the stop is not a problem.
func TestIntervalsRestartClosesAtTheLastCaptureKnown(t *testing.T) {
	r := newRig(t)
	b := r.clk.Now().UnixMilli()
	r.c.syncIntervals(r.ctx, StateOK, []FleetIssue{ivIssue("a", diag.Severe, ClassProblem)}, b-ivHour/2)
	r.run(2)
	last, err := r.c.hist.LastReadCapture(r.ctx)
	if err != nil || last == nil || last.TS < b {
		t.Fatalf("capture: %+v %v", last, err)
	}
	r.clk.Advance(3 * time.Hour)
	r.c.ivs = issueTrack{} // the process starts again
	r.c.startedAt = r.clk.Now().UnixMilli()
	r.c.syncIntervals(r.ctx, StateOK, []FleetIssue{ivIssue("b", diag.Info, ClassProblem)}, r.c.startedAt+ivHour/2)
	wantIv(t, r.levels(b-ivHour, 5, ivHour), "high", "", "", "", "low")
	if open, _ := r.c.hist.OpenIssues(r.ctx); len(open) != 1 || open[0].Key != "b" {
		t.Errorf("open: %v", open)
	}
}

// During a replay the light pass writes the intervals by the clock of the cluster and nothing else: no memo of the
// fleet, so no alert fed from it.
func TestIntervalsLightPassOfAReplay(t *testing.T) {
	yaml := strings.Replace(kafka4Rules, "sim: kafka4\n", "sim: kafka4\n    sim_replay: 3h\n    sim_speed: 10\n", 1)
	r := rigRules(t, yaml)
	r.c.coll.CollectTopology(r.ctx)
	r.c.coll.CollectOffsets(r.ctx)
	if !r.c.replaying() {
		t.Fatal("not replaying")
	}
	r.c.startedAt = r.c.clk.Now().UnixMilli()
	healthy := r.c.healthNow()
	b := r.c.clk.Now().UnixMilli()
	step := int64(replayStep / time.Millisecond)
	for i := range 4 {
		if i%2 == 1 {
			r.c.health = func() collector.Health {
				return collector.Health{LastTopologyAt: 1, TopologyError: "refused", LastOffsetsAt: 1}
			}
		} else {
			r.c.health = func() collector.Health { return healthy }
		}
		r.reg.lightPass(r.ctx, r.c)
		r.clk.Advance(time.Minute) // ten minutes of the cluster
	}
	if got := r.c.clk.Now().UnixMilli() - b; got != 4*step {
		t.Fatalf("the clock of the cluster moved %d ms", got)
	}
	r.c.health = func() collector.Health { return healthy }
	r.reg.lightPass(r.ctx, r.c)
	wantIv(t, r.levels(b, 4, step), "high", "unreachable", "high", "unreachable")
	if r.c.fleetNow() != nil {
		t.Errorf("the light pass made the memo of the fleet")
	}
}
