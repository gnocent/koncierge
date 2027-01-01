package assistant

import (
	"encoding/json"
	"fmt"
	"koncierge/internal/diag"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// fleetTools are the tools on the state of the fleet and of one cluster.
func fleetTools() []*Tool {
	return []*Tool{
		{
			Name: "list_clusters",
			Description: "The clusters that Koncierge watches, each with its environment (empty when undeclared) and its priority (1 production first, 7 undeclared), its size, its problems by severity and the worst of them (three at most, all for a single cluster; problems_not_listed counts the others): " +
				"the first call to answer \"is everything fine?\" over the whole fleet. Also gives the current date. " +
				"level is that of the points of the cluster: bad when one is high (a risk to come included), else warn when one is medium, else ok; mute while it is being read. Each cluster says its state: ok, or unreachable, never (never joined), reading (not read yet) and failed (did not start), which are not problems and are never counted as such; its problems by level (high, medium, low) and the risks to come that are not counted with them; the lags being absorbed; the operations under way (the one a person declared, first, with its units done and its advice; a reassignment; a limit of rate). " +
				"environment keeps one environment (production, backup, preproduction, qualification, integration, development, none), q the clusters by name, or by an object of their problems. " +
				"Each cluster also carries what the home screen draws, as /fleet and /fleet/blocks give it: levels_strip, the strip of its levels over span (24h: 48 slots of 30 minutes, the default; 7d: 56 slots of 3 hours; a slot's level \"\" is nothing open, no_history is no record; absent without a history); " +
				"rates, its throughput in msg/s over span (24h: 48 points of 30 minutes; 7d: 56 points of 3 hours; null is a gap; absent without a history or while it is being computed, so ask again later; produced_bytes and read_bytes are the same in bytes per second, estimated from the mean size of the messages (floors with produced_bytes_partial, read_bytes_partial)); topology, its racks, each with its hosts, each with its brokers.",
			Params: object(nil, map[string]any{"environment": argEnvironment, "q": argFleetQuery, "span": argFleetSpan}),
			run:    listClusters,
		},
		{
			Name: "next_actions",
			Description: "What to look at first across the whole fleet, in the order of the home screen: the severe (red) problems first, all environments together; then, within them and within the rest, by environment (production, then the others), the clusters that cannot be seen (unreachable, never joined), the objects an operator marked critical, then the level (high, to come, medium, low). " +
				"One line per problem or risk to come, each with its link; a lag that is being absorbed and a reassignment under way are not here (list_clusters tells them). Read from what Koncierge already knows: no cluster is read.",
			Params: object(nil, map[string]any{"environment": argEnvironment, "q": argFleetQuery, "limit": argLimit}),
			run:    nextActions,
		},
		{
			Name: "cluster_status",
			Description: "The state of one cluster: its environment and priority, counts, partitions offline or under-replicated, the quorum, and every problem found " +
				"(kind, severity, how many objects, the first of them), most severe first, each with the link that highlights it on the map. It also says the objective of filling " +
				"of its disks (disk_target_percent, chosen for each cluster; the problem of the nearly full disk follows it) and, live, the trend of each broker's disk " +
				"(disk_projection: days to the objective, 0 when already over it, and days to full).",
			Params: object(nil, map[string]any{"cluster": argCluster, "at": argAt,
				"rack":    prop("string", "Keep the problems of this rack: those that name it or one of its brokers; the others are counted in others. counts and the disk projection stay those of the whole cluster."),
				"machine": prop("string", "Keep the problems of this machine: those that name it or one of its brokers; the others are counted in others. counts and the disk projection stay those of the whole cluster.")}),
			run: clusterStatus,
		},
	}
}

var (
	argEnvironment = prop("string", "Keep one environment: production, backup, preproduction, qualification, integration, development, or none for the clusters that declare none.")
	argFleetSpan   = prop("string", "Span of levels_strip and rates: 24h (default) or 7d.")
	argFleetQuery  = prop("string", "Keep the clusters whose name, id or environment contains this text, or an object (topic, group, connector) of whose problems does, without case.")
)

// counts are the counts of a cluster's state.
type counts struct {
	Brokers         int `json:"brokers"`
	Topics          int `json:"topics"`
	Partitions      int `json:"partitions"`
	Replicas        int `json:"replicas,omitempty"`
	Offline         int `json:"offline"`
	UnderReplicated int `json:"under_replicated"`
	UnderMinISR     int `json:"under_min_isr"`
	Groups          int `json:"groups"`
}

// issue is a problem as the API gives it.
type issue struct {
	ID       string            `json:"id"`
	Kind     string            `json:"kind"`
	Severity string            `json:"severity"`
	Subject  string            `json:"subject"`
	Total    int               `json:"total"`
	Items    []json.RawMessage `json:"items"`
	Counts   map[string]int64  `json:"counts"`
	// ByVerdict counts the groups of stopped_with_lag by verdict.
	ByVerdict map[string]int `json:"by_verdict"`
	// Rule is the threshold of a problem of the kind rule_crossed.
	Rule *ruleOf `json:"rule"`
	// Focus names the topics, groups or brokers concerned.
	Focus struct {
		Rack    string   `json:"rack"`
		Machine string   `json:"machine"`
		Topics  []string `json:"topics"`
		Groups  []string `json:"groups"`
		Brokers []int32  `json:"brokers"`
	} `json:"focus"`
}

type issues struct {
	At     int64   `json:"at"`
	Live   bool    `json:"live"`
	Counts counts  `json:"counts"`
	Items  []issue `json:"items"`
	// Operations are the work under way on the cluster (a reassignment, a limit of rate): they are not problems.
	Operations []fleetOp `json:"operations"`
}

var severityRank = map[string]int{"severe": 0, "warn": 1, "info": 2}

// object is one object a problem names, with the link of its screen: a
// model given a name without its link writes one of its own, to no screen.
type ref struct {
	Name  string `json:"name"`
	Value int64  `json:"value,omitempty"`
	// Reading is the value of an object of a threshold, in the unit of its metric.
	Reading *float64 `json:"reading,omitempty"`
	// Reference and Change, for a relative rule: what the reading is compared with (in the unit of
	// the metric) and its variation from it, in %.
	Reference *float64 `json:"reference,omitempty"`
	Change    *float64 `json:"change,omitempty"`
	// Verdict is the verdict of a group of stopped_with_lag.
	Verdict string `json:"verdict,omitempty"`
	// Cause, for members_unbalanced (partitions, assignment, idle) and group_coordinator_lost (why the group is not listed); Broker,
	// for group_coordinator_lost: the broker that coordinated it at the last reading.
	Cause  string `json:"cause,omitempty"`
	Broker *int32 `json:"broker,omitempty"`
	// The problems of the lag (growing_lag, group_late, stopped_with_lag, retention_risk): the slope of the lag of the group (rising, stable,
	// falling), (production - reading) over production in % (positive: it rises), since when it rises and the time it needs to empty,
	// from its catch-up. The API gives a date as milliseconds: Since says it as a date for every kind (the milliseconds are read
	// into sinceMs, see objects), and for a rise of the lag it is RisingSince.
	Trend       string   `json:"trend,omitempty"`
	NetPct      *float64 `json:"net_pct,omitempty"`
	Since       string   `json:"since,omitempty"`
	RisingSince string   `json:"rising_since,omitempty"`
	DrainMs     int64    `json:"drain_ms,omitempty"`
	DrainS      int64    `json:"drain_s,omitempty"`
	Link        string   `json:"link"`
}

// objects gives the objects of a problem their screen: groups for the
// problems of groups, brokers for those of disks, topics for the others.
func (x *exec) objects(cluster string, it issue, items []json.RawMessage) []ref {
	kind, screen := it.Kind, "/t/"
	switch {
	case kind == "rule_crossed":
		screen = ruleScreen(it.Rule)
	case slices.Contains(groupKinds, kind):
		screen = "/g/"
	case kind == "leaders_not_preferred" || kind == "disk_full" || kind == "disk_imbalance" || kind == "disk_saturation" || kind == "agent_silent" || kind == "request_threads_saturated" || kind == "network_threads_saturated" || kind == "broker_mute":
		screen = "/b/"
	case kind == "controller_lost":
		screen = "" // the objects are controllers, which have no screen
	case kind == "controllers_active":
		screen = "/b/" // the objects are brokers, or combined nodes that are one
	case kind == "log_dir_offline":
		screen = "/b/" // the objects are directories: each takes the screen of the broker that holds it, the subject
	case kind == "host_agent_silent" || kind == "host_disk_full" || kind == "host_disk_saturation":
		screen = "/m/" // the zoom on a host
	}
	out := []ref{}
	for _, raw := range items {
		// The date is read as the API gives it, in milliseconds, and said as a date: it never leaves as a number.
		var in struct {
			ref
			Since int64 `json:"since"`
		}
		o := &in.ref
		if json.Unmarshal(raw, &in) == nil && o.Name != "" {
			name := o.Name
			if kind == "log_dir_offline" {
				name = it.Subject
			}
			if kind == "host_disk_full" || kind == "host_disk_saturation" { // "<host> <mount point>"
				name, _, _ = strings.Cut(name, " ")
			}
			if kind == "rule_crossed" && screen == "/m/" { // "<host>:<mount point or device>"
				name, _, _ = strings.Cut(name, ":")
			}
			if screen != "" {
				o.Link = x.link("/c/"+esc(cluster)+screen+esc(name), nil)
			}
			if kind == "members_unbalanced" { // the API gives the factor in hundredths (250) and in units (2.5): only the second is said
				o.Value = 0
			}
			switch {
			case o.Trend != "" || o.DrainMs > 0: // an object of the lag: dates and seconds, not the milliseconds of the API
				if o.Trend == "rising" && in.Since > 0 {
					o.RisingSince = x.date(in.Since)
				}
				o.DrainS, o.DrainMs = o.DrainMs/1000, 0
			case in.Since > 0:
				o.Since = x.date(in.Since)
			}
			out = append(out, *o)
		}
	}
	return out
}

// meanings say in a line what each kind of problem means, so that the model
// can name it without asking the guide; the guide gives causes and remedies.
var meanings = map[string]string{
	"rack_lost":             "A whole rack is unreachable: its brokers are lost.",
	"machine_lost":          "A machine is unreachable: its brokers are lost.",
	"broker_lost":           "A broker is unreachable: its partitions lost a replica, or their leader.",
	"broker_fenced":         "A broker is running but the controller has set it aside (a cut between it and the quorum, the disk of its metadata, an expired session): it is not in the metadata, it answers when Koncierge reaches it directly, it leads no partition and its replicas are out of the ISR. A warning: not a lost broker. If it restarts while isolated it does not come back and becomes a lost broker. The subject is the broker, the objects are topics.",
	"broker_mute":           "A broker that is still in the metadata said nothing within the delay of a step of the collection: it is set aside until its next cycle, and what is shown of it is what it last said (stale_since and values_at on the broker). The subject is the broker, the objects are brokers.",
	"partitions_offline":    "Partitions without a leader: they can be neither written nor read.",
	"under_min_isr":         "Partitions with fewer replicas in sync than min.insync.replicas: writes with acks=all are refused.",
	"replicas_out_of_isr":   "Replicas of a broker lag behind their leader: one more failure and their partitions may stop. The subject is the broker, or the rack or the machine when several of its brokers lag together; the objects are topics.",
	"reassignment":          "A reassignment is moving replicas.",
	"leaders_not_preferred": "Partitions led by another broker than their preferred one (the first of their replicas) while the preferred one is alive and in the ISR, for more than 10 minutes without a break; low, and not notified by default (alerts.exclude). The objects are the brokers that lack the lead, with the partitions each lacks; counts.partitions is all of them. Elect the preferred leaders (placement.leaders).",
	"cluster_unreachable":   "Koncierge cannot read the cluster now (the subject says why) though it did before: what is shown is the last it knew. The cluster is not said ill, it is not known; look at the address, the network and the account first.",
	"cluster_failed":        "The cluster did not start in Koncierge (its source or its history did not open): the server log says why.",
	"cluster_never":         "The cluster was never joined: nothing is known of it (the subject says why the last attempt failed). Check its address and the account.",
	"registry_unreachable":  "The Schema Registry does not answer, or answers with an error: a light request every minute decides. No subject: no address answered; the subject is the HTTP code when it answered (401, 403, 5xx) and the registry cannot be used.",
	"exposed_broker":        "Topics that the loss of a single broker would stop, or put under their minimum ISR.",
	"exposed_machine":       "Topics that the loss of a single machine would stop, or put under their minimum ISR.",
	"exposed_rack":          "Topics that the loss of a single rack would stop, or put under their minimum ISR.",
	"stopped_with_lag":      "Groups that nothing reads (no member, or a manual group whose commits do not move) and that have messages left to read. Each object says its verdict (the one of the list of consumer groups): stopped, retention (caught by the retention) or unknown (a consumer group that assigns its partitions itself and whose commits do not say whether it runs: not necessarily stopped); by_verdict counts them.",
	"growing_lag":           "Groups whose lag grows: they read slower than it is produced. Each object says the slope of its lag (trend), net_pct (production less reading over production, in %, positive: it rises), since when it rises and the time to empty (drain_s) when it catches up.",
	"group_late":            "Groups that read but are late: 5 minutes or more behind (age of the oldest unread message, or lag over speed when the age is not known), and no other problem of lag names them. Same fields as growing_lag.",
	"group_rebalancing":     "Groups that rebalance too often or for too long: at least 5 restarts of a member in an hour (in both protocols), one rebalance longer than 5 minutes, or a consumer group that stays in PreparingRebalance (classic) or Assigning or Reconciling (consumer protocol, KIP-848) for more than 5 minutes. The objects are groups, with their restarts.",
	"group_stuck":           "Groups whose members are present but whose positions no longer move on a partition they hold that lags, while messages wait: a consumer wedged, not stopped. It may commit the same offset again. The objects are groups, with their lag; each says how many of its partitions are frozen out of those its members hold, and since when.",
	"retention_risk":        "Groups so far behind that the retention, by age or by size (retention.bytes), deletes, or is about to delete, messages they have not read. Each object also says the slope of its lag and the time it needs to empty (drain_s): a consumer group that empties before the retention reaches it is not lost.",
	"future_timestamp":      "Topics where a message is dated further ahead than alerts.future_timestamp.ahead (1 hour by default, from the clock of the reading) and that keep their data by age (cleanup.policy with delete, retention.ms read and not negative, no remote storage): the purge by age stops at that segment and at the next ones until the date plus retention.ms. One warning for the cluster, objects are the topics, value is the date from which the purge goes on (ms) and of is the number of partitions that hold such a message. A compacted-only topic, one with no limit or whose configuration was not read is not signalled. The fix is a purge of the partition (a link, never a gesture); message.timestamp.after.max.ms only stops new ones.",
	"no_reader":             "Topics holding data that no consumer group reads.",
	"producer_silent": "Topics that are usually written to (a mean of alerts.producer_silent.min_rate messages per minute or more, 1 by default, over 7 days of data) and that nothing has written to for longer than alerts.producer_silent.silence (1 hour by default; an exception by match can set another, or 0 for never): the producers stopped. " +
		"The objects are topics, with the silence in ms (value) and the messages per minute they usually get (reading). Never said of a topic whose last write is unknown, or while the collection is late.",
	"disk_full":                "Brokers whose disk is nearly full.",
	"log_dir_offline":          "A broker reports one of its log directories as failed (a disk or a mount that the broker gave up, KAFKA_STORAGE_ERROR): the broker is alive, its replicas on that directory are offline, and the disks are not full. Severe. One problem for each broker: the subject is the broker, the objects are its failed directories (paths). The sizes of the replicas of the directory are the last known ones until it returns; the journal has log_dir_offline and log_dir_online with the dates.",
	"disk_imbalance":           "Disks unevenly filled across the brokers.",
	"disk_saturation":          "The trend of the last days (a line, at least 24 hours of readings) fills the disk of some brokers within the delay of alerts.saturation_days (7 days by default); under 2 days: severe. The objects are brokers, with the hours left.",
	"collection_failed":        "Koncierge could not read the cluster: what it shows is stale.",
	"collection_partial":       "Koncierge read only part of the cluster (rights, timeouts).",
	"cluster_changed":          "The address of the cluster answers for another Kafka cluster id than the one the history keeps since the first contact (the two ids are in cluster_change). Nothing is recorded or changed: the history is suspended, every action is refused (409 cluster_changed), what is shown is the last reading of the first cluster, stale. Correct the address, or declare the new cluster under another name in the YAML.",
	"reading_incomplete":       "The last reading of the topology lists fewer topics or partitions than another broker still holds: the broker that served it lags behind its peers (reading: topics and partitions lacking, broker that holds them; no broker means the doubt). The cluster is read as ever; placement actions (move, drain, replication, rebalance, undo, leaders of the cluster) and offsets.clean are refused with 409 reading_incomplete until a reading agrees with the others. Wait for the lagging broker to catch up.",
	"group_no_position":        "Groups with members assigned a topic that is written to and no committed position on it, for more than 5 minutes: typically a consumer that stayed on a topic deleted and made again, whose commits the broker refuses (UNKNOWN_TOPIC_ID). The objects are groups; each says the topics concerned and since when. Restart the consumers of the consumer group; one that never commits by choice is told too.",
	"storage_failed":           "Koncierge could not store its history.",
	"move_paused":              "A reassignment is paused: no new lot goes until an operator resumes or cancels it. The subject is the reason, cluster_changed when the address of the cluster answers for another Kafka cluster.",
	"replay_paused":            "A replay of messages is paused: no message goes until an operator resumes or cancels it. The subject is the reason: operator, restart, limit:<n>, error:<text>, or cluster_changed when the address of the cluster it reads or writes answers for another Kafka cluster.",
	"connector_failed":         "A Kafka Connect connector, or one of its tasks, is in the state FAILED: what it moves stops. The subject is <connect cluster>/<connector>.",
	"connector_dlq":            "A sink connector put messages in its dead letter queue within the last 15 minutes: Connect set aside what it could not convert or write, and the connector goes on. The subject is <connect cluster>/<connector>. The entries are counted from the size of the queue topic in steps of 5 minutes, so the last one is known to the end of its step only; two sinks that share a queue each have the problem, Koncierge cannot tell whose entries they are.",
	"connect_worker_unusable":  "A worker of a Connect cluster seems unusable for 5 minutes or more, for a reason that was observed: all its tasks (2 or more) failed while tasks of the same connectors run elsewhere, its /health answers 500 twice in a row, or the assignment of the group carries an error. The subject is <connect cluster>/<worker>. A reason is not a cause: it says what was seen, not why.",
	"connect_tasks_unassigned": "Tasks of a Connect cluster are in the state UNASSIGNED for longer than the rebalance delay that the group of the workers announces (5 minutes when it is not read) plus 1 minute: no worker has taken them. The subject is the Connect cluster. Waiting less than that is normal after a worker leaves.",
	"connect_unreachable":      "A Kafka Connect cluster does not answer: its connectors are shown as they were last read.",
	"agent_silent":             "The agent of metrics of some brokers (jmx_exporter or Jolokia) does not answer: their internal metrics are stale. The objects are brokers.",
	"host_agent_silent":        "The node_exporter of some hosts does not answer: their CPU, memory, disks and network are stale. The objects are hosts.",
	"request_threads_saturated": "The request handler threads of some brokers are idle less than 20 % of the time (under 10 %: severe), over the last five minutes: " +
		"requests queue up. The objects are brokers, with their idle share in percent.",
	"network_threads_saturated": "The network threads of some brokers (they read the requests and send the answers) are idle less than 20 % of the time (under 10 %: severe), over the last five minutes: " +
		"requests wait to be read, answers to be sent. The objects are brokers, with their idle share in percent.",
	"host_disk_full":       "A file system of a host is over 85 % used (over 95 %: severe). The objects are the host and the mount point, with the share used in percent.",
	"host_disk_saturation": "The trend of the last days fills a file system of a host within the delay of alerts.saturation_days (7 days by default); under 2 days: severe. The objects are the host and the mount point, with the hours left.",
	"metadata_log_unreadable": "The cluster declares its controllers, and the log of the metadata (__cluster_metadata) cannot be read: the controller refuses the account (the subject is the right it lacks, ClusterAction or Describe) or does not answer (no subject). " +
		"Koncierge goes on with the captures: the events keep the dates and the bounds they have without the log.",
	"quorum_unreadable": "The cluster is KRaft (it knows DescribeQuorum, its quorum was read before, or its metadata.version is 4.0 or later) and its quorum has not been read for three cycles of the topology (from the first cycle when the request is refused): " +
		"the controllers are not watched, a silent controller would not be told (controller_lost). The cluster refuses the account (the subject is the right it lacks, Describe on the cluster) or the quorum does not answer (no subject). " +
		"It ends at the first reading that succeeds. It is notified like the others (alerts.exclude takes it out).",
	"cert_expiring": "A certificate that Koncierge reads ends within alerts.certificates.warn (30 days by default), or has ended: severe within alerts.certificates.severe (7 days) or once ended. " +
		"The objects are sorted by their end, the nearest first: each has its source (broker, controller, registry, connect, agent, client for the certificate of Koncierge, authority for a file of authorities), " +
		"its address or file (name), the subject and the role in its chain of the certificate that ends first, its end (not_after) and expired; targets of one source that end at the same minute make one object with a consumer group.",
	"controller_lost": "A dedicated KRaft controller (a voter of the metadata quorum that no broker is) no longer answers: one problem for the cluster, whose objects are the silent controllers (their id, not a topic). " +
		"While the voters that answer are the majority (2 out of 3) the cluster works and the problem is a warning; without that majority (severe) no change of metadata goes: no topic created, no leader elected. The figures are the voters that answer out of the voters (quorum).",
	"controllers_active": "Two controllers or more say that they are the active one, in fresh readings of their agents (active_controller at 1): one problem for the cluster, severe, whose objects are the nodes (their id). In ZooKeeper mode it is a split of the controller; in KRaft, where Raft elects one leader by epoch, two actives are only seen for an instant, which is why the alert waits for its minimal duration. " +
		"Only the nodes that an agent reads are counted: the dedicated KRaft controllers, which have no agent, are not, and a cluster without agents never has this problem.",
	"group_emptied":          "A consumer group that read and committed within the last 24 hours has had no member for 15 minutes or more, and has no lag (with a lag it is stopped_with_lag). A consumer group of the classic or consumer protocol; a share group never is. Off by default, activated by environment in the settings (alerts.shipped): a consumer group that runs by batches is empty between two runs, so that this is a hint to watch, not a failure. The objects are the consumer groups, with the time of their last member.",
	"group_coordinator_lost": "Groups that were read before and that no broker lists any more because the partition of __consumer_offsets that holds them has no leader that answers (or their coordinator is set aside), over two readings in a row. Severe when a leader is missing, warn when the broker is only set aside. The retard of these consumer groups is no longer read, so their other problems are silent. The objects are the consumer groups, the subject the brokers that coordinated them at the last reading where they were read. Not covered by an operation. Outside Koncierge: restart the broker; raise the replication factor of __consumer_offsets.",
	"brokers_versions_mixed": "Brokers that do not run the same version: two lines (3.9 and 4.0) or two patches known, the objects are the brokers. Info; a warning after 24 hours without a break (an upgrade left unfinished). The patch comes from the agent when it exports the version, the line from the protocol; a broker whose version is not read counts for nothing. Expected, and not raised, while an operation version_upgrade is active.",
	"leadership_away":        "Demotions of leaders (placement.leaders with away) still open at the last capture that a broker set aside still leads, or whose job left partitions undone. The objects are the demotions (number of the job, with the leaders still held), the counts the leaders still held. Info, not notified by default (alerts.exclude). Do not restart the brokers set aside before the count is nil. Gestures: elect the leaders again, or give the demotion back (placement.undo of its job).",
	"members_unbalanced":     "A consumer group whose members do not share the partitions evenly (one carries most of them, or some do nothing), without a break for 30 minutes; info, not notified by default (alerts.exclude). The objects are the consumer groups, with the factor of the imbalance and the cause. Adding partitions to the topic helps when the cause is the partitions; otherwise change the assignor or the number of instances, outside Koncierge.",
	"group_member_lagging":   "A consumer group of the consumer protocol (Kafka 4) with a member that stays behind the epoch of the group, or still holds a partition that is no longer in its target assignment, for a minute or more. A member that only waits for partitions is never behind. Raised once per group, and not when group_rebalancing already is for the same group; not notified by default. The objects are groups, with the number of members behind; group_detail names them in lagging, with the date each was first seen behind.",
	"eager_rebalances":       "Groups whose assignor stops every member at each rebalance (range, round-robin or sticky for a consumer, the default one for the workers of Connect; the classic protocol) and that rebalanced 5 times or more in the last 24 hours, with 2 members or more; info, not notified by default (alerts.exclude). The objects are the consumer groups, the value is their count of rebalances of the day. Move the clients to the cooperative-sticky assignor (or to the consumer protocol of Kafka 4), outside Koncierge: no gesture is prepared.",
	"streams_single_copy":    "The changelog of a store of a Kafka Streams application (an application whose deduction is certain) has a single copy of its partitions: if the broker that holds it is lost, the state is lost. The objects are the topics. Only the gesture of more copies (up to 3, as the brokers allow) is prepared (replication), with a preview and an approval; info, not notified by default (alerts.exclude).",
	"streams_not_compacted":  "The changelog of a store of a Kafka Streams application keeps no compaction (cleanup.policy without compact), so it keeps every old value and grows. The objects are the topics. The right policy depends on the type of the store (with or without a window), which Koncierge does not read: to decide with the team, no gesture is prepared; info, not notified by default.",
	"streams_not_purged":     "A repartition topic of a Kafka Streams application whose start has not moved for 24 hours while its end advanced by more than 1 GiB: Streams usually purges what it has processed. The objects are the topics. To look at: is the application stopped, has it the Delete right on the topic; info, not notified by default. A fact seen, not a cause.",
	"rule_crossed": "A threshold that the operators wrote (alerts.rules) holds and has held for its duration; the subject is the name of the rule and the condition says what it compares. " +
		"The objects are brokers, hosts (or \"<host>:<mount point>\"), groups or topics, each with its reading in the unit of the metric.",
}

func sortIssues(items []issue) {
	sort.SliceStable(items, func(i, j int) bool { return severityRank[items[i].Severity] < severityRank[items[j].Severity] })
}

// fleetRead is what /fleet and /fleet/blocks say of the clusters, read from the memo of Koncierge (no cluster is read).
type fleetRead struct {
	state  map[string]fleetState
	blocks map[string]fleetBody
}

// fleetState is one cluster of the answer of /fleet.
type fleetState struct {
	Level   *diag.Level `json:"level"`
	State   string      `json:"state"`
	Partial bool        `json:"partial"`
	Counts  struct {
		Severe   int `json:"severe"`
		Warn     int `json:"warn"`
		Info     int `json:"info"`
		Upcoming int `json:"upcoming"`
	} `json:"counts"`
	Totals counts `json:"totals"`
	// Levels is the strip of the levels over the span asked, as /fleet gives it (kept as is).
	Levels      json.RawMessage `json:"levels"`
	LastContact int64           `json:"last_contact"`
	// Summary is the line of the home screen, SummaryAt the date of the reading it comes from when the cluster is not ok.
	Summary   json.RawMessage `json:"summary"`
	SummaryAt int64           `json:"summary_at"`
	Logical   json.RawMessage `json:"logical"`
	Error     string          `json:"error"`
	MemoAt    int64           `json:"memo_at"`
	// FailingSince is when the pass that makes the memo began to fail: what is said is then the state of MemoAt.
	FailingSince int64 `json:"failing_since"`
}

// fleetLine is a problem or a risk to come of a block.
type fleetLine struct {
	issue
	Class string `json:"class"`
}

// fleetBody is the body of the block of a cluster.
type fleetBody struct {
	ID string `json:"id"`
	// Rates and Topology are kept as /fleet/blocks gives them.
	Rates      json.RawMessage `json:"rates"`
	Topology   json.RawMessage `json:"topology"`
	Lines      []fleetLine     `json:"lines"`
	Operations []fleetOp       `json:"operations"`
	Summary    struct {
		Resorbing     []fleetResorbing `json:"resorbing"`
		ResorbingMore int              `json:"resorbing_more"`
		// LeadersOff is the share of the partitions led away from their preferred replica, in percent.
		LeadersOff float64 `json:"leaders_off"`
	} `json:"summary"`
}

// fleetResorbing is a group whose lag is being absorbed.
type fleetResorbing struct {
	Group string `json:"group"`
	Lag   int64  `json:"lag"`
	ETAMs int64  `json:"eta_ms"`
}

// fleetOp is an operation under way on a cluster.
type fleetOp struct {
	Kind       string  `json:"kind"`
	Partitions int     `json:"partitions,omitempty"`
	Topics     int     `json:"topics,omitempty"`
	Percent    *int    `json:"percent,omitempty"`
	Rate       int64   `json:"rate,omitempty"`
	Brokers    []int32 `json:"brokers,omitempty"`
	// declared: the operation a person declared and that is in progress (always first).
	Operation     int64  `json:"operation,omitempty"`
	Op            string `json:"op,omitempty"`
	Done          int    `json:"done,omitempty"`
	Of            int    `json:"of,omitempty"`
	Advice        string `json:"advice,omitempty"`
	AdviceUnit    string `json:"advice_unit,omitempty"`
	Expected      int    `json:"expected,omitempty"`
	AdviceReserve bool   `json:"advice_reserve,omitempty"`
}

// readFleet asks Koncierge for the states of the clusters that match, then for their bodies, in as many calls as the blocks
// take (60 at once). ids are those to keep, in order. A fleet that cannot be read is an error only when a filter was asked.
func readFleet(x *exec, env, q, span string) (ids []string, f fleetRead, err error) {
	query := url.Values{}
	if env != "" {
		query.Set("env", env)
	}
	if q != "" {
		query.Set("q", q)
	}
	if span != "" {
		query.Set("span", span)
	}
	var list struct {
		Items []struct {
			ID string `json:"id"`
			fleetState
		} `json:"items"`
	}
	if err = x.get("/fleet", query, &list); err != nil {
		return nil, f, err
	}
	f = fleetRead{state: map[string]fleetState{}, blocks: map[string]fleetBody{}}
	for _, it := range list.Items {
		ids = append(ids, it.ID)
		f.state[it.ID] = it.fleetState
	}
	for rest := ids; len(rest) > 0; {
		chunk := rest[:min(len(rest), 60)]
		var blocks struct {
			Blocks []fleetBody `json:"blocks"`
		}
		asked := url.Values{"ids": {strings.Join(chunk, ",")}}
		if span != "" {
			asked.Set("span", span)
		}
		if x.get("/fleet/blocks", asked, &blocks) == nil {
			for _, b := range blocks.Blocks {
				f.blocks[b.ID] = b
			}
		}
		rest = rest[len(chunk):]
	}
	return ids, f, nil
}

// nonNull is nil for an absent or null field, so that omitempty leaves it out.
func nonNull(m json.RawMessage) json.RawMessage {
	if len(m) == 0 || string(m) == "null" {
		return nil
	}
	return m
}

// clusterRow is a cluster of the list of the clusters.
type clusterRow struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Sim     bool   `json:"sim"`
	Actions bool   `json:"actions"`
	// Environment is empty when the cluster declares none.
	Environment string `json:"environment"`
	Priority    int    `json:"priority"`
}

