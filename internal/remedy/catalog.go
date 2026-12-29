// Package remedy is the catalog of what a reader does about each kind of problem that Koncierge recognises: what to check,
// how to put the risk aside now, how to fix it for good. The sentences are in the interface (remedies.ts), keyed by Entry.Code;
// here is only what the server needs: the layer, the gesture that Koncierge knows how to prepare, the screen to link to.
package remedy

import "slices"

// Layers of an entry.
const (
	LayerCheck      = "check"      // what to look at to confirm
	LayerWorkaround = "workaround" // what puts the risk aside now
	LayerFix        = "fix"        // what fixes it for good
)

// Entry is one thing to do about a kind of problem.
type Entry struct {
	Code    string `json:"code"`              // "<kind>.<what>", the key of its text
	Layer   string `json:"layer"`             // check, workaround, fix
	Gesture string `json:"gesture,omitempty"` // an action kind that Koncierge prepares, "" for none
	Link    string `json:"link,omitempty"`    // a screen (topic, group, crossing, broker, cluster, flow, events, moves, replays, connect, rules, health, rights) or an address
	Outside bool   `json:"outside,omitempty"` // done outside Koncierge: written, no button
}

// Gestures that Koncierge prepares, by kind of action (the actions that exist: clusters/actions.go).
const (
	GestureTopicConfig = "topic.config"
	GestureSkip        = "offsets.skip"
	GesturePartitions  = "topic.partitions"
	GestureGroupDelete = "group.delete"
	GestureLeaders     = "placement.leaders"
	GestureUndo        = "placement.undo"
	GestureReplication = "placement.replication"
	GestureRebalance   = "placement.rebalance"
	GestureDrain       = "placement.drain"
	GestureACLCreate   = "acl.create"
	linkRestartFailed  = "connect?gesture=restart_failed"
)

// Screens a link may name.
var Screens = []string{"topic", "group", "crossing", "broker", "cluster", "flow", "events", "moves", "replays", "connect", "rules", "health", "rights"}

func chk(kind, what, link string) Entry {
	return Entry{Code: kind + "." + what, Layer: LayerCheck, Link: link}
}
func wk(kind, what, gesture, link string) Entry {
	return Entry{Code: kind + "." + what, Layer: LayerWorkaround, Gesture: gesture, Link: link}
}
func fx(kind, what, gesture, link string) Entry {
	return Entry{Code: kind + "." + what, Layer: LayerFix, Gesture: gesture, Link: link}
}
func out(kind, what, layer string) Entry {
	return Entry{Code: kind + "." + what, Layer: layer, Outside: true}
}

// text is an entry that only tells, with a link to the screen of the object when there is one.
func txt(kind, what, layer, link string) Entry {
	return Entry{Code: kind + "." + what, Layer: layer, Link: link}
}

