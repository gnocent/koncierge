package diag

import (
	"cmp"
	"encoding/json"
	"iter"
	"maps"
	"slices"
	"strconv"

	"koncierge/internal/source"
)

// Severities of an issue.
const (
	Severe = "severe"
	Warn   = "warn"
	Info   = "info"
)

// Kinds of issue. The first three are causes: they take the partitions they
// explain, so that one lost machine is one line and not thousands.
const (
	KindRackLost    = "rack_lost"
	KindMachineLost = "machine_lost"
	KindBrokerLost  = "broker_lost"
	// KindBrokerMute: a broker that is still in the metadata said nothing within the delay of a
	// step of the collection, and is set aside until its next cycle (muteIssues). Not a cause: it
	// explains no partition.
	KindBrokerMute     = "broker_mute"
	KindOffline        = "partitions_offline"
	KindUnderMinISR    = "under_min_isr"
	KindOutOfISR       = "replicas_out_of_isr"
	KindReassignment   = "reassignment"
	KindExposedBroker  = "exposed_broker"
	KindExposedMachine = "exposed_machine"
	KindExposedRack    = "exposed_rack"
	KindStoppedWithLag = "stopped_with_lag"
	KindGrowingLag     = "growing_lag"
	// KindGroupLate: a group that reads is as late as the state to treat (judge) and no other problem of the lag names it.
	KindGroupLate     = "group_late"
	KindRetentionRisk = "retention_risk"
	KindNoReader      = "no_reader"
	KindDiskFull      = "disk_full"
	KindDiskImbalance = "disk_imbalance"
	// KindDiskSaturation: the trend of the disk of some brokers fills it within the delay of
	// alerts.saturation_days (saturation.go).
	KindDiskSaturation         = "disk_saturation"
	KindCollectionFailed       = "collection_failed"
	KindCollectionPartial      = "collection_partial"
	KindStorageFailed          = "storage_failed"
	KindMovePaused             = "move_paused"
	KindReplayPaused           = "replay_paused"
	KindConnectorFailed        = "connector_failed"
	KindConnectUnreachable     = "connect_unreachable"
	KindConnectTasksUnassigned = "connect_tasks_unassigned"
	KindConnectWorkerUnusable  = "connect_worker_unusable"
	KindConnectorDLQ           = "connector_dlq"
	// KindMetadataLogUnreadable: the cluster declares its controllers and the log of the metadata cannot be read (the
	// controller refuses the account, or does not answer): the events keep the dates of the captures, as without it.
	// The subject is the right that is missing, when it is that.
	KindMetadataLogUnreadable = "metadata_log_unreadable"
	// KindQuorumUnreadable: the cluster is KRaft and its quorum has not been read for three cycles, one when it refuses the request (source.QuorumUnreadable):
	// the controllers are not watched. The subject is the right that is missing, when the cluster refuses the request.
	KindQuorumUnreadable = "quorum_unreadable"
	// KindGroupStuck: a group with members does not move on a partition it holds that lags (stuck.go).
	KindGroupStuck = "group_stuck"
	// KindRuleCrossed: a threshold of alerts.rules holds, and has held for its duration (rules.go).
	KindRuleCrossed = "rule_crossed"
	// KindProducerSilent: topics usually written to that nothing has written to for longer than
	// their silence (alerts.producer_silent, silent.go).
	KindProducerSilent = "producer_silent"
	// KindFutureTimestamp: topics where a message dated in the future holds back the purge by age (alerts.future_timestamp.ahead,
	// future.go). The items are the topics: Value is the date from which the purge goes on (ms), Of the partitions that hold one.
	KindFutureTimestamp = "future_timestamp"
	// KindControllerLost: dedicated KRaft controllers that the quorum shows out of reach (controller.go).
	KindControllerLost = "controller_lost"
	// KindControllersActive: two controllers or more say that they are the active one in fresh readings of
	// their agents (controller.go).
	KindControllersActive = "controllers_active"
	// KindGroupEmptied: a group that read and committed within the last 24 hours has had no member for 15
	// minutes or more, and lags nowhere (emptied.go).
	KindGroupEmptied = "group_emptied"
	// KindBrokerFenced: a broker that the metadata no longer lists and that answers when Koncierge reaches it
	// directly: isolated from its controller, not lost (fenced.go). A cause like broker_lost, which it replaces.
	KindBrokerFenced = "broker_fenced"
	// KindClusterChanged: the address answers for another Kafka cluster id than the one the history keeps since the
	// first contact (cluster_changed.go). It stands in the place of collection_failed while the state lasts.
	KindClusterChanged = "cluster_changed"
	// KindReadingIncomplete: the last reading of the topology lists fewer topics or partitions than another broker
	// holds, as a broker that lags behind its peers would serve it (incomplete.go). Alertable, unlike collection_partial.
	KindReadingIncomplete = "reading_incomplete"
	// KindGroupNoPosition: a group has members on a topic that is written to and has committed nothing on it, for longer than
	// the grace of the collector (noposition.go): typically a consumer kept on a topic deleted and made again.
	KindGroupNoPosition = "group_no_position"
)

// What the items of an issue name.
const (
	ItemsTopics = "topics"
	ItemsGroups = "groups"
)

// ItemsOf says what the items of a kind of issue name: topics, groups, or
// nothing a team can own (brokers, disks, the collection itself, and the
// connectors, which no team owns yet: they are the subject of their issues, not
// the items).
func ItemsOf(kind string) string {
	switch kind {
	case KindRackLost, KindMachineLost, KindBrokerLost, KindBrokerFenced, KindOffline, KindUnderMinISR, KindOutOfISR, KindReassignment,
		KindExposedBroker, KindExposedMachine, KindExposedRack, KindNoReader, KindProducerSilent, KindFutureTimestamp,
		KindStreamsSingleCopy, KindStreamsNotCompacted, KindStreamsNotPurged:
		return ItemsTopics
	case KindStoppedWithLag, KindGrowingLag, KindGroupLate, KindRetentionRisk, KindRebalancing, KindGroupStuck, KindGroupNoPosition, KindGroupEmptied, KindGroupCoordinatorLost, KindMembersUnbalanced, KindEagerRebalances, KindMemberLagging:
		return ItemsGroups
	}
	return ""
}

// Thresholds of the disk rules, in fraction of the disk used.
// DiskSpread is the gap between the fullest and the emptiest broker over which the disks are unbalanced.
const DiskSpread = 0.20

const (
	DiskFullWarn   = 0.85
	diskFullSevere = 0.95
	DiskFullSevere = diskFullSevere
	diskSpread     = DiskSpread
)

