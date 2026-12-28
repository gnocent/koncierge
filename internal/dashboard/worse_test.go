package dashboard

import (
	"slices"
	"testing"
)

func TestWorse(t *testing.T) {
	for want, list := range map[string][]string{"up": worseUp, "down": worseDown} {
		for _, name := range list {
			m, ok := MeasureByName(name)
			if !ok || !m.Series {
				t.Errorf("%s: not a measure of the catalogue with a series", name)
			}
			if got := Worse(name); got != want {
				t.Errorf("%s: %q, want %q", name, got, want)
			}
		}
	}
	for _, name := range worseUp {
		if slices.Contains(worseDown, name) {
			t.Errorf("%s is in both lists", name)
		}
	}
	for _, name := range []string{"topic_rate", "broker_in", "group_read", "no_such_measure"} {
		if got := Worse(name); got != "" {
			t.Errorf("%s: %q, want none", name, got)
		}
	}
}
