package clusters

import "testing"

// The thresholds that are constants are served too, so that the screen writes no number of its own.
func TestShippedLimitOfTheConstants(t *testing.T) {
	c := &Cluster{}
	for kind, want := range map[string]ruleLimit{
		"request_threads_saturated": {0.2, "ratio"},
		"disk_imbalance":            {0.2, "ratio"},
		"group_rebalancing":         {5, "count"},
		"leaders_not_preferred":     {600, "s"},
		"group_no_position":         {300, "s"},
		"group_emptied":             {900, "s"},
		"group_member_lagging":      {60, "s"},
		"group_late":                {300, "s"},
		"streams_not_purged":        {86400, "s"},
	} {
		if got := c.shippedLimit(kind); got == nil || *got != want {
			t.Errorf("%s: %+v, want %+v", kind, got, want)
		}
	}
}