// Thresholds of the retention rule: how much of the retention a delay may
// use, and how close an active consumer may come to it.
const (
	retentionShare  = 0.8
	retentionUrgent = 15 * 60 * 1000 // ms
)

// maxItems bounds the detail of an issue; Total keeps the real number.
const maxItems = 50

// Issue is one line of the home screen. Kind and the counters are what the
// interface words; nothing here is text for a reader.
type Issue struct {
	// ID is stable from a reading to the next: kind and subject (and the scope
	// of a rack or a machine of late replicas, whose name could be a broker's).
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Severity string `json:"severity"`
	Subject  string `json:"subject,omitempty"`
	// Focus is what a click highlights.
	Focus  Focus  `json:"focus"`
	Counts Counts `json:"counts"`
	// Items are the objects concerned, worst first, at most maxItems.
	Items []Item `json:"items,omitempty"`
	// Total is the number of objects, Items being cut at maxItems.
	Total int `json:"total"`
	// Objects are the names of all the objects, sorted, before the cut of Items; filled only when the pass has a root
	// problem (Input.KeepObjects), and by the kinds that the correlation of the alerts judges. Left out of the answers.
	Objects []string `json:"-"`
	// Link is the root problem this one coincides with, set by Correlate; nil when none. Left out of the answers.
	Link *LinkTo `json:"-"`
	// Linked, on a root problem, are the problems that coincide with it, said by the answer of the problems of a cluster.
	Linked []LinkedIssue `json:"linked,omitempty"`
	// Teams are the teams that own one of the objects, counted before the cut: the alerts
	// go to them. Left out of the answers; empty without Input.Teams.
	Teams []string `json:"-"`
	// Levels is the gravity of each object of the problem, set by the rule before the cut of Items, when the objects do not all
	// share the gravity of the problem (a disk at 92 % and one at 97 %); empty: LevelsOf takes the objects of Focus at the problem's.
	// Left out of the answers.
	Levels []ObjLevel `json:"-"`
	// Detail is the start of what went wrong, as the system says it: the trace of a
	// connector that failed, the reason a Connect cluster does not answer.
	Detail string `json:"detail,omitempty"`
	// Since is when it began, Unix ms; 0 when unknown.
	Since int64 `json:"since,omitempty"`
	// Cause is, for storage_failed, what the Subject (the error as the system says it) is the case of when the
	// interface can say it better: CauseDiskFull. Empty for any other error.
	Cause string `json:"cause,omitempty"`
	// Disk is, for storage_failed on a full disk, where the history is kept and the room left there.
	Disk *DiskInfo `json:"disk,omitempty"`
	// ValuesAt is, for broker_mute, the date of the last topology cycle that heard the broker
	// (Unix ms): the age of the figures shown of it; 0 when no cycle came before.
	ValuesAt int64 `json:"values_at,omitempty"`
	// Rule is the threshold that a problem of the kind rule_crossed comes from.
	Rule *RuleInfo `json:"rule,omitempty"`
	// Writes is, for the threshold slow_writes, what makes the writes wait, as the route of the writes says it.
	Writes *WritesInfo `json:"writes,omitempty"`
	// WithinMs is, for cert_expiring, how long before its end a certificate is told (alerts.certificates.warn), in ms.
	WithinMs int64 `json:"within_ms,omitempty"`
	// ELR is, for broker_lost, broker_fenced, partitions_offline and under_min_isr, what the eligible leader
	// replicas say of their offline and under-min-ISR partitions; nil when none was read.
	ELR *ELRInfo `json:"elr,omitempty"`
	// ClusterChange is, for cluster_changed, the id the history keeps and the one the address answers with.
	ClusterChange *ClusterChangeInfo `json:"cluster_change,omitempty"`
	// Reading is, for reading_incomplete, what the reading lacks and the broker that holds it.
	Reading *ReadingInfo `json:"reading,omitempty"`
	// Departure is, for broker_lost, machine_lost and rack_lost, how the brokers left, when the journal of events says it.
	Departure *DepartureInfo `json:"departure,omitempty"`
	// Releases are, for brokers_versions_mixed, the versions the brokers run (those read), for the words of the diagnosis. Left out of the answers.
	Releases []BrokerRelease `json:"-"`
	// Quorum is, for controller_lost, how many voters of the quorum answer out of how many.
	Quorum *QuorumInfo `json:"quorum,omitempty"`
	// ByVerdict is, for stopped_with_lag, how many of its groups have each verdict (Verdict* of
	// verdict.go), counted before the cut of the items: the groups that nobody reads and that lag are
	// stopped, caught by the retention, or not told.
	ByVerdict map[string]int `json:"by_verdict,omitempty"`
}

// DiskInfo is the data directory of the history (server.data_dir), told to the operators of the cluster only (Path is
// empty for the others), and the bytes a process without privileges can still write there; Free is nil when the system
// cannot tell.
type DiskInfo struct {
	Path string `json:"path,omitempty"`
	Free *int64 `json:"free,omitempty"`
}

// CauseDiskFull is the Cause of a storage_failed whose write was refused for want of room.
const CauseDiskFull = "disk_full"

// Focus names what an issue is about on the map and on the flows.
type Focus struct {
	Rack    string   `json:"rack,omitempty"`
	Machine string   `json:"machine,omitempty"`
	Brokers []int32  `json:"brokers,omitempty"`
	Topics  []string `json:"topics,omitempty"`
	Groups  []string `json:"groups,omitempty"`
}

// Counts are the figures of an issue.
type Counts struct {
	Brokers         int   `json:"brokers,omitempty"`
	Partitions      int   `json:"partitions,omitempty"`
	UnderReplicated int   `json:"under_replicated,omitempty"`
	UnderMinISR     int   `json:"under_min_isr,omitempty"`
	Offline         int   `json:"offline,omitempty"`
	Lag             int64 `json:"lag,omitempty"`
	// FailedTasks counts the tasks of a connector that failed.
	FailedTasks int `json:"failed_tasks,omitempty"`
	// DeadLetters counts the entries a sink put in its dead letter queue in the last hour.
	DeadLetters int64 `json:"dead_letters,omitempty"`
}

