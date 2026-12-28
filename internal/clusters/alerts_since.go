package clusters

import (
	"strings"

	"koncierge/internal/diag"
	"koncierge/internal/rules"
	"koncierge/internal/store"
)

// problemSince is when the problem behind a live alert began, when it is known to be older than the alert (0 otherwise). The alert
// opens at the first pass that concludes, so a rule created on a problem already there, or a lag that rose before, opens later
// than it began: the live problem says Since, and a threshold says Began (what the tracker and the replay know).
func (c *Cluster) problemSince(a store.Alert) int64 {
	if a.Gone != 0 {
		return 0
	}
	var began int64
	if m := c.fleetNow(); m != nil {
		for _, is := range m.Issues {
			if is.ID == a.ID {
				began = is.Since
				break
			}
		}
	}
	if name, ok := strings.CutPrefix(a.ID, diag.KindRuleCrossed+":"); ok {
		if set := c.rules.Load(); set != nil {
			for _, rule := range set.rules {
				if rule.Name == name {
					b := c.ruleNow(set, rule, c.ruleReplays([]*rules.Rule{rule}, nil)[name]).Began
					if b != 0 && (began == 0 || b < began) {
						began = b
					}
				}
			}
		}
	}
	if began == 0 || began >= a.Since {
		return 0
	}
	return began
}