func listClusters(x *exec, a args) (any, error) {
	var list struct{ Items []clusterRow }
	if err := x.get("/clusters", nil, &list); err != nil {
		return nil, err
	}
	// The state of the fleet comes from what Koncierge keeps (/fleet and /fleet/blocks: no cluster is read, and no call is made
	// for each of them). Without a filter a fleet that cannot be read leaves the answer as it was, a call to /issues for each
	// cluster; with one it is an error, for the filter is the fleet's. A cluster that has no memo yet is read as ever.
	env, q, span := a.str("environment"), a.str("q"), a.str("span")
	if span != "" && span != "24h" && span != "7d" {
		return nil, fmt.Errorf("span must be 24h or 7d, not %q", span)
	}
	ids, fleet, err := readFleet(x, env, q, span)
	if err != nil {
		if env != "" || q != "" {
			return nil, err
		}
		fleet = fleetRead{}
	} else {
		keep := map[string]bool{}
		for _, id := range ids {
			keep[id] = true
		}
		list.Items = slices.DeleteFunc(list.Items, func(c clusterRow) bool { return !keep[c.ID] })
		// The order is the home screen's.
		pos := map[string]int{}
		for i, id := range ids {
			pos[id] = i
		}
		slices.SortStableFunc(list.Items, func(a, b clusterRow) int { return pos[a.ID] - pos[b.ID] })
	}
	// The worst problems, three a cluster with two objects each and no
	// meaning (cluster_status gives it): a fleet of many clusters must fit. A
	// fleet of one cluster has room for ten: more would, with long names, push
	// the answer past its bound and fit would drop the cluster itself. A cut
	// list says how many problems it leaves out.
	room := 3
	if len(list.Items) == 1 {
		room = 10
	}
	type worst struct {
		Kind     string `json:"kind"`
		Severity string `json:"severity"`
		Total    int    `json:"total"`
		Objects  []ref  `json:"objects,omitempty"`
		Link     string `json:"link"`
	}
	type levels struct {
		High     int `json:"high"`
		Medium   int `json:"medium"`
		Low      int `json:"low"`
		Upcoming int `json:"upcoming"`
	}
	type out struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		// Environment is production, backup, preproduction, qualification, integration or
		// development; empty when the cluster declares none. Priority is its rank, 1 first
		// and 7 for an undeclared one.
		Environment string `json:"environment"`
		Priority    int    `json:"priority"`
		Simulated   bool   `json:"simulated,omitempty"`
		ActionsOpen bool   `json:"actions_open"`
		// Counts are the figures of the cluster, in the same reading as Levels (an ok cluster only).
		Counts *counts `json:"counts,omitempty"`
		// Problems counts the problems by severity: only when the fleet could not be read (otherwise Levels is the count).
		Problems map[string]int `json:"problems,omitempty"`
		Worst    []worst        `json:"worst,omitempty"`
		// NotListed counts the problems left out of Worst.
		NotListed int    `json:"problems_not_listed,omitempty"`
		Error     string `json:"error,omitempty"`
		Link      string `json:"link"`
		// State is ok, or unreachable, never, reading or failed: those are not problems, and none is counted as one.
		State   string `json:"state,omitempty"`
		Partial bool   `json:"partial,omitempty"`
		// Level and Cause are the level of the cluster, as the fleet serves it (the worst of its objects).
		Level string `json:"level,omitempty"`
		Cause string `json:"cause,omitempty"`
		// Levels counts the problems of an ok cluster by level, and the risks to come that are not among them: the only count.
		Levels *levels `json:"levels,omitempty"`
		// Risks are the problems with a deadline still ahead (not counted in the levels but in Upcoming).
		Risks         []worst          `json:"risks,omitempty"`
		Resorbing     []fleetResorbing `json:"resorbing,omitempty"`
		ResorbingMore int              `json:"resorbing_more,omitempty"`
		Operations    []fleetOp        `json:"operations,omitempty"`
		// LeadersOffPercent is the share of the partitions led away from their preferred replica, when it is a problem.
		LeadersOffPercent float64 `json:"leaders_off_percent,omitempty"`
		LastContact       string  `json:"last_contact,omitempty"`
		// Logical is the topics that are not internal and their partitions. LastFigures and SummaryAt are, for a cluster that
		// is not ok, what its last reading said and when.
		Logical     json.RawMessage `json:"logical,omitempty"`
		SummaryAt   string          `json:"summary_at,omitempty"`
		LastFigures json.RawMessage `json:"last_figures,omitempty"`
		// LevelsStrip, Rates and Topology are what /fleet and /fleet/blocks give (levels is already the counts here).
		LevelsStrip json.RawMessage `json:"levels_strip,omitempty"`
		Rates       json.RawMessage `json:"rates,omitempty"`
		Topology    json.RawMessage `json:"topology,omitempty"`
		// MemoAt is when the memo says what it says; ReadingFailsSince, when the reading of the problems began to fail (the
		// answer is then the state of MemoAt, not of now).
		MemoAt            string `json:"memo_at,omitempty"`
		ReadingFailsSince string `json:"reading_fails_since,omitempty"`
	}
	mk := func(id string, it issue) worst {
		w := worst{Kind: it.Kind, Severity: it.Severity, Total: it.Total, Link: x.link("/c/"+esc(id), url.Values{"focus": {it.ID}})}
		w.Objects = x.objects(id, it, top(it.Items, 2))
		return w
	}
	res := []out{}
	for _, c := range list.Items {
		o := out{ID: c.ID, Name: c.Name, Environment: c.Environment, Priority: c.Priority, Simulated: c.Sim, ActionsOpen: c.Actions, Link: x.link("/c/"+esc(c.ID), nil)}
		fs, known := fleet.state[c.ID]
		if known {
			o.State, o.Partial = fs.State, fs.Partial
			o.Level, o.Cause = levelOf(fs.Level)
			if fs.LastContact > 0 {
				o.LastContact = x.date(fs.LastContact)
			}
			o.Logical = nonNull(fs.Logical)
			if fs.Error != "" {
				o.Error = fs.Error
			}
			if fs.MemoAt > 0 {
				o.MemoAt = x.date(fs.MemoAt)
			}
			if fs.FailingSince > 0 {
				o.ReadingFailsSince = x.date(fs.FailingSince)
			}
		}
		// A cluster that cannot be seen has no problems to count: its last readings are not its state.
		if known && fs.State != "ok" && fs.State != "reading" {
			if fs.SummaryAt > 0 {
				o.SummaryAt, o.LastFigures = x.date(fs.SummaryAt), nonNull(fs.Summary)
			}
			if fs.Totals != (counts{}) { // zero: no figure was ever read
				o.Counts = &fs.Totals
			}
			o.Topology = nonNull(fleet.blocks[c.ID].Topology)
			res = append(res, o)
			continue
		}
		if known && fs.State == "ok" {
			// One set of counts, the memo's: the levels are those of /fleet, the lines are those of the same memo.
			o.Levels = &levels{fs.Counts.Severe, fs.Counts.Warn, fs.Counts.Info, fs.Counts.Upcoming}
			o.Counts = &fs.Totals
			body, ok := fleet.blocks[c.ID]
			if !ok {
				o.Error = "the problems of this cluster could not be read"
				res = append(res, o)
				continue
			}
			o.LevelsStrip, o.Rates, o.Topology = nonNull(fs.Levels), nonNull(body.Rates), nonNull(body.Topology)
			o.Operations, o.Resorbing, o.ResorbingMore = body.Operations, body.Summary.Resorbing, body.Summary.ResorbingMore
			o.LeadersOffPercent = body.Summary.LeadersOff
			var problems []issue
			for _, l := range body.Lines {
				if l.Class == "risk" {
					if len(o.Risks) < room {
						o.Risks = append(o.Risks, mk(c.ID, l.issue))
					}
				} else {
					problems = append(problems, l.issue)
				}
			}
			sortIssues(problems)
			for _, it := range problems {
				if it.Severity == "info" {
					continue
				}
				if len(o.Worst) >= room {
					o.NotListed++
				} else {
					o.Worst = append(o.Worst, mk(c.ID, it))
				}
			}
			res = append(res, o)
			continue
		}
		// The fleet could not be read, or the cluster has no memo yet (the first 30 s after the start): the problems of the cluster, as
		// ever. Tests of the tools that existed before the home screen (alertdiag_test.go) read a cluster that no pass has made.
		var is issues
		if err := x.get("/clusters/"+esc(c.ID)+"/issues", nil, &is); err != nil {
			o.Error = err.Error()
		} else {
			o.Counts, o.Problems = &is.Counts, map[string]int{}
			sortIssues(is.Items)
			for _, it := range is.Items {
				o.Problems[it.Severity]++
				if it.Severity == "info" {
					continue
				}
				if len(o.Worst) >= room {
					o.NotListed++
				} else {
					o.Worst = append(o.Worst, mk(c.ID, it))
				}
			}
		}
		res = append(res, o)
	}
	return fit(map[string]any{"now": x.date(x.env.Now.UnixMilli()), "clusters_in_fleet": len(res),
		"note": "levels is the count of the problems of a cluster that was read (high, medium, low, and the risks to come apart); worst gives three problems a cluster at most (ten for a single cluster), without information ones; problems_not_listed counts those left out: cluster_status gives them all, with their meaning; the guide tool explains each kind; severities: severe, warn, info. A cluster that cannot be seen (unreachable, never joined, not started) or is being read carries no count of problems; one that is unreachable gives the counts and last_figures of its last reading, dated by summary_at (absent when Koncierge never read it). memo_at is when the answer was made; reading_fails_since says that the problems could not be made again since, so the answer is old."}, "clusters", res), nil
}

