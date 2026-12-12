package diag

import (
	"testing"
	"time"

	"koncierge/internal/source"
)

func emptiedKinds(in Input) *Issue {
	for _, iss := range Issues(in) {
		if iss.Kind == KindGroupEmptied {
			return &iss
		}
	}
	return nil
}

func emptiedInput(groups []source.Group, seen map[string]GroupSeen, lags ...GroupLag) Input {
	now := int64(1_800_000_000_000)
	return Input{Topology: &source.Topology{At: now, Brokers: []source.Broker{{ID: 1}}, Groups: groups}, Seen: seen, SeenAt: now, Lags: lags}
}

func emptiedAgo(d time.Duration) int64 { return 1_800_000_000_000 - d.Milliseconds() }

func TestGroupEmptiedFollowsTheLastMemberAndTheLastCommit(t *testing.T) {
	empty := func(name, typ string) source.Group { return source.Group{Name: name, State: "Empty", Type: typ} }
	groups := []source.Group{
		empty("by-batch", "classic"), // seen 30 h ago: runs by batches, not emptied
		empty("emptied", "classic"),  // member 20 min ago, commit 21 min ago
		empty("just-now", "classic"), // member 5 min ago: not yet
		empty("lagging", "consumer"),
		empty("shared", "share"),
		empty("no-commit", "classic"),
		{Name: "running", State: "Stable", Type: "classic", Members: []source.Member{{ID: "m"}}},
		{Name: "unknown", State: "Empty", Type: "classic", Undescribed: true},
		empty("by-protocol", "consumer"),
	}
	seen := map[string]GroupSeen{
		"by-batch":    {Member: emptiedAgo(30 * time.Hour), Commit: emptiedAgo(30 * time.Hour)},
		"emptied":     {Member: emptiedAgo(20 * time.Minute), Commit: emptiedAgo(21 * time.Minute)},
		"just-now":    {Member: emptiedAgo(5 * time.Minute), Commit: emptiedAgo(6 * time.Minute)},
		"lagging":     {Member: emptiedAgo(time.Hour), Commit: emptiedAgo(time.Hour)},
		"shared":      {Member: emptiedAgo(time.Hour), Commit: emptiedAgo(time.Hour)},
		"no-commit":   {Member: emptiedAgo(time.Hour)},
		"running":     {Member: emptiedAgo(time.Minute), Commit: emptiedAgo(time.Minute)},
		"unknown":     {Member: emptiedAgo(time.Hour), Commit: emptiedAgo(time.Hour)},
		"by-protocol": {Member: emptiedAgo(2 * time.Hour), Commit: emptiedAgo(3 * time.Hour)},
	}
	lags := []GroupLag{{Group: "lagging", Topic: "t", Lag: 40}, {Group: "emptied", Topic: "t", Lag: 0}}
	iss := emptiedKinds(emptiedInput(groups, seen, lags...))
	if iss == nil || iss.Severity != Warn || iss.Total != 2 {
		t.Fatalf("%+v", iss)
	}
	got := []string{iss.Items[0].Name, iss.Items[1].Name}
	if got[0] != "by-protocol" || got[1] != "emptied" {
		t.Errorf("groups %v", got)
	}
	if iss.Items[1].Since != emptiedAgo(20*time.Minute) {
		t.Errorf("since %d", iss.Items[1].Since)
	}
	// The group that lags is stopped_with_lag, and only that.
	var stopped bool
	for _, i := range Issues(emptiedInput(groups, seen, lags...)) {
		if i.Kind == KindStoppedWithLag && len(i.Items) == 1 && i.Items[0].Name == "lagging" {
			stopped = true
		}
	}
	if !stopped {
		t.Error("lagging is not stopped_with_lag")
	}
	// Nothing known of the groups (a date in the past, or no reading): no problem.
	if emptiedKinds(emptiedInput(groups, nil, lags...)) != nil {
		t.Error("a problem without what was seen")
	}
}
