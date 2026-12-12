package config

import "testing"

// The projection of the disks is on by default, for a week ahead; 0 turns the whole
// function off, and a negative number is a mistake.
func TestSaturationDays(t *testing.T) {
	cfg, err := Parse(nil)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Alerts.Saturation() != 7 {
		t.Errorf("default: %d", cfg.Alerts.Saturation())
	}
	if (Alerts{}).Saturation() != 7 {
		t.Error("a configuration built by hand takes the default too")
	}
	for src, want := range map[string]int{"saturation_days: 0": 0, "saturation_days: 3": 3, "saturation_days: 30": 30} {
		cfg, err := Parse([]byte("alerts:\n  " + src + "\n"))
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		if got := cfg.Alerts.Saturation(); got != want {
			t.Errorf("%s: %d", src, got)
		}
	}
	if _, err := Parse([]byte("alerts:\n  saturation_days: -1\n")); err == nil {
		t.Error("a negative delay is refused")
	}
}