// Item is one object of an issue with its figure (partitions, lag, bytes).
type Item struct {
	Name  string `json:"name"`
	Value int64  `json:"value,omitempty"`
	// Reading is the value of an object in the unit of its metric, for the kind rule_crossed:
	// a ratio or a rate is not a whole number. Zero is a value there, hence the pointer.
	Reading *float64 `json:"reading,omitempty"`
	// Ref and Change, for a relative rule (rule_crossed with vs): the reference the reading is
	// compared with, in the unit of the metric, and the variation from it, in %.
	Ref    *float64 `json:"reference,omitempty"`
	Change *float64 `json:"change,omitempty"`
	// Added are the values of the conditions added to the rule (RuleInfo.And), in their order, for the kind rule_crossed;
	// a pointer: an Item stays comparable.
	Added *[]float64 `json:"added,omitempty"`
	// Unmeasured, for rule_crossed: the object is still in the problem but no value of it is read now (Reading is the last one);
	// MeasuredAt is the date of that value (ms), left out when not known.
	Unmeasured bool  `json:"unmeasured,omitempty"`
	MeasuredAt int64 `json:"measured_at,omitempty"`
	// Timed says that Value is a figure whose zero is told, not left out: the hours left before
	// a disk is full, which a disk full now has none of.
	Timed bool `json:"-"`
	// Stalled and Of, for group_stuck: the partitions of the group that do not move, out of those its
	// members hold (the topics, when only the captures judge). Since is the instant from which the
	// oldest of them does not move, Unix ms.
	Stalled int   `json:"stalled,omitempty"`
	Of      int   `json:"of,omitempty"`
	Since   int64 `json:"since,omitempty"`
	// StalledTopics says that Stalled and Of count topics: only the captures judged the group.
	StalledTopics bool `json:"stalled_topics,omitempty"`
	// Parts and Latest, for future_timestamp: the numbers of the partitions of the topic that hold a message in the future (a pointer: an
	// Item stays comparable) and the date of the latest of those messages (ms). Counts.Partitions of the issue adds them up over all topics.
	Parts  *[]int32 `json:"partitions,omitempty"`
	Latest int64    `json:"latest,omitempty"`
	// Topics, for group_no_position: the topics of the group on which it has no position (Value counts them). A pointer,
	// as Group is: an Item stays comparable.
	Topics *[]string `json:"topics,omitempty"`
	// Broker and Cause, for group_coordinator_lost: the broker that coordinated the group at the last reading that listed it (left
	// out when not known) and why it is not listed (CoordNoLeader, CoordAside); Cause is also, for members_unbalanced, the cause of
	// the unbalance (CausePartitions, CauseAssignment) or "idle", Value then being the factor of the busiest member in hundredths
	// and Reading the factor.
	Broker *int32 `json:"broker,omitempty"`
	Cause  string `json:"cause,omitempty"`
	// Trend, NetPct and DrainMs, for the problems of the lag (growing_lag, stopped_with_lag, retention_risk): the slope of the lag
	// of the group, its net speed in % of what is produced (positive: it rises) and the time it needs to empty in ms, all read in the
	// catch-up of the group (lagtrend.go), absent when it has none; Since says when the rise began, for growing_lag and stopped_with_lag.
	Trend   string   `json:"trend,omitempty"`
	NetPct  *float64 `json:"net_pct,omitempty"`
	DrainMs int64    `json:"drain_ms,omitempty"`
	// DrainAt is the hour it empties at: the date of the reading of the offsets that the figures stand on plus DrainMs (Unix ms),
	// set by whoever knows that date (the cluster), nothing extrapolated. Stopped says that nothing reads the group (no member, no
	// commit, a speed of 0): the screens say « no reading », not the net speed of a lag that grows by all of what is produced.
	DrainAt int64 `json:"drain_at,omitempty"`
	Stopped bool  `json:"stopped,omitempty"`
	// Verdict, for stopped_with_lag: the verdict of the group, the word the list of the groups says of it.
	Verdict string `json:"verdict,omitempty"`
	// SilenceMs, for producer_silent: the silence that applied to the topic, in ms (Value is how long it has been silent).
	SilenceMs int64 `json:"silence_ms,omitempty"`
	// Lagging, for group_member_lagging: the members that are behind, by id, with the date (ms) they were first seen so (Value
	// counts them, Since is the oldest). A pointer, as Topics is: an Item stays comparable.
	Lagging *map[string]int64 `json:"lagging,omitempty"`
	// LongestMs, for group_rebalancing: the longest rebalance of the window, in ms.
	LongestMs int64 `json:"longest_ms,omitempty"`
	// Overrun and Next, for retention_risk: how many partitions of the group the retention has already
	// caught (their start is past the position), and the closest date at which it will catch another,
	// within 6 hours (live only; absent when the series do not say).
	Overrun int       `json:"overrun,omitempty"`
	Next    *Deadline `json:"next,omitempty"`
	// Source, For, Subject, Role, NotAfter, Expired and Group, for cert_expiring (certs.go): the kind of
	// source of the certificate (broker, controller, registry, connect, agent, client, authority), what a
	// file serves, the subject and the role in its chain of the certificate that ends first, its end
	// (Unix ms), whether that is past, whether it is past or within alerts.certificates.severe, and, for targets that end together, how many they are (Name is the
	// first of them).
	Source   string     `json:"source,omitempty"`
	For      string     `json:"for,omitempty"`
	Subject  string     `json:"subject,omitempty"`
	Role     string     `json:"role,omitempty"`
	NotAfter int64      `json:"not_after,omitempty"`
	Expired  bool       `json:"expired,omitempty"`
	Severe   bool       `json:"severe,omitempty"`
	Group    *CertGroup `json:"group,omitempty"`
	// Measure is the figure of the object said with its unit (measure.go); nil when the problem has none.
	Measure *Measure `json:"measure,omitempty"`
}

// Measure is what one object of a problem measures. What names the quantity (age, unread, used...), Unit its unit;
// Metric, Ref and Change go with a rule (what "metric").
type Measure struct {
	What   string   `json:"what"`
	Value  float64  `json:"value"`
	Unit   string   `json:"unit"`
	Metric string   `json:"metric,omitempty"`
	Ref    *float64 `json:"ref,omitempty"`
	Change *float64 `json:"change,omitempty"`
	// Low says, for a rule, that the smaller the value, the worse.
	Low bool `json:"low,omitempty"`
	// Silent says, for a rule, that the value is the last one read, no longer measured; At is when it was read (ms), absent when not known.
	Silent bool  `json:"silent,omitempty"`
	At     int64 `json:"at,omitempty"`
}

// CertGroup is what several targets that end together are: how many, and the first of them by name.
type CertGroup struct {
	Count   int      `json:"count"`
	Targets []string `json:"targets"`
}

