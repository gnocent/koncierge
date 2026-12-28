package diag

import (
	"fmt"
	"testing"
)

func TestWorstMeasures(t *testing.T) {
	one := func(what string, v float64, low bool) string {
		return fmt.Sprintf(`[{"name":"a","what":%q,"value":%v,"low":%v}]`, what, v, low)
	}
	for _, c := range []struct {
		old, now string
		newWins  bool
	}{
		{one("age", 10, false), one("age", 20, false), true},
		{one("age", 20, false), one("age", 10, false), false},
		{one("margin", 20, true), one("margin", 10, true), true},
		{one("idle", 0.1, true), one("idle", 0.5, true), false},
		{one("full_in", 20, true), one("full_in", 10, true), true},
		{one("until", 20, true), one("until", 30, true), false},
		{one("metric", 5, true), one("metric", 3, true), true}, // a rule with "<"
		{one("unread", 1, false), one("age", 99, false), false},
		{``, one("age", 1, false), true},
		{one("age", 1, false), ``, false},
		{one("age", 1, false), `null`, false},
	} {
		want := c.old
		if c.newWins {
			want = c.now
		}
		if got := string(WorstMeasures([]byte(c.old), []byte(c.now))); got != want {
			t.Errorf("%s then %s: %s", c.old, c.now, got)
		}
	}
}

func TestMeasuredSaysWhenSmallIsWorse(t *testing.T) {
	v := 2.0
	for op, low := range map[string]bool{"<": true, ">": false} {
		got := Measured(Issue{Kind: KindRuleCrossed, Rule: &RuleInfo{Op: op}, Items: []Item{{Name: "a", Reading: &v}}}, Input{}, 0)
		if got[0].Measure.Low != low {
			t.Errorf("%s: %+v", op, got[0].Measure)
		}
	}
}
