package collector

import (
	"slices"
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/sim"
)

// The preset verdicts has a group for each of the nine verdicts: a collection of it, with the stream of
// the simulator, gives every one of them (criterion 6 of the frame of v16), the stuck one only once the
// window of 5 minutes of its advances has passed.
func TestEveryVerdictComesFromThePresetVerdicts(t *testing.T) {
	r := newRig(t)
	spec, err := sim.Preset("verdicts")
	if err != nil {
		t.Fatal(err)
	}
	r.sim = sim.NewSpec(spec, r.clk)
	r.coll = New(r.cfg, r.sim, r.hist, Options{Clock: r.clk, OffsetStream: r.sim.OffsetStream()})
	verdicts := func() map[string]diag.Verdict {
		a := r.coll.Live()
		in := diag.Input{Topology: r.coll.Latest().Topology, Lags: a.Lags, Rates: a.Rates, Ends: a.Ends, Manual: a.Manual, Activity: a.Activity, Rebalancing: a.Rebalancing}
		return diag.Verdicts(in, r.clk.Now().UnixMilli())
	}

	r.run(12) // three minutes
	if v := verdicts()["commandes-facturation"]; v.Name == diag.VerdictStuck {
		t.Errorf("stuck before its window of 5 minutes: %+v", v)
	}
	r.run(20) // eight minutes
	want := map[string]string{
		"archivage-sessions":    diag.VerdictRetention,
		"commandes-facturation": diag.VerdictStuck,
		"reporting-mensuel":     diag.VerdictStopped,
		"signaux-fraude":        diag.VerdictHotPartition,
		"notifications-push":    diag.VerdictSlow,
		"suivi-livraisons":      diag.VerdictUnsettled,
		"paiements-svc":         diag.VerdictHealthy,
		"referentiel-clients":   diag.VerdictIdle,
		"ancien-chargeur":       diag.VerdictUnknown,
	}
	got := verdicts()
	var seen []string
	for group, name := range want {
		if got[group].Name != name {
			t.Errorf("%s: %q (%+v), want %q", group, got[group].Name, got[group].Proofs, name)
		}
		seen = append(seen, got[group].Name)
	}
	for _, name := range diag.VerdictNames {
		if !slices.Contains(seen, name) {
			t.Errorf("no group of the preset has the verdict %q", name)
		}
	}
	for group, v := range got {
		if len(v.Proofs) == 0 {
			t.Errorf("%s: %q without proof", group, v.Name)
		}
	}
}
