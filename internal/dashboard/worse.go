package dashboard

import "slices"

// The measures whose change has a bad direction, in two closed lists: the other measures have none (a rate that rises
// is neither good nor bad).
var (
	worseUp = []string{"group_lag", "group_delay", "group_topic_delay", "topic_readers_lag", "broker_out_of_isr",
		"rack_out_of_isr", "broker_under_replicated_partitions", "broker_offline_partitions", "broker_isr_shrinks",
		"broker_request_queue_size", "broker_produce_failed", "broker_fetch_failed", "broker_disk_ratio",
		"broker_process_cpu", "broker_fd_used_ratio", "host_cpu_busy", "host_memory_used_ratio", "host_fs_used_ratio",
		"host_disk_io_seconds"}
	worseDown = []string{"broker_request_handler_idle", "broker_network_idle"}
)

// Peak is the direction in which the worst value of the measure lies: Worse, and "up" for a measure with no bad
// direction (the highest is the one that stands out).
func Peak(name string) string {
	if w := Worse(name); w != "" {
		return w
	}
	return "up"
}

// Worse is the direction of the measure that is bad: "up", "down", or empty when neither is.
func Worse(name string) string {
	switch {
	case slices.Contains(worseUp, name):
		return "up"
	case slices.Contains(worseDown, name):
		return "down"
	}
	return ""
}
