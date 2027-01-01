package store

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"koncierge/internal/source"
)

// Rebalance is a rebalance of a group read in the stream of __consumer_offsets: the new
// generation, who came and who went, and how long the group was seen rebalancing.
type Rebalance struct {
	// At is when the coordinator stored the new generation (ms).
	At    int64
	Group string
	// Generation is the new one, Previous the one before it, -1 when it is not known.
	Generation, Previous int32
	// Baseline: there was no earlier view of the group, so Joined holds every member of the
	// new generation, some of which may have been there already.
	Baseline bool
	// Joined and Left are the ids of the members that came and went.
	Joined, Left []string
	// Members is the number of members of the new generation.
	Members  int
	Protocol string
	// DurationMs is how long the group was seen rebalancing before this record, a lower
	// bound; 0 when it was not seen.
	DurationMs int64
	// Leader is the member id of the leader of the new generation (classic protocol), LeaderClientID and LeaderHost what it
	// declared; AssignMs is the time the leader took to compute the assignment, 0 when not known.
	Leader, LeaderClientID, LeaderHost string
	AssignMs                           int64
}

// Rewind is a group whose positions were put back, read in the stream of __consumer_offsets or deduced
// from two captures that agree.
type Rewind struct {
	// At is when it happened (ms): the date of the commit for the stream, of the capture that saw it
	// otherwise. FromMs is the date of the capture before it, a lower bound, 0 when the commit is dated.
	At, FromMs int64
	Group      string
	// Partitions are those put back, in the order the journal lists them.
	Partitions []RewoundPartition
	// By says who did it: RewoundByKoncierge when the audit trail holds the write (AuditID is its
	// entry), RewoundOutside otherwise.
	By      string
	AuditID int64
	// Actor is who ran that action (the audit entry's actor), for the journal to name; empty when it is not known.
	Actor string
}

// RewoundPartition is a position that went from Old to New (< Old).
type RewoundPartition struct {
	Topic     string
	Partition int32
	Old, New  int64
}

// BeyondEnd is a group that entered the state where a position stands past the end of the log, told once
// the commit is confirmed (collector.BeyondEnd).
type BeyondEnd struct {
	// At is the date of the sample that confirmed it (ms), FromMs that of the sample before.
	At, FromMs int64
	Group      string
	// Partitions are those that entered the state, in the order the journal lists them.
	Partitions []BeyondPartition
}

// BeyondPartition is a partition whose commit stands past its end.
type BeyondPartition struct {
	Topic       string
	Partition   int32
	Commit, End int64
}

// ClientChange is a group in which client names came or left, told with the capture that read it.
type ClientChange struct {
	// At is the date of the capture, LastReadMs that of the previous reading of the group (0: none), the lower bound of the date.
	At, LastReadMs int64
	Group          string
	// New and Gone are the names, maxClientsListed at most each; the totals count them all.
	New, Gone           []string
	NewTotal, GoneTotal int
	// GoneMinMs and GoneMaxMs are the least and the greatest span between first and last sight of the names gone listed (0: none).
	GoneMinMs, GoneMaxMs int64
	// OneReading: the previous reading of the group is not older than a silence of the collection, so the change lies
	// between two readings and no stop between them.
	OneReading bool
}

// maxClientsListed bounds the names that a client event lists: the others are counted.
const maxClientsListed = 20

// Who put the positions of a group back.
const (
	RewoundByKoncierge = "koncierge"
	RewoundOutside     = "outside"
)

// Why the positions of a group were erased (see Removal): the first one proved, in this order.
const (
	RemovedTopicDeleted = "topic_deleted" // the topic is gone or changed its id (by kafka)
	RemovedKoncierge    = "koncierge"     // an action of the audit trail (by koncierge)
	RemovedExpired      = "expired"       // the retention of the offsets (by kafka)
	RemovedOutside      = "outside"       // the last commit is more recent than the retention: someone else (by outside)
	RemovedUnknown      = "unknown"       // nothing proves it (no by)
)

// By values of an erasure that Rewind does not have.
const RemovedByKafka = "kafka"

