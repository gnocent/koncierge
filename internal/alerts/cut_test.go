package alerts

import (
	"testing"
	"time"

	"koncierge/internal/config"
	"koncierge/internal/diag"
)

var risk = diag.Issue{ID: "retention_risk:orders", Kind: diag.KindRetentionRisk, Severity: diag.Warn, Subject: "orders", Total: 1}

func (r *rig) episodeClosedBy(alert string) (closed int64, by string) {
	r.t.Helper()
	eps, err := r.st.EpisodesBetween(r.ctx, []string{"c"}, 0, r.clk.Now().UnixMilli()+1)
	if err != nil {
		r.t.Fatal(err)
	}
	for _, e := range eps {
		if e.Alert == alert {
			return e.Closed, e.ClosedBy
		}
	}
	r.t.Fatalf("no episode for %s", alert)
	return 0, ""
}

// A problem that is cut in the environment of the cluster opens no alert and sends nothing, and the
// others of the cluster go on; the same problem on a cluster of another environment is told.
func TestAProblemCutInTheEnvironmentOpensNoAlert(t *testing.T) {
	r := newRig(t)
	r.e.SetEnvironments(map[string]string{"c": "development"})
	r.e.SetShipped([]config.ShippedSetting{{Name: "retention_risk", OffIn: []string{"integration", "development"}}})
	r.tick(risk, lost)
	r.clk.Advance(3 * time.Minute)
	r.tick(risk, lost)
	if got := r.phases(); got != "machine_lost:kafka-b:start" {
		t.Errorf("told: %s", got)
	}
	if left, _ := r.st.Alerts(r.ctx, "c"); len(left) != 1 || left[0].Kind != diag.KindMachineLost {
		t.Errorf("alerts: %+v", left)
	}
	// In production the same setting does not cut it.
	r.e.SetEnvironments(map[string]string{"c": "production"})
	r.clk.Advance(3 * time.Minute)
	r.tick(risk, lost)
	r.clk.Advance(3 * time.Minute)
	r.tick(risk, lost)
	if got := r.phases(); got != "machine_lost:kafka-b:start retention_risk:orders:start" {
		t.Errorf("told: %s", got)
	}
}

// Nothing is cut that the settings do not name, and a problem that says Koncierge is blind cannot be.
func TestNothingIsCutByDefaultAndSomeCannotBe(t *testing.T) {
	r := newRig(t)
	r.e.SetEnvironments(map[string]string{"c": "development"})
	if r.e.cutKind("c", diag.KindRetentionRisk) || r.e.cutKind("c", diag.KindMachineLost) {
		t.Error("cut without a setting")
	}
	r.e.SetShipped([]config.ShippedSetting{{Name: "storage_failed", OffIn: []string{"development"}}})
	if r.e.cutKind("c", diag.KindStorageFailed) {
		t.Error("storage_failed is cut")
	}
	// A cluster that declares no environment is "undeclared".
	r.e.SetEnvironments(map[string]string{})
	r.e.SetShipped([]config.ShippedSetting{{Name: "retention_risk", OffIn: []string{"undeclared"}}})
	if !r.e.cutKind("c", diag.KindRetentionRisk) {
		t.Error("an undeclared cluster does not follow undeclared")
	}
}

// A problem that is cut while its alert sounds: the alert goes, its episode closes as cut, and no channel
// hears of it, its end included.
func TestAProblemCutWhileItSoundsIsRetiredWithoutAMessage(t *testing.T) {
	r := newRig(t)
	r.e.SetEnvironments(map[string]string{"c": "production"})
	r.tick(risk)
	r.clk.Advance(3 * time.Minute)
	r.tick(risk)
	if got := r.phases(); got != "retention_risk:orders:start" {
		t.Fatalf("told: %s", got)
	}
	r.e.SetShipped([]config.ShippedSetting{{Name: "retention_risk", OffIn: []string{"production"}}})
	n, err := r.e.Retire(r.ctx, "c")
	if err != nil || n != 1 {
		t.Fatalf("%d %v", n, err)
	}
	r.e.Deliver(r.ctx)
	r.clk.Advance(5 * time.Minute)
	r.tick(risk) // the problem is still there, and cut
	r.clk.Advance(5 * time.Minute)
	r.tick()
	if got := r.phases(); got != "retention_risk:orders:start" {
		t.Errorf("a message after the cut: %s", got)
	}
	if left, _ := r.st.Alerts(r.ctx, "c"); len(left) != 0 {
		t.Errorf("alerts: %+v", left)
	}
	if closed, by := r.episodeClosedBy("retention_risk:orders"); closed == 0 || by != "rule_cut" {
		t.Errorf("episode: closed %d by %q", closed, by)
	}
}

