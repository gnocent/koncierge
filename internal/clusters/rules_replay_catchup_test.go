package clusters

import (
	"strings"
	"testing"
	"time"
)

// A simulated cluster that still plays its past has only part of its series: a replay of a rule made
// then would be served for 30 minutes as if it were the whole history. Nothing is replayed (the rules
// say pending) until the cluster has caught up with the clock; the first replay after that is the one
// that is kept.
func TestARuleIsNotReplayedWhileTheSimulatedClusterPlaysItsPast(t *testing.T) {
	yaml := strings.Replace(kafka4Rules, "sim: kafka4\n", "sim: kafka4\n    sim_replay: 1h\n    sim_speed: 10\n", 1)
	r := rigRules(t, yaml)
	collect := func() {
		r.c.coll.CollectTopology(r.ctx)
		r.c.coll.CollectOffsets(r.ctx)
		r.c.coll.Flush(r.ctx)
	}
	collect()
	for range 2 {
		got := r.rulesNow()["chute-production"].Replay
		if got == nil || got.State != replayPending {
			t.Fatalf("while the cluster replays its past: %+v", got)
		}
		time.Sleep(300 * time.Millisecond)
	}
	if n := r.c.replay.runs.Load(); n != 0 {
		t.Fatalf("%d computations while the cluster replays its past, want none", n)
	}

	// 1 h to replay at ten times the speed: it has caught up after 7 minutes.
	r.clk.Advance(10 * time.Minute)
	collect()
	got := r.replayed()["chute-production"].Replay
	if got.State != replayOK {
		t.Fatalf("after the replay: %+v", got)
	}
	if n := r.c.replay.runs.Load(); n < 1 {
		t.Errorf("no computation after the replay")
	}
}
