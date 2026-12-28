package store

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"sort"
)

// Event types derived at ingestion, by comparing a capture with the mirror.
const (
	EvBrokerJoined = "broker_joined"
	EvBrokerLeft   = "broker_left"
	// EvBrokerRestarted is a broker that came back with an incarnation the history had not seen. Dated at the
	// return; the details give how long it was away (down_ms) and how it left (how, how_by: see history_runs.go).
	EvBrokerRestarted = "broker_restarted"
	// EvBrokerLogDirsChanged is the list of log directories of a broker that is not the one of its previous
	// incarnation (before, now: counts; added, removed: the UUIDs).
	EvBrokerLogDirsChanged = "broker_log_dirs_changed"
	EvBrokerConfigChanged  = "broker_config_changed"
	EvQuorumLeaderChanged  = "quorum_leader_changed"
	EvQuorumVotersChanged  = "quorum_voters_changed"
	EvTopicCreated         = "topic_created"
	EvTopicDeleted         = "topic_deleted"
	EvTopicConfigChanged   = "topic_config_changed"
	EvPartitionsAdded      = "partitions_added"
	EvLeaderChanged        = "leader_changed"
	EvISRShrunk            = "isr_shrunk"
	EvISRExpanded          = "isr_expanded"
	EvPartitionOffline     = "partition_offline"
	EvPartitionOnline      = "partition_online"
	EvReplicasChanged      = "replicas_changed"
	EvReassignStarted      = "reassignment_started"
	EvReassignFinished     = "reassignment_finished"
	EvGroupCreated         = "group_created"
	EvGroupDeleted         = "group_deleted"
	EvGroupStateChanged    = "group_state_changed"
	EvGroupMembersChanged  = "group_members_changed"
	EvGroupRebalanced      = "group_rebalanced"
	EvCaptureFailed        = "capture_failed"
	EvCapturePartial       = "capture_partial"
	// EvMetadataLogGap is a stretch of the log of metadata (__cluster_metadata) that Koncierge could
	// not read because the controller no longer had it when the reader came back: the events of
	// that stretch are dated by the captures only. ts_lo is the last instant the reader was up to
	// date, ts_hi the instant it resumed; the details give the offsets lost (from_offset, to_offset).
	EvMetadataLogGap = "metadata_log_gap"
	// EvCollectionGap is a stretch where Koncierge read nothing: it was stopped (or paused) for longer than
	// a few intervals, and nothing is known of the cluster in between but what the two captures around it
	// say. ts_lo is the last capture before the stop, ts_hi the first one after; the details give the
	// duration (duration_ms). The subject is the cluster. The timeline of the past says "unknown" there.
	EvCollectionGap = "collection_gap"
	// EvOffsetsRewound is a group whose positions went back: a commit below the one before, on one or
	// more partitions. The subject is the group; the details give the partitions (topic, partition,
	// old, new), the messages to read again (the sum of the setbacks) and who did it (by, see Rewind).
	EvOffsetsRewound = "offsets_rewound"
	// EvOffsetBeyondEnd is a group whose position on a partition stands past the end of the log, which
	// Kafka accepts when it is committed. The subject is the group; the details give the partitions
	// (topic, partition, commit, end, beyond), their number and the offsets beyond the end, summed. Told
	// once, when the group enters that state, and only once confirmed (see collector.BeyondEnd).
	EvOffsetBeyondEnd = "offset_beyond_end"
	// EvOffsetsRemoved is a group whose committed positions were erased (the null value that Kafka writes in
	// __consumer_offsets): on a topic that is gone, by an action, by the retention or by someone else. The subject is
	// the group; the details give the cause (always deduced, Kafka writes the same value in each case), who did it
	// (by, absent when nothing proves it), the topics with their number of partitions (the first ones), their totals,
	// at_least when the count may be short and whole when the group lost every position it held.
	EvOffsetsRemoved = "offsets_removed"
	// EvGroupClientsChanged is the client names of a group that came or left since the last reading (B3c). The subject is the
	// group; the details give the names (20 at most each: new, gone), their whole counts (new_total, gone_total) and the span
	// of the date (ts_lo to ts_hi) when a stop or an unread group makes it an interval. No address, no cause: the page says
	// "coincides with a deployment", never "caused by".
	EvGroupClientsChanged = "group_clients_changed"
)

// Event types of the access control lists that Koncierge follows: an ACL added or removed. The subject is
// the resource of the ACL; the details give its principal, operation and permission, and `by`
// (koncierge or outside) who made the change.
const (
	EvACLAdded   = "acl_added"
	EvACLRemoved = "acl_removed"
)

// Event types of the log directories of the brokers: one of them is reported failed by its broker (the broker stays
// up: this is neither a broker lost nor a failed reading), and back. The subject is the broker id, decimal; the details
// give the broker and the path of the directory.
const (
	EvLogDirOffline = "log_dir_offline"
	EvLogDirOnline  = "log_dir_online"
)

// MetaLogSubject is the subject of EvMetadataLogGap: the topic that holds the log of metadata.
const MetaLogSubject = "__cluster_metadata"