// A cut that a pass of the alerts finds before Retire is called is the same: no end goes out.
func TestAPassOfTheAlertsRetiresWhatIsCutToo(t *testing.T) {
	r := newRig(t)
	r.e.SetEnvironments(map[string]string{"c": "production"})
	r.tick(risk)
	r.clk.Advance(3 * time.Minute)
	r.tick(risk)
	r.e.SetShipped([]config.ShippedSetting{{Name: "retention_risk", OffIn: []string{"production"}}})
	r.clk.Advance(5 * time.Minute)
	r.tick(risk)
	r.clk.Advance(5 * time.Minute)
	r.tick(risk)
	if got := r.phases(); got != "retention_risk:orders:start" {
		t.Errorf("told: %s", got)
	}
	if _, by := r.episodeClosedBy("retention_risk:orders"); by != "rule_cut" {
		t.Errorf("closed by %q", by)
	}
}

// A rule of the operators that is taken out, or cut in the environment of the cluster, while it sounds:
// the alert goes without its end. A rule that is still followed ends as usual.
func TestARuleThatIsNoLongerFollowedIsRetiredWithoutItsEnd(t *testing.T) {
	r := newRig(t)
	followed := true
	r.e.SetRuleFollowed(func(cluster, rule string) bool { return followed || rule != "network-threads-busy" })
	r.tick(crossed)
	if got := r.phases(); got != "rule_crossed:network-threads-busy:start" {
		t.Fatalf("told: %s", got)
	}
	followed = false
	r.clk.Advance(30 * time.Second)
	r.tick() // the rule is gone: no issue, no end
	r.clk.Advance(30 * time.Second)
	r.tick()
	if got := r.phases(); got != "rule_crossed:network-threads-busy:start" {
		t.Errorf("told: %s", got)
	}
	if left, _ := r.st.Alerts(r.ctx, "c"); len(left) != 0 {
		t.Errorf("alerts: %+v", left)
	}
	if closed, by := r.episodeClosedBy("rule_crossed:network-threads-busy"); closed == 0 || by != "rule_cut" {
		t.Errorf("episode: closed %d by %q", closed, by)
	}
	// A rule that is followed ends the usual way.
	followed = true
	r.tick(crossed)
	r.clk.Advance(30 * time.Second)
	r.tick()
	if got := r.phases(); got != "rule_crossed:network-threads-busy:start rule_crossed:network-threads-busy:start rule_crossed:network-threads-busy:end" {
		t.Errorf("told: %s", got)
	}
}

// The window of a hot change: the diagnosis found the rule crossed, the rule was taken out, then the pass of the alerts
// ran with that old diagnosis. Nothing starts for a rule that no longer exists, no alert is left behind, and the
// pass that follows with the rule back announces it as a new one.
func TestARuleTakenOutBetweenTheDiagnosisAndThePassStartsNothing(t *testing.T) {
	r := newRig(t)
	followed := false
	r.e.SetRuleFollowed(func(cluster, rule string) bool { return followed })
	r.tick(crossed)
	r.clk.Advance(30 * time.Second)
	r.tick(crossed)
	if got := r.phases(); got != "" {
		t.Errorf("a start for a rule that is gone: %s", got)
	}
	if left, _ := r.st.Alerts(r.ctx, "c"); len(left) != 0 {
		t.Errorf("alerts: %+v", left)
	}
	followed = true
	r.tick(crossed)
	if got := r.phases(); got != "rule_crossed:network-threads-busy:start" {
		t.Errorf("told: %s", got)
	}
}