// Deadline is a date at which the retention will catch the reading of a group on a partition, Unix ms.
type Deadline struct {
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
	At        int64  `json:"at"`
	// BySize says that the purge by the size of the topic (retention.bytes) is what makes it, not the age of the
	// messages. Live only, never stored.
	BySize bool `json:"-"`
}

// MarshalJSON writes the zero Value of a timed item, which omitempty would leave out.
func (i Item) MarshalJSON() ([]byte, error) {
	type plain Item
	if !i.Timed || i.Value != 0 {
		return json.Marshal(plain(i))
	}
	return json.Marshal(struct {
		plain
		Value int64 `json:"value"`
	}{plain: plain(i)})
}

func strconvID(id int32) string { return strconv.Itoa(int(id)) }

// rank orders the severities, worst first.
var rank = map[string]int{Severe: 0, Warn: 1, Info: 2}

// Worse says whether severity a is worse than b.
func Worse(a, b string) bool { return rank[a] < rank[b] }

// Issues reads what is wrong, severe first. A partition is counted once: a
// lost broker explains it, and it does not come back in the generic lines.
func Issues(in Input) []Issue {
	l := newLayout(in)
	var out []Issue
	explained := make(map[string]bool)
	out = append(out, causes(in, l, explained)...)
	in.KeepObjects = in.KeepObjects || hasRoot(out)
	out = append(out, muteIssues(in, l)...)
	if iss, ok := controllerLostIssue(in, l); ok {
		out = append(out, iss)
	}
	if iss, ok := controllersActiveIssue(in); ok {
		out = append(out, iss)
	}
	out = append(out, partitions(in, l, explained)...)
	out = append(out, exposed(in, l)...)
	out = append(out, groups(in)...)
	if iss, ok := emptiedIssue(in); ok {
		out = append(out, iss)
	}
	if iss, ok := coordinatorLostIssue(in); ok {
		out = append(out, iss)
	}
	if iss, ok := noReader(in); ok {
		out = append(out, iss)
	}
	out = append(out, disks(in, l)...)
	out = append(out, logDirIssues(in, l)...)
	if iss, ok := saturationIssue(in); ok {
		out = append(out, iss)
	}
	if iss, ok := producerSilentIssue(in); ok {
		out = append(out, iss)
	}
	if iss, ok := futureIssue(in); ok {
		out = append(out, iss)
	}
	locate(in, out)
	slices.SortStableFunc(out, func(a, b Issue) int {
		return cmp.Or(cmp.Compare(rank[a.Severity], rank[b.Severity]), cmp.Compare(b.Total, a.Total), cmp.Compare(a.ID, b.ID))
	})
	return out
}

// locate gives the issues about topics the brokers holding them, so that a
// click can light them on the map.
func locate(in Input, issues []Issue) {
	wanted := map[string][]*Issue{}
	for i := range issues {
		if iss := &issues[i]; len(iss.Focus.Brokers) == 0 {
			for _, topic := range iss.Focus.Topics {
				wanted[topic] = append(wanted[topic], iss)
			}
		}
	}
	if len(wanted) == 0 {
		return
	}
	found := map[*Issue]map[int32]bool{}
	for i := range in.Topology.Topics {
		tp := &in.Topology.Topics[i]
		for _, iss := range wanted[tp.Name] {
			if found[iss] == nil {
				found[iss] = map[int32]bool{}
			}
			for j := range tp.Partitions {
				for _, r := range tp.Partitions[j].Replicas {
					found[iss][r] = true
				}
			}
		}
	}
	for iss, ids := range found {
		for id := range ids {
			iss.Focus.Brokers = append(iss.Focus.Brokers, id)
		}
		slices.Sort(iss.Focus.Brokers)
	}
}

// cause is a set of lost brokers seen as one failure.
type cause struct {
	kind, subject string
	severity      string // Severe when empty
	since         int64
	focus         Focus
	counts        Counts
	elr           elrTally
	byTopic       map[string]int
	topicBad      map[string]bool // topics that lost a partition's leader or fell under min.insync (bad); the others only left the ISR (warn)
}

// causes groups the lost brokers by the widest domain lost whole, then
// charges each affected partition to its cause.
func causes(in Input, l *layout, explained map[string]bool) []Issue {
	var found []*cause
	of := map[int32]*cause{}
	take := func(c *cause, ids []int32) {
		c.focus.Brokers, c.counts.Brokers = ids, len(ids)
		c.byTopic, c.topicBad = map[string]int{}, map[string]bool{}
		found = append(found, c)
		for _, id := range ids {
			of[id] = c
		}
	}
	lostAll := func(ids []int32) bool {
		for _, id := range ids {
			if !l.brokers[id].lost || l.brokers[id].fenced {
				return false
			}
		}
		return len(ids) > 0
	}
	racks, machines := l.domains()
	if len(racks) > 1 {
		for _, rack := range racks {
			// A rack of one machine that stops is, far more likely, a
			// machine that stopped: the next loop words it so.
			if ids := l.members(ScopeRack, rack); rack != "" && lostAll(ids) && l.spansMachines(ids) {
				take(&cause{kind: KindRackLost, subject: rack, focus: Focus{Rack: rack}}, ids)
			}
		}
	}
	for _, m := range machines {
		ids := l.members(ScopeMachine, m)
		if len(ids) > 1 && of[ids[0]] == nil && lostAll(ids) {
			take(&cause{kind: KindMachineLost, subject: m, focus: Focus{Machine: m}}, ids)
		}
	}
	for _, id := range l.ids {
		if l.brokers[id].fenced && of[id] == nil {
			take(fencedCause(in, l, id), []int32{id})
		} else if l.brokers[id].lost && of[id] == nil {
			take(&cause{kind: KindBrokerLost, subject: strconvID(id), focus: Focus{Machine: l.brokers[id].machine}}, []int32{id})
		}
	}
	if len(found) == 0 {
		return nil
	}
	bounded := in.Topology.MinBounded()
	for i := range in.Topology.Topics {
		tp := &in.Topology.Topics[i]
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			var c *cause
			for _, r := range p.Replicas {
				if c = of[r]; c != nil {
					break
				}
			}
			if c == nil {
				continue
			}
			explained[source.PartitionKey(tp.Name, p.ID)] = true
			c.counts.Partitions++
			c.byTopic[tp.Name]++
			h := p.Health(tp.MinISR, bounded)
			switch {
			case h.Offline:
				c.counts.Offline++
			case h.UnderReplicated:
				c.counts.UnderReplicated++
			}
			if h.UnderMin {
				c.counts.UnderMinISR++
			}
			if h.Offline || h.UnderMin {
				c.elr.add(p)
				c.topicBad[tp.Name] = true
			}
		}
	}
	out := make([]Issue, 0, len(found))
	for _, c := range found {
		teams := in.ownersOf(c.kind, maps.Keys(c.byTopic))
		items, total := topItems(c.byTopic)
		c.focus.Topics = names(items)
		// A lost broker is an incident even when no partition is at risk yet:
		// the next failure is the one that loses data.
		out = append(out, Issue{ID: c.kind + ":" + c.subject, Kind: c.kind, Severity: cmp.Or(c.severity, Severe), Since: c.since, Subject: c.subject, Focus: c.focus, Counts: c.counts, Items: items, Total: total, Teams: teams, ELR: c.elr.info(), Levels: c.levels()})
	}
	return out
}

