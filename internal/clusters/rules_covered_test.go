package clusters

import (
	"testing"

	"koncierge/internal/diag"
	"koncierge/internal/rules"
)

func TestCoveredBySaysWhatExplainsIt(t *testing.T) {
	cases := []struct {
		kind  string
		found []string
		want  string
	}{
		{"broker_lost", []string{"rack_lost", "machine_lost"}, "machine_lost"},
		{"machine_lost", []string{"broker_lost"}, "broker_lost"},
		{"rack_lost", []string{"machine_lost"}, "machine_lost"},
		{"broker_mute", []string{"rack_lost"}, "rack_lost"},
		{"log_dir_offline", []string{"broker_lost"}, "broker_lost"},
		{"disk_full", []string{"machine_lost"}, "machine_lost"},
		{"disk_imbalance", []string{"broker_lost"}, "broker_lost"},
		{"disk_saturation", []string{"disk_full"}, "disk_full"},
		{"partitions_offline", []string{"broker_fenced"}, "broker_fenced"},
		{"under_min_isr", []string{"reassignment"}, "reassignment"},
		{"replicas_out_of_isr", []string{"reassignment", "broker_lost"}, "broker_lost"},
		{"exposed_broker", []string{"reassignment"}, "reassignment"},
		{"exposed_machine", []string{"exposed_broker"}, "exposed_broker"},
		{"exposed_rack", []string{"exposed_machine"}, "exposed_machine"},
		{"growing_lag", []string{"stopped_with_lag"}, "stopped_with_lag"},
		{"group_emptied", []string{"stopped_with_lag"}, "stopped_with_lag"},
		{"group_member_lagging", []string{"group_rebalancing"}, "group_rebalancing"},
		{"quorum_unreadable", []string{"controller_lost"}, "controller_lost"},
		{"host_disk_full", []string{"host_agent_silent"}, "host_agent_silent"},
		{"host_disk_saturation", []string{"host_disk_full"}, "host_disk_full"},
		{"request_threads_saturated", []string{"agent_silent"}, "agent_silent"},
		{"connector_failed", []string{"connect_unreachable"}, "connect_unreachable"},
		{"connector_dlq", []string{"connect_unreachable"}, "connect_unreachable"},
		{"connect_tasks_unassigned", []string{"connect_unreachable"}, "connect_unreachable"},
		{"connect_worker_unusable", []string{"connect_unreachable"}, "connect_unreachable"},
		{"connect_unreachable", []string{"broker_lost"}, ""},
		{"growing_lag", nil, ""},
	}
	for _, c := range cases {
		found := map[string]FleetIssue{}
		for _, k := range c.found {
			found[k] = FleetIssue{}
		}
		if got := coveredBy(c.kind, found); got != c.want {
			t.Errorf("%s with %v: %q, want %q", c.kind, c.found, got, c.want)
		}
	}
	for kind, by := range coveredByKinds {
		for _, k := range append([]string{kind}, by...) {
			if _, ok := rules.LookupShipped(k); !ok {
				t.Errorf("%s is no shipped problem", k)
			}
		}
	}

	r := rigRules(t, ruleAgentsYAML)
	m := &fleetMemo{At: 1, State: StateOK, Issues: []FleetIssue{{Issue: diag.Issue{Kind: "broker_lost", Total: 1}, Class: ClassProblem}}}
	if got := shippedAfter(t, r, m, "under_min_isr"); got.State != ruleCovered || got.CoveredBy != "broker_lost" {
		t.Errorf("route: %+v", got)
	}
}