// maxRemovedListed bounds the topics that an erasure event lists: the others are counted.
const maxRemovedListed = 20

// Removal is a group whose committed positions were erased, one per (group, instant, cause), read in the stream of
// __consumer_offsets (the null value). The cause decides who did it and the severity.
type Removal struct {
	// At is the date of the erasure (ms), FromMs that of the capture before it (0 when At is a commit date).
	At, FromMs int64
	Group      string
	// Cause is one of the Removed* constants.
	Cause string
	// AuditID and Actor tell the action of the audit trail that did it (cause koncierge).
	AuditID int64
	Actor   string
	// Topics are the topics that lost positions, with the number of partitions.
	Topics []RemovedTopic
	// AtLeast says that the count may be short (the stream dropped some aggregates); Whole that the group
	// lost every position it held.
	AtLeast, Whole bool
}

// RemovedTopic is a topic that lost Partitions positions.
type RemovedTopic struct {
	Topic      string
	Partitions int
}

// removalBy is who did it, by cause; empty when nothing proves it.
func removalBy(cause string) string {
	switch cause {
	case RemovedTopicDeleted, RemovedExpired:
		return RemovedByKafka
	case RemovedKoncierge:
		return RewoundByKoncierge
	case RemovedOutside:
		return RewoundOutside
	}
	return ""
}

// maxRewoundListed bounds the partitions that an event lists: a reset of a hundred thousand partitions
// is one event, which counts them all and lists the first ones.
const maxRewoundListed = 200

// Exact is what the stream of __consumer_offsets tells of the groups, given with a capture.
type Exact struct {
	// HoldAbsent leaves open the topics the history knows and the capture lacks, unless the journal of the controllers
	// dates their deletion, and keeps the partitions a topic lacks: they are given in Capture.Held for the caller to
	// judge, and closed by CloseAbsent. A late reading then writes no false deletion nor false added partitions.
	// A group that a complete reading lacks is closed at the second one (unlistedReadings).
	HoldAbsent bool
	// Explained says that the stream explains the changes of this group at this capture: the
	// rebalance that made them is written (now, or by the capture that follows), so the capture does
	// not deduce them from its state and its members. A change that no rebalance explains (a static
	// member replaced at the same generation, a group stuck in PreparingRebalance, one emptied) is
	// still deduced. Nil: none is explained.
	Explained func(g *source.Group) bool
	// Tells says that the stream tells the rebalances of this group (it holds it and covers the
	// capture). Such a group seen in the middle of a rebalance (PreparingRebalance,
	// CompletingRebalance) is not deduced: the record that the stream reads when the group is stable
	// again says who came and went, and the state and members deduced now would tell it twice.
	// Nil: none is told.
	Tells func(g *source.Group) bool
	// Rebalances are written each at its own date.
	Rebalances []Rebalance
	// Rewinds are the groups whose positions went back, each written once as an event (EvOffsetsRewound):
	// the collector gives the one source that tells it, the store does not deduplicate.
	Rewinds []Rewind
	// Removals are the groups whose positions were erased, each written once as an event (EvOffsetsRemoved): the
	// collector gives each once, the store does not deduplicate.
	Removals []Removal
	// BeyondEnds are the groups that entered the state of a position past the end of the log, each
	// written once as an event (EvOffsetBeyondEnd): the collector tells them once, the store does not deduplicate.
	BeyondEnds []BeyondEnd
	// ClientChanges are the groups whose clients changed at this capture (B3c), each written once as an event
	// (EvGroupClientsChanged) with the capture: the collector tells them once.
	ClientChanges []ClientChange
	// MetaGaps are the stretches of the log of metadata that were lost, each written once as an
	// event (EvMetadataLogGap). The collector gives each gap once; the store does not deduplicate.
	MetaGaps []MetaGap
	// ISRFlaps, TopicRoundTrips and LeaderRoundTrips are what only the log of metadata sees: a change
	// that was made and undone between two captures. The collector gives each once, and only what
	// the capture does not see; the store writes each at its own date and does not deduplicate. An
	// entry whose dates stand outside the window of the capture is not written (see exactWindow).
	ISRFlaps         []ISRFlap
	TopicRoundTrips  []TopicRoundTrip
	LeaderRoundTrips []LeaderRoundTrip
	// Meta dates the events the capture deduces by what the log of metadata of the controllers
	// recorded. Nil: none is dated, the events keep the bounds of the capture, as in v10.
	Meta MetaDates
	// MetaPos is where the reader of the log of metadata stands for this capture, kept with it (same
	// transaction) for the restart to read the log again from there. Nil: the capture says nothing of it
	// (the reading is not on, or a failed capture): what was kept stays.
	MetaPos *MetaPos
	// Brokers are the facts of the runs of the brokers that the capture's window holds, without a verdict (the store
	// decides how a broker left): the registrations (incarnation, epoch, directories), the controlled shutdowns asked
	// and the first isolement of each epoch, in the order of the log. Nil: none. BrokersCovered says that the
	// log covered the window: without it the facts are what was read, and may miss some.
	Brokers        map[int32]BrokerFacts
	BrokersCovered bool
}