// levels is the gravity of each object of a lost (or fenced) cause, over all its topics, before the cut of its items: the
// lost brokers (and the rack or machine lost whole) are bad; a topic is bad when a partition is offline or under min.insync,
// warn when it only left the ISR. A fenced broker is bad itself and colors only the topics that have a partition offline or under min.insync (the rest is a fact of the broker only).
func (c *cause) levels() []ObjLevel {
	ids := make([]string, len(c.focus.Brokers))
	for i, id := range c.focus.Brokers {
		ids[i] = strconvID(id)
	}
	out := ObjLevels(ObjBroker, LevelBad, ids)
	switch c.kind {
	case KindRackLost:
		out = append(out, ObjLevel{ObjRack, c.subject, LevelBad})
	case KindMachineLost:
		out = append(out, ObjLevel{ObjMachine, c.subject, LevelBad})
	}
	for _, t := range slices.Sorted(maps.Keys(c.byTopic)) {
		st := LevelWarn
		if c.kind == KindBrokerFenced && !c.topicBad[t] {
			continue // a fenced broker colors no topic by itself, only a partition left offline or under min.insync does
		}
		if c.topicBad[t] {
			st = LevelBad
		}
		out = append(out, ObjLevel{ObjTopic, t, st})
	}
	return out
}

// topItems sorts a count by object, biggest first, and cuts it at maxItems.
func topItems(byName map[string]int) ([]Item, int) {
	items := make([]Item, 0, len(byName))
	for name, n := range byName {
		items = append(items, Item{Name: name, Value: int64(n)})
	}
	return sortItems(items)
}

// hasRoot says that a problem that the others can coincide with is there (a root, see Roots).
func hasRoot(issues []Issue) bool { return len(Roots(issues)) > 0 }

// objectsOf gives the names of all the items, sorted, when the pass keeps them (Input.KeepObjects); call it before sortItems cuts them.
func (in Input) objectsOf(items []Item) []string {
	if !in.KeepObjects {
		return nil
	}
	out := make([]string, len(items))
	for i := range items {
		out[i] = items[i].Name
	}
	slices.Sort(out)
	return out
}

func sortItems(items []Item) ([]Item, int) {
	slices.SortFunc(items, func(a, b Item) int { return cmp.Or(cmp.Compare(b.Value, a.Value), cmp.Compare(a.Name, b.Name)) })
	return items[:min(len(items), maxItems)], len(items)
}

// ownersOf names the teams that own one of the objects of an issue of that kind, among
// all of them: the items are cut at maxItems, and a team that owns only an object
// that was cut has to hear of it all the same. None without Input.Teams.
func (in Input) ownersOf(kind string, objects iter.Seq[string]) []string {
	if in.Teams == nil {
		return nil
	}
	var owner func(string) string
	switch ItemsOf(kind) {
	case ItemsTopics:
		owner = in.Teams.Topic
	case ItemsGroups:
		owner = in.Teams.Group
	default:
		return nil
	}
	seen := map[string]bool{}
	for name := range objects {
		if team := owner(name); team != "" {
			seen[team] = true
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

func nameSeq(items []Item) iter.Seq[string] {
	return func(yield func(string) bool) {
		for i := range items {
			if !yield(items[i].Name) {
				return
			}
		}
	}
}

func names(items []Item) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.Name
	}
	return out
}

// partitions reads the partition problems no lost broker explains.
func partitions(in Input, l *layout, explained map[string]bool) []Issue {
	offline, underMin, moving := map[string]int{}, map[string]int{}, map[string]int{}
	behind := map[int32]map[string][]int32{} // the partitions that each broker lags on, by topic
	nOffline, nMin, nMoving := 0, 0, 0
	var elrOffline, elrMin elrTally
	bounded := in.Topology.MinBounded()
	for i := range in.Topology.Topics {
		tp := &in.Topology.Topics[i]
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			if len(p.Adding)+len(p.Removing) > 0 {
				moving[tp.Name]++
				nMoving++
				continue // a reassignment goes through that state
			}
			if explained[source.PartitionKey(tp.Name, p.ID)] {
				continue
			}
			h := p.Health(tp.MinISR, bounded)
			if h.Offline {
				offline[tp.Name]++
				nOffline++
				elrOffline.add(p)
				continue
			}
			if h.UnderMin {
				underMin[tp.Name]++
				nMin++
				elrMin.add(p)
			}
			for _, r := range p.Replicas {
				if !slices.Contains(p.ISR, r) {
					if behind[r] == nil {
						behind[r] = map[string][]int32{}
					}
					behind[r][tp.Name] = append(behind[r][tp.Name], p.ID)
				}
			}
		}
	}
	var out []Issue
	if nOffline > 0 {
		teams := in.ownersOf(KindOffline, maps.Keys(offline))
		items, total := topItems(offline)
		out = append(out, Issue{ID: KindOffline, Kind: KindOffline, Severity: Severe, Levels: ObjLevels(ObjTopic, LevelBad, slices.Sorted(maps.Keys(offline))), Focus: Focus{Topics: names(items)}, Counts: Counts{Partitions: nOffline, Offline: nOffline}, Items: items, Total: total, Teams: teams, ELR: elrOffline.info()})
	}
	if nMin > 0 {
		teams := in.ownersOf(KindUnderMinISR, maps.Keys(underMin))
		items, total := topItems(underMin)
		out = append(out, Issue{ID: KindUnderMinISR, Kind: KindUnderMinISR, Severity: Severe, Levels: ObjLevels(ObjTopic, LevelBad, slices.Sorted(maps.Keys(underMin))), Focus: Focus{Topics: names(items)}, Counts: Counts{Partitions: nMin, UnderMinISR: nMin}, Items: items, Total: total, Teams: teams, ELR: elrMin.info()})
	}
	out = append(out, lateReplicas(in, l, behind)...)
	if nMoving > 0 {
		teams := in.ownersOf(KindReassignment, maps.Keys(moving))
		items, total := topItems(moving)
		out = append(out, Issue{ID: KindReassignment, Kind: KindReassignment, Severity: Info, Focus: Focus{Topics: names(items)}, Counts: Counts{Partitions: nMoving}, Items: items, Total: total, Teams: teams})
	}
	return out
}

