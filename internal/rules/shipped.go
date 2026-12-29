package rules

import (
	"slices"
)

// The problems that Koncierge recognises by itself ("shipped" rules), as the diagnosis names them: each
// has a family, may or may not be cut by environment, and is followed everywhere unless its default
// says otherwise. The settings (alerts.shipped) hold only what differs from the default. A genre that
// is added to the diagnosis without an entry here fails a test.

// Families of the shipped problems.
const (
	FamilyBrokers     = "brokers"
	FamilyReplication = "replication"
	FamilyDisk        = "disk"
	FamilyConsumers   = "consumers"
	FamilyTopics      = "topics"
	FamilyOperations  = "operations"
	FamilyEcosystem   = "ecosystem"
	FamilyKoncierge   = "koncierge"
)

// Shipped is a problem that Koncierge recognises.
type Shipped struct {
	// Name is the genre of the diagnosis (the kind of the problem).
	Name   string
	Family string
	// Cuttable says that the problem may be cut in an environment. Those that say that Koncierge no
	// longer sees the cluster, no longer records, or speaks to another cluster are not: cutting them would
	// make Koncierge blind without saying so.
	Cuttable bool
	// OffIn is where the problem is not followed unless the settings say otherwise: environments, and
	// EnvUndeclared.
	OffIn []string
}

// everywhere is every environment and the clusters that declare none.
func everywhere() []string { return append(slices.Clone(Environments), EnvUndeclared) }

func shipped(family string, names ...string) []Shipped {
	out := make([]Shipped, len(names))
	for i, n := range names {
		out[i] = Shipped{Name: n, Family: family, Cuttable: true}
	}
	return out
}

// ShippedCatalog lists the shipped problems, by family, in the order the screens show them.
func ShippedCatalog() []Shipped {
	var out []Shipped
	out = append(out, shipped(FamilyBrokers, "broker_lost", "machine_lost", "rack_lost", "broker_mute", "broker_fenced", "controller_lost", "controllers_active", "request_threads_saturated", "network_threads_saturated", "agent_silent", "host_agent_silent")...)
	out = append(out, shipped(FamilyReplication, "partitions_offline", "under_min_isr", "replicas_out_of_isr", "exposed_broker", "exposed_machine", "exposed_rack", "reading_incomplete", "reassignment", "leaders_not_preferred")...)
	out = append(out, shipped(FamilyDisk, "disk_full", "disk_saturation", "disk_imbalance", "host_disk_full", "host_disk_saturation", "log_dir_offline")...)
	consumers := shipped(FamilyConsumers, "stopped_with_lag", "growing_lag", "retention_risk", "group_stuck", "group_no_position", "group_rebalancing", "group_emptied", "group_coordinator_lost", "members_unbalanced", "eager_rebalances", "group_member_lagging", "group_late")
	consumers[6].OffIn = everywhere() // group_emptied is cut by default
	out = append(out, consumers...)
	out = append(out, shipped(FamilyTopics, "no_reader", "producer_silent", "future_timestamp")...)
	out = append(out, shipped(FamilyOperations, "move_paused", "replay_paused", "brokers_versions_mixed", "leadership_away")...)
	out = append(out, shipped(FamilyEcosystem, "connector_failed", "connect_unreachable", "registry_unreachable", "connector_dlq", "connect_worker_unusable", "connect_tasks_unassigned", "streams_single_copy", "streams_not_compacted", "streams_not_purged")...)
	out = append(out, shipped(FamilyKoncierge, "collection_partial", "quorum_unreadable", "metadata_log_unreadable", "cert_expiring")...)
	for _, n := range []string{"collection_failed", "storage_failed", "cluster_changed"} {
		out = append(out, Shipped{Name: n, Family: FamilyKoncierge})
	}
	return out
}

// LookupShipped finds a shipped problem by its genre.
func LookupShipped(name string) (Shipped, bool) {
	for _, s := range ShippedCatalog() {
		if s.Name == name {
			return s, true
		}
	}
	return Shipped{}, false
}

// IsOff says whether the problem is not followed in an environment ("" for a cluster that declares none),
// given the environments where the settings cut it (nil: its default).
func (s Shipped) IsOff(env string, offIn []string) bool {
	if env == "" {
		env = EnvUndeclared
	}
	if offIn == nil {
		offIn = s.OffIn
	}
	return s.Cuttable && slices.Contains(offIn, env)
}

// Computed says whether the diagnosis makes the problem at all for a cluster of an environment, given the
// environments where the settings cut it (nil: its default). A problem that is cut by default (group_emptied)
// and still cut in the environment, or cut in every environment, is not made: it stays out of the home screen
// and of the counts of the fleet until someone follows it. A problem that is cut elsewhere, or by a setting
// only, is still made and shown, and opens no alert.
func (s Shipped) Computed(env string, offIn []string) bool {
	if !s.Cuttable {
		return true
	}
	if offIn == nil {
		offIn = s.OffIn
	}
	if len(s.OffIn) > 0 && s.IsOff(env, offIn) {
		return false
	}
	for _, e := range everywhere() {
		if !slices.Contains(offIn, e) {
			return true
		}
	}
	return false
}
