package api

import "testing"

// A change of alerts.notify alone is put in force at once: the version is applied, nothing waits for a restart.
func TestAChangeOfNotifyAloneIsAppliedHot(t *testing.T) {
	h := newHotEnv(t)
	a := h.hotSave("alerts", "alerts:\n  notify:\n    public_url: https://k.example.local\n    channels:\n      - {channel: webhook, min_severity: severe, reminder: 15m}\n", 0, "")
	if a.Applies != "hot" || a.RestartRequired || !a.Confirmed || a.Sections[0].State != "applied" || len(a.Sections[0].Waiting) != 0 {
		t.Fatalf("%+v", a)
	}
	if c := h.called(); len(c) != 1 || !c[0].change.Thresholds {
		t.Errorf("calls: %+v", c)
	}
}
