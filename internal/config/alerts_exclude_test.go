package config

import (
	"slices"
	"testing"
)

// The kinds that say what to look at, not what broke, are not notified unless the file says otherwise: the leaders away
// from their preferred replica (after ten minutes) are one of them. A list that the file gives, even empty, stands.
func TestAlertsExcludeByDefault(t *testing.T) {
	const clusters = "clusters:\n  - {id: a, sim: small}\n"
	cfg, err := Parse([]byte(clusters))
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"no_reader", "disk_imbalance", "collection_partial", "leaders_not_preferred", "leadership_away", "members_unbalanced", "eager_rebalances", "group_late"} {
		if !slices.Contains(cfg.Alerts.Exclude, kind) {
			t.Errorf("%s is notified by default: %v", kind, cfg.Alerts.Exclude)
		}
	}
	cfg, err = Parse([]byte("alerts:\n  exclude: []\n" + clusters))
	if err != nil || len(cfg.Alerts.Exclude) != 0 {
		t.Errorf("an empty list stands: %v %v", cfg.Alerts.Exclude, err)
	}
}

// A member that lags behind the epoch of its group is a thing to watch, not a notification.
func TestAMemberLaggingIsNotNotifiedByDefault(t *testing.T) {
	cfg, err := Parse([]byte("clusters:\n  - {id: a, sim: small}\n"))
	if err != nil || !slices.Contains(cfg.Alerts.Exclude, "group_member_lagging") {
		t.Errorf("notified by default: %v %v", cfg.Alerts.Exclude, err)
	}
}