// Event types written outside a capture, by what the cluster is joined to: a
// connector of Kafka Connect, or one of its tasks, failed, or runs again.
const (
	EvConnectorFailed    = "connector.failed"
	EvConnectorRecovered = "connector.recovered"
)

// Event types of the history of a connector of Kafka Connect (internal/connect/history): its creation and its
// removal, a change of its configuration, a change of its state that is no failure (a pause, a restart, a worker
// that changed), and a stretch where its Connect cluster did not answer. The subject is the Connect cluster and the
// connector, "main/orders-sink" (the Connect cluster alone for the gap). The details carry the Connect cluster, the
// connector, the bounds of the readings (read_lo, read_hi) and the whole state it was left in (after).
const (
	EvConnectorCreated      = "connector.created"
	EvConnectorDeleted      = "connector.deleted"
	EvConnectorConfigChange = "connector.config_changed"
	EvConnectorStateChanged = "connector.state_changed"
	EvConnectGap            = "connect.gap"
)

// Event types of the Schema Registry, written outside a capture by the collection of the registry (clusters/schema_observe.go):
// a version registered or deleted (softly or for good), the level of compatibility of a subject or the global one set or
// removed, the mode. The subject is the subject of the registry, "*" for the global level and mode.
const (
	EvSchemaRegistered   = "schema.registered"
	EvSchemaDeleted      = "schema.deleted"
	EvSchemaLevelChanged = "schema.level_changed"
	EvSchemaModeChanged  = "schema.mode_changed"
)

// EvBrokerReleaseChanged is the version of a broker that is not the one the cluster last read for it: a change of line (3.9 to 4.0)
// or between two known patches, dated at the return of the broker. The subject is the broker; the details say the line and the patch
// before and now. A first reading, or a patch learnt or lost with the agent, writes no event.
const EvBrokerReleaseChanged = "broker_release_changed"

// Event severities.
const (
	SevInfo   = "info"
	SevWarn   = "warn"
	SevSevere = "severe"
)

// Event is one entry of the journal: what changed between two captures. It
// happened in ]ts_lo, ts_hi]; ts_lo is 0 when no earlier capture is known.
type Event struct {
	ID       int64           `json:"id"`
	TsLo     int64           `json:"ts_lo"`
	TsHi     int64           `json:"ts_hi"`
	Type     string          `json:"type"`
	Severity string          `json:"severity"`
	Subject  string          `json:"subject"` // broker id, topic, topic/partition, group, cluster id
	Details  json.RawMessage `json:"details"`
	// Week is the file that holds the event, as SearchEvents reads it: the key of its week, or ArchiveWeek. An id is only
	// unique in its file, so the pair names an event. Not served.
	Week string `json:"-"`
	// ArchivedWeek is the key of the week an event of the archive comes from: ids repeat from a week to the next. Not served.
	ArchivedWeek string `json:"-"`
}

// Ref names the event among all the weeks, those of the archive included.
func (e Event) Ref() EventRef {
	if e.ArchivedWeek != "" {
		return EventRef{Week: e.ArchivedWeek, ID: e.ID}
	}
	return EventRef{Week: e.Week, ID: e.ID}
}

// ArchiveWeek is the Week of the events that the archive holds.
const ArchiveWeek = "archive"

// EventCursor is the position of the last event of a page. An id is only
// unique in the file of its week and a single capture can write tens of
// thousands of events at one ts_hi: only the pair orders the journal.
type EventCursor struct{ TS, ID int64 }

// event writes one event; tsLo is the last capture where the old state was
// seen. It is the one place where the log of metadata may date an event (see MetaDates): that date
// replaces the bounds of the capture, and the event is written ts_lo = ts_hi. keys are the keys of the
// configuration that changed, for a change of configuration.
func (w *writer) event(typ, severity, subject string, tsLo int64, details any, keys ...string) error {
	if at, ok := w.metaDate(typ, subject, tsLo, keys); ok {
		return w.eventBetween(at, at, typ, severity, subject, details)
	}
	return w.bounded(typ, severity, subject, tsLo, details)
}

// bounded writes an event with the bounds of the capture: ]tsLo, w.ts], tsLo being 0 when it is not
// known or does not stand before this capture.
func (w *writer) bounded(typ, severity, subject string, tsLo int64, details any) error {
	if tsLo <= 0 || tsLo >= w.ts {
		tsLo = 0
	}
	return w.eventBetween(tsLo, w.ts, typ, severity, subject, details)
}

// eventBetween writes an event of the window ]tsLo, tsHi], tsLo being 0 when it is not known.
func (w *writer) eventBetween(tsLo, tsHi int64, typ, severity, subject string, details any) error {
	b, err := json.Marshal(details)
	if err != nil {
		return err
	}
	var lo any
	if tsLo > 0 {
		lo = tsLo
	}
	id, err := w.insert(`INSERT INTO event(ts_lo, ts_hi, type, severity, subject, details_json) VALUES (?,?,?,?,?,?)`,
		lo, tsHi, typ, severity, subject, string(b))
	if err != nil {
		return err
	}
	w.events = append(w.events, Event{ID: id, TsLo: tsLo, TsHi: tsHi, Type: typ, Severity: severity, Subject: subject, Details: b})
	return nil
}