func clusterStatus(x *exec, a args) (any, error) {
	id, err := x.cluster(a)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	if err := x.at(a, q); err != nil {
		return nil, err
	}
	var sum struct {
		At            int64 `json:"at"`
		Live          bool  `json:"live"`
		Counts        counts
		Technical     int `json:"technical"`
		GroupsStopped int `json:"groups_stopped"`
		Collection    struct {
			LastTopologyOK bool `json:"last_topology_ok"`
			LastOffsetsOK  bool `json:"last_offsets_ok"`
			PartialErrors  int  `json:"partial_errors"`
		}
		// Quorum is nil when the cluster has none known (ZooKeeper, or not
		// read yet): broker 0 must not pass for its leader.
		Quorum *struct {
			LeaderID int32   `json:"leader_id"`
			Voters   []int32 `json:"voters"`
		}
	}
	if err := x.get("/clusters/"+esc(id)+"/summary", q, &sum); err != nil {
		return nil, err
	}
	var is issues
	if err := x.get("/clusters/"+esc(id)+"/issues", q, &is); err != nil {
		return nil, err
	}
	// The environment is the list's: the summary of a cluster does not carry it. It is context, not the
	// status: a list that cannot be read leaves it out.
	var list struct {
		Items []struct {
			ID          string `json:"id"`
			Environment string `json:"environment"`
			Priority    int    `json:"priority"`
			DiskTarget  int    `json:"disk_target"`
		}
	}
	_ = x.get("/clusters", nil, &list)
	sortIssues(is.Items)
	var scope string
	others := 0
	if rack, machine := a.str("rack"), a.str("machine"); rack != "" || machine != "" {
		p, err := placeBrokers(x, id, q, rack, machine)
		if err != nil {
			return nil, err
		}
		scope = p.label()
		kept := is.Items[:0:0]
		for _, it := range is.Items {
			if p.holds(it) {
				kept = append(kept, it)
			}
		}
		others, is.Items = len(is.Items)-len(kept), kept
	}
	type problem struct {
		ID       string           `json:"id"`
		Kind     string           `json:"kind"`
		Meaning  string           `json:"meaning,omitempty"`
		Severity string           `json:"severity"`
		Subject  string           `json:"subject,omitempty"`
		Total    int              `json:"total"`
		Counts   map[string]int64 `json:"counts,omitempty"`
		// ByVerdict counts the groups of stopped_with_lag by verdict.
		ByVerdict map[string]int `json:"by_verdict,omitempty"`
		Objects   []ref          `json:"objects,omitempty"`
		// Condition is what a threshold (rule_crossed) holds: its metric, comparator and value.
		Condition string `json:"condition,omitempty"`
		Link      string `json:"link"`
	}
	probs := []problem{}
	for i, it := range top(is.Items, 30) {
		lq := url.Values{"focus": {it.ID}}
		if v := q.Get("at"); v != "" {
			lq.Set("at", v)
		}
		// Eight objects for the ten most severe problems, four past them: a
		// cluster in trouble must still fit.
		n := 8
		if i >= 10 {
			n = 4
		}
		probs = append(probs, problem{ID: it.ID, Kind: it.Kind, Meaning: meanings[it.Kind], Severity: it.Severity, Subject: it.Subject, Total: it.Total,
			Counts: it.Counts, ByVerdict: it.ByVerdict, Objects: x.objects(id, it, top(it.Items, n)), Condition: it.Rule.condition(), Link: x.link("/c/"+esc(id), lq)})
	}
	ans := map[string]any{
		"cluster": id, "at": x.date(sum.At), "live": sum.Live, "counts": sum.Counts, "technical_topics": sum.Technical, "groups_stopped": sum.GroupsStopped,
		"collection_ok": sum.Collection.LastTopologyOK && sum.Collection.LastOffsetsOK && sum.Collection.PartialErrors == 0,
		"link":          x.link("/c/"+esc(id), q), "problems_total": len(is.Items),
	}
	if scope != "" {
		ans["scope"], ans["others"] = scope, others
	}
	for _, c := range list.Items {
		if c.ID == id {
			ans["environment"], ans["priority"] = c.Environment, c.Priority
			if c.DiskTarget > 0 {
				ans["disk_target_percent"] = c.DiskTarget
			}
		}
	}
	if q.Get("at") == "" {
		if proj := x.diskProjection(id); len(proj) > 0 {
			ans["disk_projection"] = proj
		}
	}
	if len(is.Operations) > 0 {
		ans["operations"] = is.Operations
	}
	if sum.Quorum != nil {
		ans["quorum_leader"], ans["voters"] = sum.Quorum.LeaderID, sum.Quorum.Voters
	}
	return fit(ans, "problems", probs), nil
}

