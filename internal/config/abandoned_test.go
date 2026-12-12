package config

import "testing"

// A group that nobody reads and that stands still for 3 days is set aside by default; 0 never does, and a
// negative number is a mistake.
func TestAbandonedDays(t *testing.T) {
	cfg, err := Parse(nil)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Alerts.Abandoned() != 3 || (Alerts{}).Abandoned() != 3 {
		t.Errorf("default: %d", cfg.Alerts.Abandoned())
	}
	for src, want := range map[string]int{"abandoned_days: 0": 0, "abandoned_days: 1": 1, "abandoned_days: 30": 30} {
		cfg, err := Parse([]byte("alerts:\n  " + src + "\n"))
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		if got := cfg.Alerts.Abandoned(); got != want {
			t.Errorf("%s: %d", src, got)
		}
	}
	if _, err := Parse([]byte("alerts:\n  abandoned_days: -1\n")); err == nil {
		t.Error("a negative delay is refused")
	}
}