// lateReplicas turns the replicas out of the ISR, counted by late broker and
// topic, into one line for each broker that lags alone and one for the brokers
// that lag together: a rack coming back is one cause, not a line for each of
// its hundred brokers. Brokers are together when they share a rack (when the
// cluster has several, else a machine); when they all sit on one machine, that
// machine is the subject. The items are the topics in every case, and the
// brokers are in Focus and in Counts.Brokers.
func lateReplicas(in Input, l *layout, behind map[int32]map[string][]int32) []Issue {
	racks, _ := l.domains()
	type domain struct{ scope, name string }
	together := map[domain][]int32{}
	for id := range behind {
		d := domain{ScopeMachine, l.brokers[id].machine}
		if rack := l.brokers[id].rack; len(racks) > 1 && rack != "" {
			d = domain{ScopeRack, rack}
		}
		together[d] = append(together[d], id)
	}
	var out []Issue
	for d, ids := range together {
		slices.Sort(ids)
		// The items count replicas; the counters count the partitions, once each, however many of their replicas lag here.
		byTopic := map[string]int{}
		distinct := map[string]map[int32]bool{}
		n := 0
		for _, id := range ids {
			for topic, parts := range behind[id] {
				byTopic[topic] += len(parts)
				if distinct[topic] == nil {
					distinct[topic] = map[int32]bool{}
				}
				for _, p := range parts {
					if !distinct[topic][p] {
						distinct[topic][p] = true
						n++
					}
				}
			}
		}
		teams := in.ownersOf(KindOutOfISR, maps.Keys(byTopic))
		items, total := topItems(byTopic)
		iss := Issue{Kind: KindOutOfISR, Severity: Warn, Levels: append(brokerLevels(LevelWarn, ids), ObjLevels(ObjTopic, LevelWarn, slices.Sorted(maps.Keys(byTopic)))...), Focus: Focus{Brokers: ids, Topics: names(items)}, Counts: Counts{Partitions: n, UnderReplicated: n}, Items: items, Total: total, Teams: teams}
		switch machine := l.brokers[ids[0]].machine; {
		case len(ids) == 1:
			iss.ID, iss.Subject = KindOutOfISR+":"+strconvID(ids[0]), strconvID(ids[0])
		case d.scope == ScopeRack && l.spansMachines(ids):
			iss.Subject, iss.Focus.Rack, iss.Counts.Brokers = d.name, d.name, len(ids)
			iss.ID = KindOutOfISR + ":" + ScopeRack + ":" + d.name // a rack may be named like a broker
			iss.Levels = append(iss.Levels, ObjLevel{ObjRack, d.name, LevelWarn})
		default:
			iss.Subject, iss.Focus.Machine, iss.Counts.Brokers = machine, machine, len(ids)
			iss.ID = KindOutOfISR + ":" + ScopeMachine + ":" + machine
			iss.Levels = append(iss.Levels, ObjLevel{ObjMachine, machine, LevelWarn})
		}
		out = append(out, iss)
	}
	return out
}

// exposed lists the topics that the loss of one domain would take down or
// put under min.insync.replicas, by their weakest level: it reads the
// replicas and not the ISR, so that it does not change during an incident.
func exposed(in Input, l *layout) []Issue {
	level := exposedLevels(in, l)
	var out []Issue
	for _, kind := range []string{KindExposedBroker, KindExposedMachine, KindExposedRack} {
		topics := level[kind]
		if len(topics) == 0 {
			continue
		}
		items := make([]Item, len(topics))
		for i, name := range topics {
			items[i] = Item{Name: name}
		}
		teams := in.ownersOf(kind, nameSeq(items))
		items, total := sortItems(items)
		out = append(out, Issue{ID: kind, Kind: kind, Severity: Warn, Focus: Focus{Topics: names(items)}, Items: items, Total: total, Teams: teams})
	}
	return out
}

// ExposedTopics gives all the topics of an exposure problem (exposed_broker, exposed_machine, exposed_rack), by their name: the
// list that Items cuts at maxItems, whole.
func ExposedTopics(in Input, kind string) []string {
	if in.Topology == nil {
		return nil
	}
	out := slices.Clone(exposedLevels(in, newLayout(in))[kind])
	slices.Sort(out)
	return out
}

// exposedLevels sorts the topics that the loss of one domain would take down by their weakest level (the kind of the problem).
func exposedLevels(in Input, l *layout) map[string][]string {
	racks, machines := l.domains()
	// A level only means something when there is more than one such domain.
	checkBroker, checkMachine, checkRack := len(l.ids) > 1, len(machines) > 1, len(racks) > 1 && racks[0] != ""
	level := map[string][]string{}
	bounded := in.Topology.MinBounded()
	for i := range in.Topology.Topics {
		tp := &in.Topology.Topics[i]
		worst := 0 // 3 broker, 2 machine, 1 rack
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			if len(p.Adding)+len(p.Removing) > 0 {
				continue
			}
			minISR := p.Need(tp.MinISR, bounded)
			if checkBroker && exposedTo(p.Replicas, minISR, func(int32) string { return "" }, true) {
				worst = 3
				break
			}
			if checkMachine && exposedTo(p.Replicas, minISR, func(r int32) string { return l.brokers[r].machine }, false) {
				worst = max(worst, 2)
			}
			if checkRack && exposedTo(p.Replicas, minISR, func(r int32) string { return l.brokers[r].rack }, false) {
				worst = max(worst, 1)
			}
		}
		switch worst {
		case 3:
			level[KindExposedBroker] = append(level[KindExposedBroker], tp.Name)
		case 2:
			level[KindExposedMachine] = append(level[KindExposedMachine], tp.Name)
		case 1:
			level[KindExposedRack] = append(level[KindExposedRack], tp.Name)
		}
	}
	return level
}

// exposedTo says whether losing one domain leaves fewer replicas than
// needed. eachOwn treats every replica as its own domain (one broker).
func exposedTo(replicas []int32, minISR int32, domain func(int32) string, eachOwn bool) bool {
	n := int32(len(replicas))
	if eachOwn {
		return n-1 < minISR
	}
	for _, r := range replicas {
		same := int32(0)
		for _, o := range replicas {
			if domain(o) == domain(r) {
				same++
			}
		}
		if n-same < minISR {
			return true
		}
	}
	return false
}

