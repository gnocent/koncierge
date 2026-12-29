package diag

import (
	"testing"

	"koncierge/internal/rules"
	"koncierge/internal/source"
)

// Every kind of problem either measures its objects or is declared here as having no figure.
func TestMeasureOfEveryKind(t *testing.T) {
	const now = 1_000_000_000
	f := func(v float64) *float64 { return &v }
	in := Input{
		Topology: &source.Topology{
			Brokers: []source.Broker{{ID: 1, Host: "a", Rack: "r1"}},
			Topics:  []source.Topic{{Name: "o", MinISR: 1, Partitions: []source.Partition{{Replicas: []int32{1}}, {ID: 1, Replicas: []int32{1}}}}},
		},
		Lags: []GroupLag{{Group: "o", Lag: 9, Behind: &Behind{Est: 60_000}, Retention: 100_000}},
	}
	it := Item{Name: "o", Value: 50, Reading: f(2.5), Latest: now + 3000, NotAfter: now + 5000}
	want := map[string]Measure{
		"growing_lag":               {What: "age", Value: 60, Unit: "s"},
		"group_late":                {What: "age", Value: 60, Unit: "s"},
		"stopped_with_lag":          {What: "unread", Value: 50, Unit: "messages"},
		"group_stuck":               {What: "unread", Value: 50, Unit: "messages"},
		"retention_risk":            {What: "margin", Value: 40, Unit: "s"},
		"disk_full":                 {What: "used", Value: 0.5, Unit: "ratio"},
		"host_disk_full":            {What: "used", Value: 0.5, Unit: "ratio"},
		"disk_imbalance":            {What: "used", Value: 0.5, Unit: "ratio"},
		"disk_saturation":           {What: "full_in", Value: 180000, Unit: "s"},
		"host_disk_saturation":      {What: "full_in", Value: 180000, Unit: "s"},
		"request_threads_saturated": {What: "idle", Value: 0.5, Unit: "ratio"},
		"network_threads_saturated": {What: "idle", Value: 0.5, Unit: "ratio"},
		"partitions_offline":        {What: "partitions", Value: 50, Unit: "partitions"},
		"under_min_isr":             {What: "partitions", Value: 50, Unit: "partitions"},
		"replicas_out_of_isr":       {What: "partitions", Value: 2, Unit: "partitions"},
		"leaders_not_preferred":     {What: "partitions", Value: 50, Unit: "partitions"},
		"exposed_broker":            {What: "partitions", Value: 2, Unit: "partitions"},
		"exposed_machine":           {What: "partitions", Value: 2, Unit: "partitions"},
		"exposed_rack":              {What: "partitions", Value: 2, Unit: "partitions"},
		"producer_silent":           {What: "silent_for", Value: 0.05, Unit: "s"},
		"future_timestamp":          {What: "ahead", Value: 3, Unit: "s"},
		"cert_expiring":             {What: "until", Value: now + 5000, Unit: "ms"},
		"group_rebalancing":         {What: "restarts", Value: 50, Unit: "restarts"},
		"group_member_lagging":      {What: "members", Value: 50, Unit: "members"},
		"group_no_position":         {What: "topics", Value: 50, Unit: "topics"},
		"members_unbalanced":        {What: "factor", Value: 2.5, Unit: "ratio"},
		KindRuleCrossed:             {What: "metric", Value: 2.5, Unit: "bytes", Metric: "topic.bytes"},
	}
	none := map[string]bool{}
	for _, k := range []string{"broker_lost", "machine_lost", "rack_lost", "broker_mute", "broker_fenced", "controller_lost", "controllers_active",
		"agent_silent", "host_agent_silent", "reading_incomplete", "reassignment", "log_dir_offline", "group_emptied", "group_coordinator_lost",
		"eager_rebalances", "no_reader", "move_paused", "replay_paused", "brokers_versions_mixed", "leadership_away", "connector_failed",
		"connect_unreachable", "registry_unreachable", "connector_dlq", "connect_worker_unusable", "connect_tasks_unassigned",
		"streams_single_copy", "streams_not_compacted", "streams_not_purged", "collection_partial", "quorum_unreadable",
		"metadata_log_unreadable", "collection_failed", "storage_failed", "cluster_changed"} {
		none[k] = true
	}
	kinds := []string{KindRuleCrossed}
	for _, s := range rules.ShippedCatalog() {
		kinds = append(kinds, s.Name)
	}
	for _, k := range kinds {
		iss := Issue{Kind: k, Items: []Item{it}, Focus: Focus{Brokers: []int32{1}}, Rule: &RuleInfo{Metric: "topic.bytes", Unit: "bytes"}}
		got := Measured(iss, in, now)[0].Measure
		w, ok := want[k]
		switch {
		case ok && (got == nil || *got != w):
			t.Errorf("%s: %+v, want %+v", k, got, w)
		case !ok && !none[k]:
			t.Errorf("%s: neither measured nor declared without a figure", k)
		case !ok && got != nil:
			t.Errorf("%s: declared without a figure, has %+v", k, got)
		}
		if iss.Items[0].Measure != nil {
			t.Fatalf("%s: the items of the problem were written to", k)
		}
	}

	// Caught already: the partitions erased. Without a delay nor a date, nothing.
	risk := Issue{Kind: KindRetentionRisk, Items: []Item{{Name: "o", Overrun: 2}, {Name: "unknown"}}}
	got := Measured(risk, in, now)
	if got[0].Measure == nil || *got[0].Measure != (Measure{What: "erased", Value: 2, Unit: "partitions"}) || got[1].Measure != nil {
		t.Errorf("retention_risk: %+v %+v", got[0].Measure, got[1].Measure)
	}
}

