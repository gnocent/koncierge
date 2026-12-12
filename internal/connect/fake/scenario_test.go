package fake

import (
	"strings"
	"testing"
	"time"
)

// The scenario ends where Demo is: a server that starts after it finds no difference.
func TestTheScenarioEndsInTheStateOfDemo(t *testing.T) {
	for _, now := range []time.Time{
		time.Date(2026, 11, 27, 12, 30, 0, 0, time.UTC), // a Friday
		time.Date(2026, 11, 30, 4, 10, 0, 0, time.UTC),  // a Monday before its failures
		time.Date(2026, 12, 2, 23, 50, 0, 0, time.UTC),
	} {
		steps, legacy := Scenario(now)
		if len(steps) < 10 || len(legacy) != 2 {
			t.Fatalf("%s: %d steps, %d legacy", now, len(steps), len(legacy))
		}
		c := Initial()
		var last time.Time
		for _, s := range steps {
			if s.At.Before(last) || s.At.After(now) {
				t.Fatalf("%s: the step at %s is out of order or in the future", now, s.At)
			}
			last = s.At
			if s.Do != nil {
				s.Do(c)
			}
		}
		if got, want := c.Dump(), Demo().Dump(); got != want {
			g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
			for i := range min(len(g), len(w)) {
				if g[i] != w[i] {
					t.Errorf("%s: the scenario ends elsewhere than Demo, line %d:\n%s\nwant\n%s", now, i, g[i], w[i])
					break
				}
			}
		}
	}
}
