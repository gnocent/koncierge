package clusters

// lostDomains are the problems that say a broker, a host or a rack is gone: they explain what they take with them,
// which the diagnosis then does not say a second time.
var lostDomains = []string{"broker_lost", "machine_lost", "rack_lost"}

// coveredByKinds says, for a shipped problem, which others explain the same fact, the first to say it first. While
// one of them is found, the problem is absent from the diagnosis without anything being well.
var coveredByKinds = func() map[string][]string {
	with := func(more ...string) []string { return append(append([]string{}, lostDomains...), more...) }
	out := map[string][]string{
		"broker_lost":               {"machine_lost", "rack_lost"},
		"machine_lost":              {"broker_lost", "rack_lost"},
		"rack_lost":                 {"broker_lost", "machine_lost"},
		"broker_mute":               with(),
		"log_dir_offline":           with(),
		"disk_full":                 with(),
		"disk_imbalance":            with(),
		"disk_saturation":           with("disk_full"),
		"partitions_offline":        with("broker_fenced", "reassignment"),
		"under_min_isr":             with("broker_fenced", "reassignment"),
		"replicas_out_of_isr":       with("broker_fenced", "reassignment"),
		"exposed_broker":            {"reassignment"},
		"exposed_machine":           {"exposed_broker", "reassignment"},
		"exposed_rack":              {"exposed_broker", "exposed_machine", "reassignment"},
		"growing_lag":               {"group_stuck", "stopped_with_lag"},
		"group_emptied":             {"stopped_with_lag"},
		"group_member_lagging":      {"group_rebalancing"},
		"quorum_unreadable":         {"controller_lost"},
		"host_disk_full":            {"host_agent_silent"},
		"host_disk_saturation":      {"host_disk_full", "host_agent_silent"},
		"request_threads_saturated": {"agent_silent"},
		"network_threads_saturated": {"agent_silent"},
	}
	for _, kind := range []string{"connector_failed", "connector_dlq", "connect_tasks_unassigned", "connect_worker_unusable"} {
		out[kind] = []string{"connect_unreachable"}
	}
	return out
}()

// coveredBy is the problem found by the last pass that explains why kind is not, "" when none does.
func coveredBy(kind string, found map[string]FleetIssue) string {
	for _, k := range coveredByKinds[kind] {
		if _, ok := found[k]; ok {
			return k
		}
	}
	return ""
}