// BrokerFacts are the facts of the runs of one broker in a window. ShutdownAt is the first request for a controlled
// shutdown and FencedAt the first isolement (of the epoch FencedEpoch), 0 when the window has none. Runs holds every
// fact in order, a second isolement of the same epoch left out.
type BrokerFacts struct {
	ShutdownAt, FencedAt, FencedEpoch int64
	Runs                              []source.BrokerRun
}

// MetaPos is a place in the log of metadata: every record below Offset was taken by a capture stored (or
// is still in the buffer of the collector), Epoch is the epoch of the batch before it. Valid false says that
// there is no position to resume from (the reader was not live, or lost records): the keys are removed.
type MetaPos struct {
	Offset int64
	Epoch  int32
	Valid  bool
}

// MetaResume is what a restart needs to go on reading the log of metadata where the last capture left it.
type MetaResume struct {
	Pos MetaPos
	// At is the date of the capture that kept the position (ms).
	At int64
	// State is the topology of the last capture stored: what the records read again are told against.
	State *source.Topology
}

// MetaResume gives the position that the last capture kept and the state it left; nil when there is none
// (no capture, no position kept, a reader that was not live at the last one).
func (h *History) MetaResume(ctx context.Context) (*MetaResume, error) {
	h.imu.Lock()
	cs, err := h.state(ctx)
	if err != nil {
		h.imu.Unlock()
		return nil, err
	}
	pos, at, seen := cs.metaPos, cs.lastTs, cs.lastSeenTs
	h.imu.Unlock()
	if !pos.Valid || seen <= 0 {
		return nil, nil
	}
	topo, _, err := h.StateAt(ctx, seen)
	if err != nil || topo == nil {
		return nil, err
	}
	return &MetaResume{Pos: pos, At: at, State: topo}, nil
}

// MetaGap is a stretch of the log of metadata that the reader lost: the controller no longer had it
// when the reader came back, and the reading resumed further on.
type MetaGap struct {
	// FromMs is the last instant at which the reader was up to date before the loss, ToMs the
	// instant it resumed (ms).
	FromMs, ToMs int64
	// FromOffset is the first offset not read, ToOffset the one the reading resumed at: the
	// records in between are lost.
	FromOffset, ToOffset int64
}

// ISRFlap is a replica that left the in-sync replicas of a partition and came back between two
// captures, which therefore see no change at all. It is written as one isr_shrunk.
type ISRFlap struct {
	Topic     string
	Partition int32
	// Broker is the replica that left.
	Broker int32
	// ISR is the in-sync replicas just after it left, as the log records them (the capture writes the
	// same in "isr"). Nil is written empty.
	ISR []int32
	// OutMs is when it left the ISR, BackMs when it returned (ms); BackMs - OutMs is the time it was out.
	OutMs, BackMs int64
}

// TopicRoundTrip is a topic created and deleted between two captures, known by its TopicRecord.
type TopicRoundTrip struct {
	Name, ID string
	// CreatedMs and DeletedMs are the dates of the two records (ms).
	CreatedMs, DeletedMs int64
}