// Beyond the groups whose deadline is projected, the measure says what RetentionLeft says: erased when a position is
// lost, nothing when an age is not known, never the margin of another topic.
func TestRetentionMeasureReadsRetentionLeft(t *testing.T) {
	old := &Behind{Est: 60_000}
	in := Input{Lags: []GroupLag{
		{Group: "lost", Topic: "a", Lag: 9, Lost: true, Retention: 100_000},
		{Group: "lost", Topic: "b", Lag: 9, Behind: old, Retention: 100_000},
		{Group: "unaged", Topic: "a", Lag: 9, Retention: 100_000},
		{Group: "unaged", Topic: "b", Lag: 9, Behind: old, Retention: 100_000},
	}}
	got := Measured(Issue{Kind: KindRetentionRisk, Items: []Item{{Name: "lost"}, {Name: "unaged"}}}, in, 0)
	if got[0].Measure == nil || *got[0].Measure != (Measure{What: "erased", Value: 1, Unit: "topics"}) {
		t.Errorf("lost: %+v", got[0].Measure)
	}
	if got[1].Measure != nil {
		t.Errorf("age unknown: %+v", got[1].Measure)
	}
}

// Two late copies of one partition are one partition.
func TestOutOfISRCountsDistinctPartitions(t *testing.T) {
	parts := []source.Partition{{Replicas: []int32{1, 2, 3}, ISR: []int32{1}}, {ID: 1, Replicas: []int32{1, 2, 3}, ISR: []int32{1, 2, 3}}}
	in := Input{Topology: &source.Topology{Topics: []source.Topic{{Name: "o", Partitions: parts}}}}
	got := Measured(Issue{Kind: KindOutOfISR, Focus: Focus{Brokers: []int32{2, 3}}, Items: []Item{{Name: "o", Value: 2}}}, in, 0)
	if got[0].Measure == nil || *got[0].Measure != (Measure{What: "partitions", Value: 1, Unit: "partitions"}) {
		t.Errorf("%+v", got[0].Measure)
	}
}

// A rebalancing group is measured in restarts; when only the length of a rebalance raised the problem, the figure is that length.
func TestARebalancingGroupIsMeasuredInRestartsOrByItsDuration(t *testing.T) {
	iss := Issue{Kind: KindRebalancing, Items: []Item{{Name: "long", Value: 1, LongestMs: 600_000}, {Name: "many", Value: 6, LongestMs: 600_000}}}
	got := Measured(iss, Input{}, 1_000_000_000)
	if m := got[0].Measure; m == nil || m.What != "duration" || m.Value != 600 || m.Unit != "s" {
		t.Errorf("by its length: %+v", m)
	}
	if m := got[1].Measure; m == nil || m.What != "restarts" || m.Value != 6 || m.Unit != "restarts" {
		t.Errorf("by its restarts: %+v", m)
	}
}
