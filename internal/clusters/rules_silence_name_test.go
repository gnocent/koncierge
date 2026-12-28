package clusters

import (
	"testing"

	"koncierge/internal/alerts"
	"koncierge/internal/diag"
	"koncierge/internal/store"
)

// The screen of the rules opens the form of a silence with the name of the object as the view of the rules gives it
// (the first item of a shipped problem, the objects over a shipped threshold): the engine has to recognize it.
func TestASilenceOnTheNameTheRulesViewGivesCoversTheAlert(t *testing.T) {
	r, _ := rigShipped(t, thresholdsYAML)
	eng, _ := r.alerting()
	r.reg.SetAlerts(eng)
	for range 7 {
		r.runAgents(1)
		r.observe(eng)
	}
	// The route serves the thresholds among the shipped rules, with `kind: "threshold"`.
	var out struct {
		Shipped []struct {
			Kind, Name string
			Items      []struct{ Name string }
			StateNow   struct {
				Objects int
				Over    []struct{ Name string }
			} `json:"state_now"`
		}
	}
	if status := r.get("/api/v1/clusters/demo/rules", &out); status != 200 {
		t.Fatal(status)
	}
	rows, err := r.server.Store().Alerts(r.ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	covered := func(a store.Alert, names []string) {
		var silences []store.Silence
		for _, n := range names {
			silences = append(silences, store.Silence{Object: n, Until: r.clk.Now().UnixMilli() + 3_600_000})
		}
		if !alerts.Silenced(silences, a.Kind, a.Subject, a.Items, a.Total) {
			t.Errorf("%s: silences on %q do not cover the items %q", a.ID, names, a.Items)
		}
	}
	thresholds, problems := 0, 0
	for _, sh := range out.Shipped {
		var names []string
		for _, o := range sh.StateNow.Over {
			names = append(names, o.Name)
		}
		for _, it := range sh.Items {
			names = append(names, it.Name)
		}
		for _, a := range rows {
			if sh.Kind == "threshold" {
				if a.Kind == diag.KindRuleCrossed && a.Subject == sh.Name && sh.StateNow.Objects == len(names) {
					thresholds++
					covered(a, names)
				}
			} else if a.Kind == sh.Kind && len(names) > 0 && a.Total == len(a.Items) && a.Total <= len(names) {
				problems++
				covered(a, names)
			}
		}
	}
	t.Logf("%d thresholds, %d problems", thresholds, problems)
	if thresholds == 0 || problems == 0 {
		t.Errorf("nothing proven: %d thresholds, %d problems", thresholds, problems)
	}
}