// change writes a change event (ts_lo: the last capture that read the
// cluster), unless this is the first reading: nothing to compare with.
func (w *writer) change(typ, severity, subject string, details any) error {
	if w.first {
		return nil
	}
	return w.event(typ, severity, subject, w.cs.lastSeenTs, details)
}

// configChange writes a change of configuration. They are read at their own
// pace, 10 minutes apart on a large cluster, and kept in between: the change
// goes back to the last time the old configuration was read (readAt, see
// configSince), not to the capture before.
func (w *writer) configChange(typ, subject string, readAt int64, changes []map[string]string, extra map[string]any) error {
	if w.first {
		return nil
	}
	details := map[string]any{"changes": changes}
	maps.Copy(details, extra)
	keys := make([]string, 0, len(changes))
	for _, c := range changes {
		keys = append(keys, c["key"])
	}
	return w.event(typ, SevInfo, subject, w.configSince(readAt), details, keys...)
}

// movesChange writes the start or the end of a reassignment. The moves in progress are read at
// every capture, but a reading can be lost and the last list stands: the change goes back to the
// last reading that succeeded (cs.movesAt), not to the capture before. A source that dates no
// reading, or the first reading of a file before it has seen one, gives the capture before.
func (w *writer) movesChange(typ, subject string, details any) error {
	if w.first {
		return nil
	}
	return w.event(typ, SevInfo, subject, cmp.Or(w.cs.movesAt, w.cs.lastSeenTs), details)
}

// configSince is where the window of a change of configuration starts, given when the old
// configuration was last read (readAt, as the source dated it, or the start of its row when it
// comes from the disk, after a restart: the date of the reading is not kept, the row began with
// one); a source that dates no reading gives the last full reading of the topics when it has one,
// or else reads at every capture.
func (w *writer) configSince(readAt int64) int64 {
	if readAt > 0 {
		return readAt
	}
	return cmp.Or(w.cs.configAt, w.cs.lastSeenTs)
}

// DiffMaps lists the changed keys between two configurations.
func DiffMaps(old, cur map[string]string) []map[string]string {
	keys := make([]string, 0, len(old)+len(cur))
	for k := range old {
		keys = append(keys, k)
	}
	for k := range cur {
		if _, ok := old[k]; !ok {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	out := []map[string]string{}
	for _, k := range keys {
		o, oo := old[k]
		n, no := cur[k]
		if oo && no && o == n {
			continue
		}
		d := map[string]string{"key": k}
		if oo {
			d["from"] = o
		}
		if no {
			d["to"] = n
		}
		out = append(out, d)
	}
	return out
}

// RecordEvent writes an event that no capture means, because it is about
// something the cluster is joined to and not about the cluster (a connector of
// Kafka Connect). It is dated at the last capture, the date the journal is
// ordered by: a capture that comes after still comes after it, and the export,
// which follows the journal by date, has not passed it. since is the last date
// where the old state was seen, or 0. Before the first capture there is no date
// to give: nothing is written and it says so.
func (h *History) RecordEvent(ctx context.Context, typ, severity, subject string, since int64, details any) (written bool, err error) {
	done, err := h.writing()
	if err != nil {
		return false, err
	}
	defer done()
	h.imu.Lock()
	defer h.imu.Unlock()
	cs, err := h.state(ctx)
	if err != nil {
		return false, err
	}
	if cs.lastTs == 0 {
		return false, nil
	}
	if _, err = h.record(ctx, cs.lastTs, func(w *writer) error { return w.event(typ, severity, subject, since, details) }); err != nil {
		return false, err
	}
	return true, nil
}

// CanRecordEvents says whether RecordEvents would write now: the history is not suspended and a capture has been made. A
// writer that must keep what it holds in step with the journal asks it before it moves, since the two cannot be written
// together.
func (h *History) CanRecordEvents(ctx context.Context) (bool, error) {
	if h.Suspended() {
		return false, nil
	}
	h.imu.Lock()
	defer h.imu.Unlock()
	cs, err := h.state(ctx)
	if err != nil {
		return false, err
	}
	return cs.lastTs != 0, nil
}

// NewEvent is an event to write with others by RecordEvents.
type NewEvent struct {
	Type, Severity, Subject string
	Details                 any
}

// RecordEvents is RecordEvent for several events, written in one transaction: all of them or none, so that
// a writer that retries after an error does not write the first ones twice. It says false, and writes
// nothing, before the first capture.
func (h *History) RecordEvents(ctx context.Context, since int64, evs []NewEvent) (written bool, err error) {
	done, err := h.writing()
	if err != nil {
		return false, err
	}
	defer done()
	h.imu.Lock()
	defer h.imu.Unlock()
	cs, err := h.state(ctx)
	if err != nil {
		return false, err
	}
	if cs.lastTs == 0 {
		return false, nil
	}
	if _, err = h.record(ctx, cs.lastTs, func(w *writer) error {
		for _, e := range evs {
			if err := w.event(e.Type, e.Severity, e.Subject, since, e.Details); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return false, err
	}
	return true, nil
}
