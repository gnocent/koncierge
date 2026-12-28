package clusters

import (
	"io"
	"log/slog"
	"testing"

	"koncierge/internal/alerts"
	"koncierge/internal/config"
	"koncierge/internal/diag"
)

// A problem that opens no alert here warns nobody: it covers nothing.
func TestOnlyAProblemActiveHereCovers(t *testing.T) {
	r := rigWith(t, ruleAgentsYAML)
	r.reg.SetAlerts(alerts.New(config.Alerts{Exclude: []string{"stopped_with_lag"}}, r.server.Store(), r.clk, slog.New(slog.NewTextHandler(io.Discard, nil))))
	m := &fleetMemo{State: StateOK, Issues: []FleetIssue{{Issue: diag.Issue{Kind: "stopped_with_lag", Total: 1}, Class: ClassProblem}}}
	if got := shippedAfter(t, r, m, "growing_lag"); got.State == ruleCovered {
		t.Errorf("covered by an excluded problem: %+v", got)
	}
}

// For a consumer group, only a cause that names it covers.
func TestAGroupIsCoveredOnlyByWhatNamesIt(t *testing.T) {
	r := rigRules(t, ruleAgentsYAML)
	r.c.fleet.Store(&fleetMemo{At: r.c.clk.Now().UnixMilli(), State: StateOK,
		Judged: map[string]judgement{"growing_lag": {Watched: 2, Unmeasured: true}},
		Issues: []FleetIssue{{Issue: diag.Issue{Kind: "group_stuck", Items: []diag.Item{{Name: "a"}}}, Class: ClassProblem}}})
	for group, want := range map[string]coverShipped{"a": {State: ruleCovered, CoveredBy: "group_stuck"}, "b": {State: ruleUnmeasured}} {
		var out struct {
			Coverage coverageOut `json:"coverage"`
		}
		if status := r.get("/api/v1/clusters/demo/rules?group="+group, &out); status != 200 {
			t.Fatalf("rules: %d", status)
		}
		for _, s := range out.Coverage.Shipped {
			if s.Kind == "growing_lag" && (s.State != want.State || s.CoveredBy != want.CoveredBy) {
				t.Errorf("%s: %+v", group, s)
			}
		}
	}
}
