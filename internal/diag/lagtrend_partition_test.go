package diag

import "testing"

// A partition takes the ranking and the thresholds of a group: 105 % and 95 % of what is produced.
func TestPartitionTrendSameThresholdsAsAGroup(t *testing.T) {
	for _, c := range []struct {
		name                        string
		lag                         int64
		read, produced              float64
		known, readUnknown, stopped bool
		trend                       string
		net                         float64
	}{
		{"falls above 105 %", 100, 11, 10, true, false, false, TrendFalling, -1},
		{"stable at 105 %", 100, 10.5, 10, true, false, false, TrendStable, -0.5},
		{"stable at 95 %", 100, 9.5, 10, true, false, false, TrendStable, 0.5},
		{"rises under 95 %", 100, 9, 10, true, false, false, TrendRising, 1},
		{"stopped and produced into rises", 100, 0, 10, true, false, true, TrendRising, 10},
		{"stopped and not produced into is stable", 100, 0, 0, true, false, true, TrendStable, 0},
		{"no reading at all rises", 100, 0, 10, true, false, false, TrendRising, 10},
	} {
		trend, net := PartitionTrend(c.lag, c.read, c.produced, c.known, c.readUnknown, c.stopped)
		if trend != c.trend || net == nil || *net != c.net {
			t.Errorf("%s: trend %q net %v, want %q %v", c.name, trend, net, c.trend, c.net)
		}
	}
}

func TestPartitionTrendNothingWhenNotKnown(t *testing.T) {
	for name, a := range map[string][]any{
		"up to date":                  {int64(0), 5.0, 10.0, true, false, false},
		"production unknown":          {int64(5), 5.0, 0.0, false, false, false},
		"speed unknown":               {int64(5), 0.0, 10.0, true, true, false},
		"stopped, production unknown": {int64(5), 0.0, 0.0, false, false, true},
	} {
		trend, net := PartitionTrend(a[0].(int64), a[1].(float64), a[2].(float64), a[3].(bool), a[4].(bool), a[5].(bool))
		if trend != "" || net != nil {
			t.Errorf("%s: %q %v, want nothing", name, trend, net)
		}
	}
}