// LeaderRoundTrip is a leader that left a partition for another broker and came back between two
// captures. Both brokers are real ones (>= 0): a partition with no leader is another kind of event.
type LeaderRoundTrip struct {
	Topic     string
	Partition int32
	// Before is the leader before the departure and after the return, Via the leader in between.
	Before, Via int32
	// LeftMs is when Via took over, BackMs when Before took over again (ms).
	LeftMs, BackMs int64
}

// MetaDates gives the date at which the log of metadata recorded a change that a capture deduced.
// The capture keeps the content of its event; the log only gives it a date, and the event is then
// written ts_lo = ts_hi.
type MetaDates interface {
	// At answers for one event the capture is about to write: typ is its type (one of the Ev
	// constants of the table below), subject its subject as the store writes it, and ]lo, hi] the
	// bounds the capture would give it (ts_lo, which is 0 when unknown, and ts_hi). It returns the date
	// of the last record that it accepts for this type and this subject in that window, and false
	// when there is none. keys are the keys of the configuration that the capture saw change, sorted;
	// they are only given for a configuration, and the record must be one of those keys to be taken.
	// The store gives no other: the value the capture read, if the implementation needs to match it,
	// is known to it from the topology it was built for.
	//
	//	typ                      subject                       keys
	//	topic_created            topic name                    none
	//	topic_deleted            topic name                    none
	//	topic_config_changed     topic name                    changed keys of the topic
	//	broker_config_changed    broker id, decimal            changed keys of the broker
	//	broker_joined            broker id, decimal            none
	//	broker_left              broker id, decimal            none
	//	leader_changed           topic/partition               none
	//	partition_offline        topic/partition               none
	//	partition_online         topic/partition               none
	//	isr_shrunk               topic/partition               none
	//	isr_expanded             topic/partition               none
	//	reassignment_started     topic/partition               none
	//	reassignment_finished    topic/partition               none
	//	replicas_changed         topic/partition               none
	//
	// No other type is asked for. An event of a configuration whose changed keys are empty (the
	// minimum of in-sync replicas alone changed) is not asked for either. The store accepts the date
	// only if it falls in ]lo, hi], is not before the last capture written, not before the start of
	// the week of this capture, and not after it; otherwise the event keeps the bounds.
	At(typ, subject string, lo, hi int64, keys []string) (at int64, ok bool)
}

func (x *Exact) explains(g *source.Group) bool {
	return x != nil && x.Explained != nil && x.Explained(g)
}

// flightGrace is how long a group that the stream tells may stay in the middle of a rebalance before
// the captures say it: a rebalance that lasts this long does not end by itself, it is stuck.
const flightGrace = 2 * time.Minute

// inFlight says that a group is in the middle of a rebalance that the stream will tell.
func (x *Exact) inFlight(g *source.Group) bool {
	return x != nil && x.Tells != nil && (g.State == "PreparingRebalance" || g.State == "CompletingRebalance") && x.Tells(g)
}

// IngestWith is Ingest with what the stream of __consumer_offsets tells of the groups: the
// changes of the groups it explains are not deduced from the capture, and its rebalances are
// written at their own date. With a nil ex it is Ingest.
func (h *History) IngestWith(ctx context.Context, topo *source.Topology, status string, duration time.Duration, ex *Exact) (Capture, []Event, error) {
	return h.ingest(ctx, topo, status, duration, ex)
}

