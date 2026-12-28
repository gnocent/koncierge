package alerts

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/store"
)

var notPreferred = diag.Issue{ID: "leaders_not_preferred", Kind: diag.KindLeadersNotPreferred, Severity: "warning", Subject: "c"}

// startAgain is a restart of Koncierge: the engine forgets what it held in memory, the database stays.
func (r *rig) startAgain(last int64, long bool) {
	r.e = New(r.cfg, r.st, r.clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	r.e.Restart("c", r.clk.Now().UnixMilli(), last, long)
}

func (r *rig) openedNP(issue diag.Issue) int64 {
	r.tick(issue)
	r.clk.Advance(3 * time.Minute)
	r.tick(issue)
	if r.phases() != "leaders_not_preferred:start" {
		r.t.Fatalf("started: %s", r.phases())
	}
	return r.clk.Now().UnixMilli()
}

// A short restart does not end a problem that the first passes cannot see: it is judged again within ten minutes.
func TestShortRestartKeepsAProblemThatIsJudgedAgain(t *testing.T) {
	r := newRig(t)
	last := r.openedNP(notPreferred)
	r.clk.Advance(time.Minute)
	r.startAgain(last, false)
	r.tick() // not seen yet
	r.clk.Advance(2*time.Minute + time.Second)
	r.tick() // the usual wait is over
	r.clk.Advance(5 * time.Minute)
	r.tick()
	r.clk.Advance(time.Minute)
	r.tick(notPreferred) // seen again within ten minutes
	r.clk.Advance(15 * time.Minute)
	r.tick(notPreferred)
	if got := r.phases(); got != "leaders_not_preferred:start" {
		t.Errorf("an end or a second start was told: %s", got)
	}
}

// Two restarts three minutes apart: the end is not told at the first pass of the second.
func TestTwoRestartsDoNotEndAProblem(t *testing.T) {
	r := newRig(t)
	last := r.openedNP(notPreferred)
	r.clk.Advance(30 * time.Second)
	r.startAgain(last, false)
	r.tick()
	r.clk.Advance(3 * time.Minute)
	r.startAgain(r.clk.Now().UnixMilli()-3*60000, false)
	r.tick()
	r.clk.Advance(30 * time.Second)
	r.tick()
	if got := r.phases(); got != "leaders_not_preferred:start" {
		t.Errorf("a false end: %s", got)
	}
}

// A problem over during a long stop: one end, dated at the last pass that saw it, once it could be judged again.
func TestProblemOverInALongStopEndsUnknownAfterTheTwoRestarts(t *testing.T) {
	r := newRig(t)
	last := r.openedNP(notPreferred)
	r.clk.Advance(8 * time.Hour)
	r.startAgain(last, true)
	r.tick()
	r.clk.Advance(3 * time.Minute) // second restart, the first judged nothing yet
	r.startAgain(r.clk.Now().UnixMilli()-3*60000, false)
	r.tick()
	r.clk.Advance(9 * time.Minute)
	r.tick()
	if got := r.phases(); got != "leaders_not_preferred:start" {
		t.Fatalf("ended before it could be judged again: %s", got)
	}
	r.clk.Advance(4 * time.Minute)
	r.tick()
	if got := r.phases(); got != "leaders_not_preferred:start leaders_not_preferred:end" {
		t.Fatalf("not ended: %s", got)
	}
	eps, err := r.st.EpisodesBetween(r.ctx, []string{"c"}, 0, r.clk.Now().UnixMilli())
	if err != nil || len(eps) != 1 || eps[0].ClosedBy != store.ClosedByEndUnknown || eps[0].Closed != last {
		t.Errorf("episode: %+v %v (last pass %d)", eps, err, last)
	}
}

// A problem over just after a short restart: one end, at the usual date, once the wait and the judging time have passed.
func TestProblemOverAfterAShortRestartEndsAfterTheWait(t *testing.T) {
	r := newRig(t)
	last := r.openedNP(notPreferred)
	r.clk.Advance(time.Minute)
	r.startAgain(last, false)
	r.tick()
	r.clk.Advance(9 * time.Minute)
	r.tick()
	if got := r.phases(); got != "leaders_not_preferred:start" {
		t.Fatalf("ended early: %s", got)
	}
	r.clk.Advance(3 * time.Minute)
	r.tick()
	if got := r.phases(); got != "leaders_not_preferred:start leaders_not_preferred:end" {
		t.Fatalf("not ended: %s", got)
	}
	eps, _ := r.st.EpisodesBetween(r.ctx, []string{"c"}, 0, r.clk.Now().UnixMilli())
	if len(eps) != 1 || eps[0].ClosedBy == store.ClosedByEndUnknown {
		t.Errorf("episode: %+v", eps)
	}
}

// An alert without a root keeps the instant of the last pass that saw it: the link of a root never wipes it.
func TestSeenSurvivesAnAlertWithoutARoot(t *testing.T) {
	r := newRig(t)
	r.tick(notPreferred)
	r.clk.Advance(3 * time.Minute)
	r.tick(notPreferred)
	seen := r.clk.Now().UnixMilli()
	if got := r.alert(notPreferred.ID).Link.Seen; got != seen {
		t.Errorf("seen: %d, want %d", got, seen)
	}
}

// observeUnjudged is a complete pass that cannot judge the kind of the problems it is given.
func (r *rig) observeUnjudged(kind string, issues ...diag.Issue) {
	r.t.Helper()
	if err := r.e.Observe(r.ctx, "c", issues, true, kind); err != nil {
		r.t.Fatal(err)
	}
	r.e.Deliver(r.ctx)
}

func (r *rig) afterLongStop(issue diag.Issue, silence bool) (last int64) {
	r.tick(issue)
	r.clk.Advance(3 * time.Minute)
	r.tick(issue)
	last = r.clk.Now().UnixMilli()
	if silence {
		until := r.clk.Now().Add(100 * 24 * time.Hour).UnixMilli()
		if _, err := r.st.AddSilence(r.ctx, store.Silence{Cluster: "c", Object: "kafka-b", Until: until, Author: "me"}); err != nil {
			r.t.Fatal(err)
		}
	}
	r.clk.Advance(72 * time.Hour)
	r.startAgain(last, true)
	return last
}

// A problem over during a long stop, that the first pass cannot judge: its end is not known, and dated at the last pass that saw it.
func TestLongStopEndOfAnAlertTheFirstPassSkipsIsUnknown(t *testing.T) {
	r := newRig(t)
	last := r.afterLongStop(lost, false)
	r.observeUnjudged(diag.KindMachineLost) // skipped
	r.clk.Advance(10 * time.Minute)
	r.tick()
	r.clk.Advance(10 * time.Minute)
	r.tick()
	eps, err := r.st.EpisodesBetween(r.ctx, []string{"c"}, 0, r.clk.Now().UnixMilli())
	if err != nil || len(eps) != 1 || eps[0].ClosedBy != store.ClosedByEndUnknown || eps[0].Closed != last {
		t.Errorf("episode: %+v %v (last pass %d)", eps, err, last)
	}
}

// Under a silence at the first pass: the same end, dated at the last pass that saw the problem, once the silence is lifted.
func TestLongStopEndUnderASilenceIsUnknown(t *testing.T) {
	r := newRig(t)
	last := r.afterLongStop(lost, true)
	r.tick()
	r.clk.Advance(10 * time.Minute)
	r.tick()
	if err := r.st.LiftSilence(r.ctx, 1); err != nil {
		t.Fatal(err)
	}
	r.clk.Advance(10 * time.Minute)
	r.tick()
	eps, err := r.st.EpisodesBetween(r.ctx, []string{"c"}, 0, r.clk.Now().UnixMilli())
	if err != nil || len(eps) != 1 || eps[0].ClosedBy != store.ClosedByEndUnknown || eps[0].Closed != last {
		t.Errorf("episode: %+v %v (last pass %d)", eps, err, last)
	}
}

// An alert seen again after the start follows the ordinary rule: a known end, at its own time.
func TestLongStopSeenAgainThenOverEndsKnown(t *testing.T) {
	r := newRig(t)
	r.afterLongStop(lost, false)
	r.observeUnjudged(diag.KindMachineLost)
	r.clk.Advance(time.Minute)
	r.tick(lost)
	r.clk.Advance(time.Minute)
	r.tick(lost)
	seen := r.clk.Now().UnixMilli()
	r.clk.Advance(time.Minute)
	r.tick()
	r.clk.Advance(20 * time.Minute)
	r.tick()
	eps, err := r.st.EpisodesBetween(r.ctx, []string{"c"}, 0, r.clk.Now().UnixMilli())
	if err != nil || len(eps) != 1 || eps[0].ClosedBy == store.ClosedByEndUnknown || eps[0].Closed < seen {
		t.Errorf("episode: %+v %v (seen %d)", eps, err, seen)
	}
}