// groups reads the consumers: stopped with a lag, falling behind, or late without falling further.
func groups(in Input) []Issue {
	stopped, growing, late := map[string]int64{}, map[string]int64{}, map[string]int64{}
	stuck := stuckGroups(in)
	var since int64
	for _, g := range in.Lags {
		active := in.reads(g.Group)
		// A group whose description failed is not stopped, but its delay still makes it red.
		if gr := in.Topology.Group(g.Group); active || gr != nil && gr.Undescribed {
			if _, st := judge(g, active); st == StateBad {
				late[g.Group] += g.Lag
			}
		}
		switch {
		case g.Lag > 0 && !active:
			// A group whose description failed has no members to show, not none: not judged.
			if gr := in.Topology.Group(g.Group); gr != nil && gr.Undescribed {
				continue
			}
			stopped[g.Group] += g.Lag
		case g.Growing && active:
			if _, ok := stuck[g.Group]; ok {
				continue // stuck says more than a lag that grows
			}
			growing[g.Group] += g.Lag
			if g.Since > 0 && (since == 0 || g.Since < since) {
				since = g.Since
			}
		}
	}
	// Another problem of the lag says more.
	for _, g := range in.Lags {
		_, grows := growing[g.Group]
		if _, frozen := stuck[g.Group]; frozen || grows || AtRisk(g) {
			delete(late, g.Group)
		}
	}
	var out []Issue
	catchups := GroupCatchUps(in)
	add := func(kind string, by map[string]int64, since int64) {
		if len(by) == 0 {
			return
		}
		items := make([]Item, 0, len(by))
		var total int64
		for name, lag := range by {
			items = append(items, Item{Name: name, Value: lag})
			total += lag
		}
		// A group that nobody reads and that lags stays in the card, and says its verdict: it is stopped,
		// caught by the retention, or not told (a group that assigns its partitions itself and whose
		// commits do not say whether it runs), the same word as the list of the groups.
		var byVerdict map[string]int
		if kind == KindStoppedWithLag {
			verdicts := in.verdictNames(by, stuck)
			byVerdict = map[string]int{}
			for i := range items {
				items[i].Verdict = verdicts[items[i].Name]
				byVerdict[items[i].Verdict]++
			}
		}
		teams := in.ownersOf(kind, nameSeq(items))
		in.withLagTrend(items, catchups)
		objects := in.objectsOf(items)
		items, n := sortItems(items)
		out = append(out, Issue{ID: kind, Kind: kind, Severity: Warn, Levels: ObjLevels(ObjGroup, LevelWarn, slices.Sorted(maps.Keys(by))), Focus: Focus{Groups: names(items)}, Counts: Counts{Lag: total}, Items: items, Total: n, Since: since, Teams: teams, ByVerdict: byVerdict, Objects: objects})
	}
	add(KindStoppedWithLag, stopped, 0)
	add(KindGrowingLag, growing, since)
	add(KindGroupLate, late, 0)
	if iss, ok := stuckIssue(in, stuck); ok {
		out = append(out, iss)
	}
	if iss, ok := retentionRisk(in); ok {
		out = append(out, iss)
	}
	if iss, ok := rebalanceIssue(in); ok {
		out = append(out, iss)
	}
	if iss, ok := memberLaggingIssue(in); ok {
		out = append(out, iss)
	}
	if iss, ok := noPositionIssue(in); ok {
		out = append(out, iss)
	}
	return out
}

// retentionRisk lists the groups the retention has caught, or is about to:
// their unread messages go. The delay read is the upper bound, so a group is
// said too early rather than too late. The item says how far behind, in ms.
func retentionRisk(in Input) (Issue, bool) {
	worst := map[string]int64{}
	nexts := map[string]*Deadline{}
	nextLeft := map[string]int64{}
	severe := false
	for _, g := range in.Lags {
		if !AtRisk(g) {
			continue
		}
		active := in.reads(g.Group)
		var age int64
		if g.Behind != nil {
			age = g.Behind.Age()
		}
		// The nearest projected deadline of the pair also makes it urgent (a purge by size is dated by it, not by the age).
		var left int64
		if g.Next != nil {
			left = max(g.Next.At-g.NextFrom, 0)
			if cur, ok := nextLeft[g.Group]; !ok || left < cur {
				nexts[g.Group], nextLeft[g.Group] = g.Next, left
			}
		}
		isUrgent := active && (g.Lost || (g.Retention > 0 && g.Retention-age < retentionUrgent) || (g.Next != nil && left < retentionUrgent))
		severe = severe || isUrgent
		worst[g.Group] = max(worst[g.Group], age)
	}
	if len(worst) == 0 {
		return Issue{}, false
	}
	items := make([]Item, 0, len(worst))
	for name, age := range worst {
		items = append(items, Item{Name: name, Value: age, Next: nexts[name]})
	}
	teams := in.ownersOf(KindRetentionRisk, nameSeq(items))
	in.withLagTrend(items, GroupCatchUps(in))
	objects := in.objectsOf(items)
	items, n := sortItems(items)
	level := Warn
	if severe {
		level = Severe
	}
	levels := make([]ObjLevel, 0, len(worst))
	for _, name := range slices.Sorted(maps.Keys(worst)) {
		// Every group the retention threatens is to treat, active or stopped (as the flow judges it live); only the
		// severity of the problem keeps the urgent ones apart.
		levels = append(levels, ObjLevel{ObjGroup, name, LevelBad})
	}
	return Issue{ID: KindRetentionRisk, Kind: KindRetentionRisk, Severity: level, Levels: levels, Focus: Focus{Groups: names(items)}, Items: items, Total: n, Teams: teams, Objects: objects}, true
}

// AtRisk says whether the retention has caught the reading of a group, or
// is about to: it has messages to read, and lost some, or its delay uses
// most of the retention, or the corridor of retention of the group projects a catch (Projected: what a delay that is
// not known yet cannot say).
func AtRisk(g GroupLag) bool {
	return g.Lag != 0 && (g.Projected || AtRiskByAge(g))
}

// AtRiskByAge is AtRisk on what the position says alone, without the projection (Projected): lost messages, or a delay
// that uses most of the retention.
func AtRiskByAge(g GroupLag) bool {
	if g.Lag == 0 {
		return false
	}
	var age int64
	if g.Behind != nil {
		age = g.Behind.Age()
	}
	return g.Lost || (g.Retention > 0 && float64(age) >= retentionShare*float64(g.Retention))
}