// nextActions says what to look at first in the whole fleet, in the order of the home screen: Koncierge sorts, the tool
// only words and links.
func nextActions(x *exec, a args) (any, error) {
	limit := a.limit(20, 100)
	q := url.Values{"limit": {strconv.Itoa(limit)}}
	if v := a.str("environment"); v != "" {
		q.Set("env", v)
	}
	if v := a.str("q"); v != "" {
		q.Set("q", v)
	}
	var fleet struct {
		Actions struct {
			Items []struct {
				Cluster     string            `json:"cluster"`
				ClusterName string            `json:"cluster_name"`
				Environment string            `json:"environment"`
				Level       string            `json:"level"`
				ID          string            `json:"id"`
				Kind        string            `json:"kind"`
				Subject     string            `json:"subject"`
				Detail      string            `json:"detail"`
				Total       int               `json:"total"`
				Items       []json.RawMessage `json:"items"`
				Critical    bool              `json:"critical"`
				Unseen      bool              `json:"unseen"`
				Since       int64             `json:"since"`
				LastContact int64             `json:"last_contact"`
				Rule        *ruleOf           `json:"rule"`
				Focus       struct {
					Groups []string `json:"groups"`
				} `json:"focus"`
			} `json:"items"`
			Total int `json:"total"`
		} `json:"actions"`
	}
	if err := x.get("/fleet", q, &fleet); err != nil {
		return nil, err
	}
	type action struct {
		Rank        int    `json:"rank"`
		Cluster     string `json:"cluster"`
		Environment string `json:"environment"`
		// Level is high, to come (a risk with a deadline still ahead), medium or low.
		Level   string `json:"level"`
		Kind    string `json:"kind"`
		Meaning string `json:"meaning,omitempty"`
		Subject string `json:"subject,omitempty"`
		Total   int    `json:"total"`
		// Critical says that an object carries the mark critical; NotSeen that the line is about the cluster itself, which cannot be read.
		Critical    bool   `json:"critical,omitempty"`
		NotSeen     bool   `json:"cluster_not_seen,omitempty"`
		Since       string `json:"since,omitempty"`
		LastContact string `json:"last_contact,omitempty"`
		Objects     []ref  `json:"objects,omitempty"`
		Link        string `json:"link"`
	}
	levels := map[string]string{"severe": "high", "upcoming": "to come", "warn": "medium", "info": "low"}
	res := make([]action, 0, len(fleet.Actions.Items))
	for i, it := range fleet.Actions.Items {
		o := action{Rank: i + 1, Cluster: it.Cluster, Environment: it.Environment, Level: levels[it.Level], Kind: it.Kind, Meaning: meanings[it.Kind],
			Subject: it.Subject, Total: it.Total, Critical: it.Critical, NotSeen: it.Unseen, Link: x.link("/c/"+esc(it.Cluster), nil)}
		if it.Since > 0 {
			o.Since = x.date(it.Since)
		}
		if it.LastContact > 0 {
			o.LastContact = x.date(it.LastContact)
		}
		if !it.Unseen {
			o.Link = x.link("/c/"+esc(it.Cluster), url.Values{"focus": {it.ID}})
			o.Objects = x.objects(it.Cluster, issue{ID: it.ID, Kind: it.Kind, Rule: it.Rule}, top(it.Items, 3))
		}
		res = append(res, o)
	}
	return fit(map[string]any{"now": x.date(x.env.Now.UnixMilli()), "total": fleet.Actions.Total,
		"note": "in the order of the home screen: environment, clusters that cannot be seen, critical marks, then level (high, to come, medium, low); a risk to come is not a problem yet; cluster_not_seen says that Koncierge cannot read the cluster, not that it is ill."}, "actions", res), nil
}

