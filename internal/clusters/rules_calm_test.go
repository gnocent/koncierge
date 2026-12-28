package clusters

import (
	"context"
	"testing"
	"time"

	"koncierge/internal/diag"
	"koncierge/internal/source"
)

// A memo that the pass no longer renews says nothing: not "calm".
func TestAnOldOrFailingPassIsUnknown(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	now := r.c.clk.Now().UnixMilli()
	old := &fleetMemo{At: now - (10 * time.Minute).Milliseconds(), State: StateOK}
	if got := shippedAfter(t, r, old, "broker_lost"); got.State != ruleUnknown {
		t.Errorf("old: %+v", got)
	}
	r.c.failingSince.Store(now)
	if got := shippedAfter(t, r, &fleetMemo{At: now, State: StateOK}, "broker_lost"); got.State != ruleUnknown {
		t.Errorf("failing: %+v", got)
	}
	var out struct {
		Coverage coverageOut `json:"coverage"`
	}
	if status := r.get("/api/v1/clusters/demo/rules?group=g", &out); status != 200 {
		t.Fatalf("rules: %d", status)
	}
	for _, s := range out.Coverage.Shipped {
		if s.State != ruleUnknown {
			t.Errorf("coverage: %+v", s)
		}
	}
}

// Positions that are no longer read judge nothing.
func TestOldPositionsLeaveWhatComesFromThemUnmeasured(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	r.run(1)
	in := diag.Input{Topology: &source.Topology{Groups: []source.Group{{Name: "g", ProtocolType: "consumer"}}}, Lags: []diag.GroupLag{}}
	if got := r.c.judged(context.Background(), in); got["stopped_with_lag"].Unmeasured || got["group_coordinator_lost"].Unmeasured {
		t.Fatalf("fresh: %+v %+v", got["stopped_with_lag"], got["group_coordinator_lost"])
	}
	r.clk.Advance(10 * time.Minute)
	got := r.c.judged(context.Background(), in)
	for _, kind := range positionKinds {
		if j := got[kind]; j != (judgement{}) && !j.Unmeasured {
			t.Errorf("%s: %+v", kind, j)
		}
	}
	if !got["stopped_with_lag"].Unmeasured || got["eager_rebalances"].Unmeasured {
		t.Errorf("stopped %+v, eager %+v", got["stopped_with_lag"], got["eager_rebalances"])
	}
}

// Only the topics whose silence can be counted are watched, and none while the collection is late.
func TestProducerSilentWatchesWhatItCanJudge(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	r.run(1)
	in := diag.Input{Topology: &source.Topology{Topics: []source.Topic{{Name: "t"}, {Name: "u"}}}, SilentAt: 1000,
		Silent: []diag.SilentTopic{{Topic: "t", LastWrite: 900, Silence: 10}, {Topic: "u", LastWrite: 900, Open: true, Silence: 10}}}
	if got := r.c.judged(context.Background(), in)["producer_silent"]; got != (judgement{Watched: 1}) {
		t.Errorf("one judgeable: %+v", got)
	}
	in.Stale = map[int32]source.Stale{1: {}}
	if got := r.c.judged(context.Background(), in)["producer_silent"]; !got.Unmeasured {
		t.Errorf("late: %+v", got)
	}
}