// noReader lists the topics holding data that no group reads.
func noReader(in Input) (Issue, bool) {
	items := noReaderItems(in)
	if len(items) == 0 {
		return Issue{}, false
	}
	teams := in.ownersOf(KindNoReader, nameSeq(items))
	items, total := sortItems(items)
	return Issue{ID: KindNoReader, Kind: KindNoReader, Severity: Info, Focus: Focus{Topics: names(items)}, Items: items, Total: total, Teams: teams}, true
}

// NoReaderTopics gives all the topics holding data that no group reads, by name, with the safeguards of the problem
// no_reader and not cut at the items it shows. It is nil when that is not known (unknown positions, undescribed share or
// streams groups), and empty when every topic is read.
func NoReaderTopics(in Input) map[string]bool {
	items := noReaderItems(in)
	if items == nil {
		return nil
	}
	out := map[string]bool{}
	for _, it := range items {
		out[it.Name] = true
	}
	return out
}

// ReadersUnknown says that who reads the topics is not wholly known: the positions or those of some group were not
// read, a group may be missing (a coordinator that did not answer, a partition of __consumer_offsets without a leader),
// or a share or streams group may read any of them.
func ReadersUnknown(in Input) bool {
	if in.Lags == nil || in.GroupsMissing || in.Topology.GroupsIncomplete || in.Topology.GroupsHidden() {
		return true // the positions are unknown, not empty
	}
	rows := map[string]bool{}
	for _, g := range in.Lags {
		rows[g.Group] = true
	}
	for i := range in.Topology.Groups {
		// Share and streams groups have no commit to tell what they read, only their members: one
		// not described may read any topic. A share group of which nothing could be read, or that no
		// reading holds (no lag, so no topic: its members, if it has any, are not all it reads) is not known
		// to read none either.
		if g := &in.Topology.Groups[i]; (g.Undescribed && (g.Type == "share" || g.Type == "streams")) || (g.Type == "share" && (in.ShareUnreadable[g.Name] != "" || in.ShareNotRead[g.Name]) && !rows[g.Name]) {
			return true
		}
	}
	return false
}

func noReaderItems(in Input) []Item {
	if ReadersUnknown(in) {
		return nil
	}
	read := map[string]bool{}
	for _, g := range in.Lags {
		read[g.Topic] = true
	}
	for i := range in.Topology.Groups {
		for _, m := range in.Topology.Groups[i].Members {
			for topic := range m.Assigned {
				read[topic] = true
			}
		}
	}
	items := []Item{} // known, even with none
	for i := range in.Topology.Topics {
		tp := &in.Topology.Topics[i]
		if tp.Internal || read[tp.Name] {
			continue
		}
		if len(in.Ends) > 0 && in.Ends[tp.Name] == 0 {
			continue
		}
		items = append(items, Item{Name: tp.Name})
	}
	return items
}

// disks reads the log directories: disks filling up, and an uneven spread.
func disks(in Input, l *layout) []Issue {
	used := map[int32]float64{}
	var full []Item
	var diskLevels []ObjLevel
	sev := Warn
	lowest, highest := 2.0, -1.0
	var lowestID, highestID int32
	for _, d := range in.Topology.LogDirs {
		p := l.brokers[d.Broker]
		if p == nil || p.lost || d.Total <= 0 || d.Usable < 0 {
			continue
		}
		f := 1 - float64(d.Usable)/float64(d.Total)
		used[d.Broker] = max(used[d.Broker], f)
	}
	warn := DiskFullWarn
	if in.DiskWarn > 0 {
		warn = float64(in.DiskWarn) / 100
	}
	for id, f := range used {
		if f >= warn {
			full = append(full, Item{Name: strconvID(id), Value: int64(Percent(f, warn, diskFullSevere))})
			state := LevelWarn
			if f >= diskFullSevere {
				sev, state = Severe, LevelBad
			}
			diskLevels = append(diskLevels, ObjLevel{ObjBroker, strconvID(id), state})
		}
		if f < lowest || (f == lowest && id < lowestID) {
			lowest, lowestID = f, id
		}
		if f > highest || (f == highest && id < highestID) {
			highest, highestID = f, id
		}
	}
	var out []Issue
	if len(full) > 0 {
		items, total := sortItems(full)
		brokers := make([]int32, 0, len(items))
		for _, it := range items {
			id, _ := strconv.Atoi(it.Name)
			brokers = append(brokers, int32(id))
		}
		out = append(out, Issue{ID: KindDiskFull, Kind: KindDiskFull, Severity: sev, Levels: diskLevels, Focus: Focus{Brokers: brokers}, Counts: Counts{Brokers: total}, Items: items, Total: total})
	}
	if len(used) > 1 && highest-lowest > diskSpread {
		items := []Item{{Name: strconvID(highestID), Value: int64(Percent(highest, DiskFullWarn, diskFullSevere))}, {Name: strconvID(lowestID), Value: int64(Percent(lowest, DiskFullWarn, diskFullSevere))}}
		out = append(out, Issue{ID: KindDiskImbalance, Kind: KindDiskImbalance, Severity: Warn, Levels: brokerLevels(LevelWarn, []int32{highestID}), Focus: Focus{Brokers: []int32{highestID, lowestID}}, Items: items, Total: 2})
	}
	return out
}

// Growing says whether a lag is rising: over enough samples, every value of
// the second half is above every value of the first. A stable lag that
// fluctuates overlaps itself and does not qualify, whatever its level.
func Growing(lags []int64) bool {
	if len(lags) < 4 {
		return false
	}
	half := len(lags) / 2
	return slices.Min(lags[len(lags)-half:]) > slices.Max(lags[:len(lags)-half])
}

// Departure kinds: the verdicts of a broker_left event that tell something (store.HowClean...), and Mixed for a domain whose brokers
// did not leave the same way.
const (
	DepartureClean  = "clean"
	DepartureAbrupt = "abrupt"
	DepartureMixed  = "mixed"
)

// DepartureInfo says how the brokers of a problem left. For a domain lost, the verdict the brokers share, else Mixed.
type DepartureInfo struct {
	// How is DepartureClean, DepartureAbrupt or DepartureMixed.
	How string `json:"how"`
	// HowBy is what the verdict rests on: "shutdown" (a controlled shutdown recorded) or "fetch" (deduced from the last
	// fetch); empty when mixed, or when the brokers do not rest on the same.
	HowBy string `json:"how_by,omitempty"`
	// At is the latest departure, Unix ms (the Since of the problem).
	At int64 `json:"at"`
}