// diskProjection reads the trend of the disk of each broker (the objective of the cluster, and full): empty when the projection is off
// or has nothing to say.
func (x *exec) diskProjection(cluster string) []map[string]any {
	var sat struct {
		At    int64 `json:"at"`
		Items []struct {
			Scope      string   `json:"scope"`
			Name       string   `json:"name"`
			Status     string   `json:"status"`
			FullOn     int64    `json:"full_on"`
			FullBasis  string   `json:"full_basis"`
			TargetDays *float64 `json:"target_days"`
		} `json:"items"`
	}
	if err := x.get("/clusters/"+esc(cluster)+"/saturation", nil, &sat); err != nil {
		return nil
	}
	var out []map[string]any
	for _, it := range sat.Items {
		if it.Scope != "broker" {
			continue
		}
		o := map[string]any{"broker": it.Name, "status": it.Status}
		if it.FullOn > 0 {
			// The one date that every page tells: the nearer of the last day and of the week.
			o["days_to_full"] = max(float64(it.FullOn-sat.At)/86_400_000, 0)
			o["full_on"] = x.date(it.FullOn)
			o["full_basis"] = it.FullBasis
		}
		if it.TargetDays != nil {
			o["days_to_objective"] = *it.TargetDays
		}
		out = append(out, o)
	}
	return top(out, 40)
}

// holds says whether a problem is about the place: it names the rack or the machine, or one of their brokers.
func (p place) holds(it issue) bool {
	f := it.Focus
	if (p.kind == "rack" && strings.EqualFold(f.Rack, p.name)) || (p.kind == "machine" && strings.EqualFold(f.Machine, p.name)) {
		return true
	}
	return slices.ContainsFunc(f.Brokers, func(b int32) bool { return slices.Contains(p.ids, b) })
}