// CloseAbsent closes the topics that a capture left open (Capture.Held, with Exact.HoldAbsent) and that the caller
// has judged gone, at the date of that capture: the same rows, the same event (bounded by ]the last capture that saw the topic, c.TS]) as Ingest
// would have written. A name no longer open is skipped; an empty list writes nothing.
func (h *History) CloseAbsent(ctx context.Context, c Capture, names []string) ([]Event, error) {
	if len(names) == 0 {
		return nil, nil
	}
	done, err := h.writing()
	if err != nil {
		return nil, err
	}
	defer done()
	h.imu.Lock()
	defer h.imu.Unlock()
	if _, err := h.state(ctx); err != nil {
		return nil, err
	}
	var evs []Event
	w, err := h.record(ctx, c.TS, func(w *writer) error {
		for _, name := range names {
			v := w.cs.topics[name]
			if v == nil {
				continue
			}
			if err := w.dropTopic(name, v, w.cs.absentSince[name]); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	evs = w.events
	h.states.clear()
	return evs, nil
}

// Behind counts the partitions of topo whose leader epoch is smaller than the one the history holds: a reading
// served by a broker that lags. Only the topics read without error and with the same non-empty ID as the history's
// are compared (a topic created again starts over at epoch 0), and an epoch not read (below 0) is not. It writes nothing.
func (h *History) Behind(ctx context.Context, topo *source.Topology) (int, error) {
	h.imu.Lock()
	defer h.imu.Unlock()
	cs, err := h.state(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for i := range topo.Topics {
		tp := &topo.Topics[i]
		v := cs.topics[tp.Name]
		if v == nil || tp.Err != "" || tp.ID == "" || tp.ID != v.id {
			continue
		}
		for j := range tp.Partitions {
			p := &tp.Partitions[j]
			if old := v.parts[p.ID]; old != nil && p.LeaderEpoch >= 0 && p.LeaderEpoch < old.epoch {
				n++
			}
		}
	}
	return n, nil
}

// eventAt writes an event at the date it happened, which another source knew: the stream of
// __consumer_offsets, the last fetch of a broker. The journal is read, and exported, by date and
// past the last write only, and it is stored in the file of the week of this capture, which is read
// for the dates of that week: the date stays between the last write and this capture, and not
// before the start of the week. tsLo is kept when it still stands before the date, and is 0
// otherwise.
func (w *writer) eventAt(at, tsLo int64, typ, severity, subject string, details any) error {
	hi := min(max(at, w.cs.lastTs, WeekOf(w.ts).FromMs), w.ts)
	if tsLo >= hi {
		tsLo = 0
	}
	return w.eventBetween(tsLo, hi, typ, severity, subject, details)
}

// metaTypes are the types of event that the log of metadata may date (see MetaDates).
var metaTypes = map[string]bool{
	EvTopicCreated: true, EvTopicDeleted: true, EvTopicConfigChanged: true, EvBrokerConfigChanged: true,
	EvBrokerJoined: true, EvBrokerLeft: true, EvLeaderChanged: true, EvPartitionOffline: true, EvPartitionOnline: true,
	EvISRShrunk: true, EvISRExpanded: true, EvReassignStarted: true, EvReassignFinished: true, EvReplicasChanged: true,
}

// metaDate asks the log of metadata when an event of the window ]lo, w.ts] happened. It answers only
// for a type of metaTypes, and, for a configuration, when a key changed. The date is kept when it
// stands in the window, past the last capture written and in the week of the file of this capture
// (the bounds eventAt keeps), and not after this capture; else the event keeps the bounds of the capture.
func (w *writer) metaDate(typ, subject string, lo int64, keys []string) (int64, bool) {
	if w.exact == nil || w.exact.Meta == nil || !metaTypes[typ] {
		return 0, false
	}
	if (typ == EvTopicConfigChanged || typ == EvBrokerConfigChanged) && len(keys) == 0 {
		return 0, false
	}
	if lo <= 0 || lo >= w.ts {
		lo = 0
	}
	at, ok := w.exact.Meta.At(typ, subject, lo, w.ts, keys)
	if !ok || at <= lo || at > w.ts || at < w.cs.lastTs || at < WeekOf(w.ts).FromMs {
		return 0, false
	}
	return at, true
}

// rebalances writes the rebalances the stream read.
func (w *writer) rebalances(list []Rebalance) error {
	for _, r := range list {
		d := map[string]any{"generation": r.Generation, "members": r.Members, "joined": orEmptyStrings(r.Joined), "left": orEmptyStrings(r.Left)}
		if r.Previous >= 0 {
			d["previous_generation"] = r.Previous
		}
		if r.Protocol != "" {
			d["protocol"] = r.Protocol
		}
		if r.DurationMs > 0 {
			d["duration_ms"] = r.DurationMs
			d["duration_bound"] = true // seen from the first capture that found the group rebalancing: the rebalance began before
		}
		if r.Leader != "" {
			d["leader_member"] = r.Leader
			if r.LeaderClientID != "" {
				d["leader"] = r.LeaderClientID
			}
			if r.LeaderHost != "" {
				d["leader_host"] = r.LeaderHost
			}
		}
		if r.AssignMs > 0 {
			d["assign_ms"] = r.AssignMs
		}
		if r.Baseline {
			d["baseline"] = true
		}
		if err := w.eventAt(r.At, 0, EvGroupRebalanced, SevInfo, r.Group, d); err != nil {
			return fmt.Errorf("rebalance of %s: %w", r.Group, err)
		}
	}
	return nil
}

// rewinds writes the groups whose positions went back, each at its date with the partitions put back and
// the messages to read again. Who did it decides the severity: a reset by Koncierge is a decision, one
// made elsewhere is something to see.
func (w *writer) rewinds() error {
	if w.exact == nil {
		return nil
	}
	for _, r := range w.exact.Rewinds {
		if len(r.Partitions) == 0 {
			continue
		}
		var messages int64
		for _, p := range r.Partitions {
			messages += p.Old - p.New
		}
		listed := r.Partitions[:min(len(r.Partitions), maxRewoundListed)]
		items := make([]map[string]any, 0, len(listed))
		for _, p := range listed {
			items = append(items, map[string]any{"topic": p.Topic, "partition": p.Partition, "old": p.Old, "new": p.New})
		}
		d := map[string]any{"partitions": items, "partitions_total": len(r.Partitions), "messages": messages, "by": r.By}
		if r.AuditID > 0 {
			d["audit_id"] = r.AuditID
		}
		if r.Actor != "" {
			d["actor"] = r.Actor
		}
		sev := SevWarn
		if r.By == RewoundByKoncierge {
			sev = SevInfo
		}
		if err := w.eventAt(r.At, r.FromMs, EvOffsetsRewound, sev, r.Group, d); err != nil {
			return fmt.Errorf("rewind of %s: %w", r.Group, err)
		}
	}
	return nil
}

// removals writes the groups whose positions were erased: the cause and who did it (a topic that is gone or
// an action of Koncierge is a fact, the others are something to see), the topics listed up to maxRemovedListed
// and the totals.
func (w *writer) removals() error {
	if w.exact == nil {
		return nil
	}
	for _, r := range w.exact.Removals {
		if len(r.Topics) == 0 {
			continue
		}
		var parts int
		for _, t := range r.Topics {
			parts += t.Partitions
		}
		listed := r.Topics[:min(len(r.Topics), maxRemovedListed)]
		items := make([]map[string]any, 0, len(listed))
		for _, t := range listed {
			items = append(items, map[string]any{"topic": t.Topic, "partitions": t.Partitions})
		}
		d := map[string]any{"cause": r.Cause, "topics": items, "topics_total": len(r.Topics), "partitions_total": parts}
		if by := removalBy(r.Cause); by != "" {
			d["by"] = by
		}
		if r.AuditID > 0 {
			d["audit_id"] = r.AuditID
		}
		if r.Actor != "" {
			d["actor"] = r.Actor
		}
		if r.AtLeast {
			d["at_least"] = true
		}
		if r.Whole {
			d["whole"] = true
		}
		sev := SevWarn
		if r.Cause == RemovedTopicDeleted || r.Cause == RemovedKoncierge {
			sev = SevInfo
		}
		if err := w.eventAt(r.At, r.FromMs, EvOffsetsRemoved, sev, r.Group, d); err != nil {
			return fmt.Errorf("erased positions of %s: %w", r.Group, err)
		}
	}
	return nil
}

// beyondEnds writes the groups that entered the state of a position past the end of the log, each with the
// partitions that entered it, their commit and end, and the offsets beyond the end, summed.
func (w *writer) beyondEnds() error {
	if w.exact == nil {
		return nil
	}
	for _, b := range w.exact.BeyondEnds {
		if len(b.Partitions) == 0 {
			continue
		}
		var beyond int64
		for _, p := range b.Partitions {
			beyond += p.Commit - p.End
		}
		listed := b.Partitions[:min(len(b.Partitions), maxRewoundListed)]
		items := make([]map[string]any, 0, len(listed))
		for _, p := range listed {
			items = append(items, map[string]any{"topic": p.Topic, "partition": p.Partition, "commit": p.Commit, "end": p.End, "beyond": p.Commit - p.End})
		}
		d := map[string]any{"partitions": items, "partitions_total": len(b.Partitions), "beyond": beyond}
		if err := w.eventAt(b.At, b.FromMs, EvOffsetBeyondEnd, SevWarn, b.Group, d); err != nil {
			return fmt.Errorf("beyond the end of %s: %w", b.Group, err)
		}
	}
	return nil
}

// clientChanges writes the groups whose clients changed: names (20 at most each), whole counts, and the time between the
// last reading of the group and this one.
func (w *writer) clientChanges() error {
	if w.exact == nil {
		return nil
	}
	for _, c := range w.exact.ClientChanges {
		if c.NewTotal+c.GoneTotal == 0 {
			continue
		}
		d := map[string]any{
			"new": c.New[:min(len(c.New), maxClientsListed)], "gone": c.Gone[:min(len(c.Gone), maxClientsListed)],
			"new_total": c.NewTotal, "gone_total": c.GoneTotal, "span_ms": max(c.At-c.LastReadMs, 0),
		}
		if c.LastReadMs == 0 {
			delete(d, "span_ms")
		}
		if len(c.Gone) > 0 {
			d["gone_min_ms"], d["gone_max_ms"] = c.GoneMinMs, c.GoneMaxMs
		}
		if hi := min(max(c.At, w.cs.lastTs, WeekOf(w.ts).FromMs), w.ts); c.OneReading && c.LastReadMs > 0 && c.LastReadMs < hi {
			d["one_reading"] = true // ts_lo stands: the arrival is bounded by one reading
		}
		if err := w.eventAt(c.At, c.LastReadMs, EvGroupClientsChanged, SevInfo, c.Group, d); err != nil {
			return fmt.Errorf("clients of %s: %w", c.Group, err)
		}
	}
	return nil
}

// metaGaps writes the stretches of the log of metadata that were lost, each at the bounds it gives,
// brought back as eventAt does (a gap that ends before the last write or the week of the file ends
// there; a start that does not stand before the end is dropped, the event is then open below).
func (w *writer) metaGaps() error {
	if w.exact == nil {
		return nil
	}
	for _, g := range w.exact.MetaGaps {
		d := map[string]any{"from_offset": g.FromOffset, "to_offset": g.ToOffset}
		if err := w.eventAt(g.ToMs, g.FromMs, EvMetadataLogGap, SevInfo, MetaLogSubject, d); err != nil {
			return fmt.Errorf("gap of the log of metadata: %w", err)
		}
	}
	return nil
}

// exactWindow says that a stretch of the log of metadata, from `from` to `to`, can be written at its
// own dates by this capture: it stands in ]last capture written, this capture] (a failed capture counts,
// the journal is read past the last write), in the week of the file of this capture, and ends no
// before it starts. Such an entry is not written otherwise, rather than brought back into the
// bounds: it cannot be dated any better than that by the capture (the one it belongs to has been
// written already, or the week is not this file's), and an event given a date it did not have, or
// written twice, is worse than one missing. A round trip is written whole or not at all.
func (w *writer) exactWindow(from, to int64) bool {
	return from > w.cs.lastTs && from >= WeekOf(w.ts).FromMs && to >= from && to <= w.ts
}

// isrFlaps writes each flap of the ISR as one isr_shrunk at the date of the exit, with the details
// of a captured one and the time the replica stayed out.
func (w *writer) isrFlaps() error {
	if w.exact == nil {
		return nil
	}
	for _, f := range w.exact.ISRFlaps {
		if !w.exactWindow(f.OutMs, f.BackMs) {
			continue
		}
		d := map[string]any{"removed": []int32{f.Broker}, "isr": orEmpty(f.ISR), "returned_after_ms": f.BackMs - f.OutMs}
		if err := w.eventBetween(f.OutMs, f.OutMs, EvISRShrunk, SevWarn, source.PartitionKey(f.Topic, f.Partition), d); err != nil {
			return fmt.Errorf("flap of the ISR of %s: %w", source.PartitionKey(f.Topic, f.Partition), err)
		}
	}
	return nil
}

// topicRoundTrips writes the creation and the deletion of each topic that lived between two
// captures. The partitions are not in the TopicRecord: they are left out of the details.
func (w *writer) topicRoundTrips() error {
	if w.exact == nil {
		return nil
	}
	for _, r := range w.exact.TopicRoundTrips {
		if !w.exactWindow(r.CreatedMs, r.DeletedMs) {
			continue
		}
		d := map[string]any{"id": r.ID}
		if err := w.eventBetween(r.CreatedMs, r.CreatedMs, EvTopicCreated, SevInfo, r.Name, d); err != nil {
			return fmt.Errorf("creation of %s: %w", r.Name, err)
		}
		if err := w.eventBetween(r.DeletedMs, r.DeletedMs, EvTopicDeleted, SevWarn, r.Name, d); err != nil {
			return fmt.Errorf("deletion of %s: %w", r.Name, err)
		}
	}
	return nil
}

// leaderRoundTrips writes the two changes of leader of each partition whose leader left and came
// back. The epoch is not told by the records: it is left out of the details.
func (w *writer) leaderRoundTrips() error {
	if w.exact == nil {
		return nil
	}
	for _, r := range w.exact.LeaderRoundTrips {
		if !w.exactWindow(r.LeftMs, r.BackMs) {
			continue
		}
		subject := source.PartitionKey(r.Topic, r.Partition)
		if err := w.eventBetween(r.LeftMs, r.LeftMs, EvLeaderChanged, SevInfo, subject, map[string]any{"from": r.Before, "to": r.Via}); err != nil {
			return fmt.Errorf("leader of %s: %w", subject, err)
		}
		if err := w.eventBetween(r.BackMs, r.BackMs, EvLeaderChanged, SevInfo, subject, map[string]any{"from": r.Via, "to": r.Before}); err != nil {
			return fmt.Errorf("leader of %s: %w", subject, err)
		}
	}
	return nil
}

func orEmptyStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func (w *writer) exactRebalances() []Rebalance {
	if w.exact == nil {
		return nil
	}
	return w.exact.Rebalances
}

// brokerLeft writes the departure of a broker. The capture only saw it gone; the quorum of the
// controllers (DescribeQuorum) says when it fetched for the last time, and a broker that is gone
// fetches no more: that date stands in its place when it falls after the last capture, with the
// figure in the details. Before it, the last capture still listed the broker (it takes a few
// seconds to be fenced): the date is not exact for the journal, which keeps the dates of the two
// captures as it did. A voter that leads the quorum has no such date. The log of metadata, when it
// dates the departure (see MetaDates), comes before the fetch.
func (w *writer) brokerLeft(id int32, old *brokerIV, q *source.Quorum) error {
	details := map[string]any{"host": old.host, "port": old.port, "rack": old.rack}
	subject := strconv.Itoa(int(id))
	if w.first {
		return nil
	}
	// How it left: the verdict of the first isolement of its epoch, when this capture or one before read it.
	how, by := HowUnknown, ""
	if st := w.cs.runs[id]; st != nil && st.LeftAt > 0 && st.How != "" {
		how, by = st.How, st.HowBy
	}
	details["how"] = how
	if by != "" {
		details["how_by"] = by
	}
	at := q.LastFetchOf(id)
	if at > 0 {
		details["last_fetch"] = at
	}
	if d, ok := w.metaDate(EvBrokerLeft, subject, w.cs.lastSeenTs, nil); ok {
		return w.eventBetween(d, d, EvBrokerLeft, SevWarn, subject, details)
	}
	if at > w.cs.lastTs {
		return w.eventAt(at, w.cs.lastSeenTs, EvBrokerLeft, SevWarn, subject, details)
	}
	return w.bounded(EvBrokerLeft, SevWarn, subject, w.cs.lastSeenTs, details)
}