var catalog = map[string][]Entry{
	// Consumers.
	"retention_risk": {chk("retention_risk", "crossing", "crossing"), chk("retention_risk", "flow", "flow"),
		wk("retention_risk", "extend", GestureTopicConfig, "topic"), out("retention_risk", "reinforce", LayerWorkaround),
		txt("retention_risk", "why", LayerFix, "group"), fx("retention_risk", "skip", GestureSkip, "crossing")},
	"group_stuck": {chk("group_stuck", "crossing", "crossing"), chk("group_stuck", "members", "group"),
		wk("group_stuck", "skip", GestureSkip, "crossing"), out("group_stuck", "consumer", LayerFix)},
	"growing_lag": {chk("growing_lag", "slope", "group"), chk("growing_lag", "flow", "flow"),
		wk("growing_lag", "partitions", GesturePartitions, "topic"), out("growing_lag", "consumer", LayerFix)},
	"group_late": {chk("group_late", "age", "group"), chk("group_late", "flow", "flow"),
		out("group_late", "consumer", LayerFix)},
	"stopped_with_lag": {chk("stopped_with_lag", "verdict", "crossing"), chk("stopped_with_lag", "member", "group"),
		wk("stopped_with_lag", "delete", GestureGroupDelete, "group"), out("stopped_with_lag", "restart", LayerFix)},
	"group_no_position": {chk("group_no_position", "members", "group"), txt("group_no_position", "fix", LayerFix, "group")},
	"group_rebalancing": {chk("group_rebalancing", "rebalances", "group"), out("group_rebalancing", "static", LayerWorkaround),
		txt("group_rebalancing", "fix", LayerFix, "group")},
	"group_member_lagging": {chk("group_member_lagging", "member", "group"), txt("group_member_lagging", "fix", LayerFix, "group")},
	"group_emptied":        {chk("group_emptied", "member", "group"), txt("group_emptied", "fix", LayerFix, "group")},
	"group_coordinator_lost": {chk("group_coordinator_lost", "brokers", "broker"), chk("group_coordinator_lost", "offsets", "cluster"),
		out("group_coordinator_lost", "restart", LayerWorkaround), out("group_coordinator_lost", "replication", LayerFix)},
	"members_unbalanced": {chk("members_unbalanced", "members", "group"), wk("members_unbalanced", "partitions", GesturePartitions, "topic"),
		out("members_unbalanced", "assignor", LayerFix)},
	"eager_rebalances": {chk("eager_rebalances", "rebalances", "group"), out("eager_rebalances", "cooperative", LayerFix)},
	// Streams.
	"streams_single_copy":   {chk("streams_single_copy", "copies", "topic"), fx("streams_single_copy", "replication", GestureReplication, "topic")},
	"streams_not_compacted": {chk("streams_not_compacted", "topic", "topic"), out("streams_not_compacted", "policy", LayerFix)},
	"streams_not_purged":    {chk("streams_not_purged", "group", "group"), chk("streams_not_purged", "rights", "rights")},
	// Topics.
	"future_timestamp": {chk("future_timestamp", "partitions", "topic"), wk("future_timestamp", "limit", GestureTopicConfig, "topic"),
		txt("future_timestamp", "purge", LayerFix, "topic"), out("future_timestamp", "producer", LayerFix)},
	// Replication.
	"leaders_not_preferred": {chk("leaders_not_preferred", "brokers", "cluster"), fx("leaders_not_preferred", "elect", GestureLeaders, "cluster")},
	"leadership_away": {chk("leadership_away", "held", "cluster"), fx("leadership_away", "elect", GestureLeaders, "cluster"),
		wk("leadership_away", "back", GestureUndo, "cluster")},
	"exposed_broker":  {chk("exposed_broker", "topics", "topic"), fx("exposed_broker", "replication", GestureReplication, "topic")},
	"exposed_machine": {chk("exposed_machine", "map", "cluster"), fx("exposed_machine", "rebalance", GestureRebalance, "cluster")},
	"exposed_rack":    {chk("exposed_rack", "map", "cluster"), fx("exposed_rack", "rebalance", GestureRebalance, "cluster")},
	"partitions_offline": {chk("partitions_offline", "replicas", "topic"), txt("partitions_offline", "minisr", LayerWorkaround, ""),
		fx("partitions_offline", "brokers", "", "broker")},
	"under_min_isr": {chk("under_min_isr", "replicas", "topic"), txt("under_min_isr", "minisr", LayerWorkaround, ""),
		fx("under_min_isr", "brokers", "", "broker")},
	"replicas_out_of_isr": {chk("replicas_out_of_isr", "broker", "broker"), txt("replicas_out_of_isr", "fix", LayerFix, "broker")},
	"reading_incomplete":  {chk("reading_incomplete", "broker", "broker"), txt("reading_incomplete", "fix", LayerFix, "broker")},
	"reassignment":        {txt("reassignment", "moves", LayerFix, "moves")},
	// Disks.
	"disk_full": {chk("disk_full", "largest", "broker"), wk("disk_full", "retention", GestureTopicConfig, "topic"),
		wk("disk_full", "drain", GestureDrain, "broker"), out("disk_full", "add", LayerFix)},
	"disk_saturation": {chk("disk_saturation", "largest", "broker"), wk("disk_saturation", "retention", GestureTopicConfig, "topic"),
		wk("disk_saturation", "drain", GestureDrain, "broker"), out("disk_saturation", "add", LayerFix)},
	"disk_imbalance":       {chk("disk_imbalance", "disks", "cluster"), fx("disk_imbalance", "rebalance", GestureRebalance, "cluster")},
	"host_disk_full":       {chk("host_disk_full", "machine", "cluster"), out("host_disk_full", "free", LayerFix)},
	"host_disk_saturation": {chk("host_disk_saturation", "machine", "cluster"), out("host_disk_saturation", "free", LayerFix)},
	"log_dir_offline":      {chk("log_dir_offline", "dirs", "broker"), out("log_dir_offline", "repair", LayerFix)},
	// Brokers.
	"broker_lost":               {chk("broker_lost", "broker", "broker"), txt("broker_lost", "fix", LayerFix, "broker")},
	"machine_lost":              {chk("machine_lost", "machine", "cluster"), txt("machine_lost", "fix", LayerFix, "cluster")},
	"rack_lost":                 {chk("rack_lost", "rack", "cluster"), txt("rack_lost", "fix", LayerFix, "cluster")},
	"broker_fenced":             {chk("broker_fenced", "broker", "broker"), txt("broker_fenced", "fix", LayerFix, "broker")},
	"broker_mute":               {chk("broker_mute", "broker", "broker"), txt("broker_mute", "fix", LayerFix, "broker")},
	"controller_lost":           {chk("controller_lost", "quorum", "health"), txt("controller_lost", "fix", LayerFix, "health")},
	"controllers_active":        {chk("controllers_active", "quorum", "health"), txt("controllers_active", "fix", LayerFix, "health")},
	"request_threads_saturated": {chk("request_threads_saturated", "broker", "broker"), txt("request_threads_saturated", "fix", LayerFix, "broker")},
	"network_threads_saturated": {chk("network_threads_saturated", "broker", "broker"), txt("network_threads_saturated", "fix", LayerFix, "broker")},
	"agent_silent":              {chk("agent_silent", "broker", "broker"), txt("agent_silent", "fix", LayerFix, "health")},
	"host_agent_silent":         {chk("host_agent_silent", "machine", "cluster"), txt("host_agent_silent", "fix", LayerFix, "health")},
	// Topics.
	"no_reader":       {chk("no_reader", "flow", "flow"), txt("no_reader", "fix", LayerFix, "topic")},
	"producer_silent": {chk("producer_silent", "flow", "flow"), txt("producer_silent", "fix", LayerFix, "topic")},
	// Operations.
	"move_paused":   {chk("move_paused", "reason", "moves"), txt("move_paused", "fix", LayerFix, "moves")},
	"replay_paused": {chk("replay_paused", "reason", "replays"), txt("replay_paused", "fix", LayerFix, "replays")},
	// Ecosystem.
	"connector_failed":         {chk("connector_failed", "trace", "connect"), fx("connector_failed", "restart", "", linkRestartFailed)},
	"connector_dlq":            {chk("connector_dlq", "queue", "connect"), txt("connector_dlq", "fix", LayerFix, "connect")},
	"connect_worker_unusable":  {chk("connect_worker_unusable", "workers", "connect"), txt("connect_worker_unusable", "fix", LayerFix, "connect")},
	"connect_tasks_unassigned": {chk("connect_tasks_unassigned", "tasks", "connect"), txt("connect_tasks_unassigned", "fix", LayerFix, "connect")},
	"connect_unreachable":      {chk("connect_unreachable", "health", "health"), txt("connect_unreachable", "fix", LayerFix, "health")},
	"registry_unreachable":     {chk("registry_unreachable", "health", "health"), txt("registry_unreachable", "fix", LayerFix, "health")},
	// Collection and Koncierge.
	"collection_partial":      {chk("collection_partial", "rights", "rights"), fx("collection_partial", "acl", GestureACLCreate, "rights")},
	"collection_failed":       {chk("collection_failed", "health", "health"), txt("collection_failed", "fix", LayerFix, "health")},
	"storage_failed":          {chk("storage_failed", "health", "health"), txt("storage_failed", "fix", LayerFix, "health")},
	"cluster_changed":         {chk("cluster_changed", "health", "health"), txt("cluster_changed", "fix", LayerFix, "health")},
	"quorum_unreadable":       {chk("quorum_unreadable", "rights", "rights"), txt("quorum_unreadable", "fix", LayerFix, "health")},
	"metadata_log_unreadable": {chk("metadata_log_unreadable", "rights", "rights"), txt("metadata_log_unreadable", "fix", LayerFix, "health")},
	"cert_expiring":           {chk("cert_expiring", "health", "health"), out("cert_expiring", "renew", LayerFix)},
	// Versions of the brokers.
	"brokers_versions_mixed": {chk("brokers_versions_mixed", "versions", "health"), txt("brokers_versions_mixed", "fix", LayerFix, "health")},
	// Rules.
	"rule_crossed": {chk("rule_crossed", "object", "rules"), txt("rule_crossed", "rule", LayerFix, "rules")},
}

// Kinds are the kinds of problem that have an entry, sorted.
func Kinds() []string {
	out := make([]string, 0, len(catalog))
	for k := range catalog {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// For gives the entries of a kind, in the order of the catalog; nil for an unknown kind.
func For(kind string) []Entry { return slices.Clone(catalog[kind]) }

// All gives every entry of the catalog, by kind in alphabetical order.
func All() []Entry {
	var out []Entry
	for _, k := range Kinds() {
		out = append(out, catalog[k]...)
	}
	return out
}
